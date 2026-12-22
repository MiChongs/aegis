package pkginspect

import (
	"encoding/binary"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// MSI 是 OLE 复合文档，里面是一个小型关系数据库：
//
//	Property 表            ProductName、ProductVersion、Manufacturer、ProductCode；版本码取自定义属性 VersionCode
//	SummaryInformation     Template（「x64;1033」）里的架构
//
// 只读用到的几个流，FAT 按需取扇区；链表长度由读取上限约束，成环的坏文件不会死循环。

const (
	cfbEndOfChain  = 0xfffffffe
	cfbMaxDifat    = 4096
	cfbMaxDir      = 4 << 20
	cfbMaxMini     = 32 << 20
	msiMaxPool     = 4 << 20
	msiMaxStrings  = 32 << 20
	msiMaxProperty = 4 << 20
)

var errCFB = errors.New("OLE 复合文档结构损坏")

type cfbEntry struct {
	start uint32
	size  int64
}

type cfbFile struct {
	r          io.ReaderAt
	size       int64
	sectorSize int64
	miniSize   int64
	miniCutoff int64
	fat        []uint32 // 各 FAT 扇区的位置
	fatCache   map[uint32][]byte
	streams    map[string]cfbEntry
	mini       []byte
	miniFat    []byte
}

func openCFB(r io.ReaderAt, size int64) (*cfbFile, error) {
	h, err := readRange(r, size, 0, 512, 512)
	if err != nil || binary.BigEndian.Uint64(h) != 0xd0cf11e0a1b11ae1 {
		return nil, errors.New("不是有效的 MSI 安装包")
	}
	le := binary.LittleEndian
	sectorShift, miniShift := le.Uint16(h[30:]), le.Uint16(h[32:])
	if (sectorShift != 9 && sectorShift != 12) || miniShift != 6 {
		return nil, errCFB
	}
	c := &cfbFile{r: r, size: size, sectorSize: 1 << sectorShift, miniSize: 1 << miniShift, miniCutoff: int64(le.Uint32(h[56:])),
		fatCache: map[uint32][]byte{}, streams: map[string]cfbEntry{}}
	for i := 76; i < 512; i += 4 {
		c.fat = append(c.fat, le.Uint32(h[i:]))
	}
	next := le.Uint32(h[68:])
	for i := 0; next < cfbEndOfChain-2 && i < cfbMaxDifat; i++ {
		sector, err := c.sector(next)
		if err != nil {
			return nil, err
		}
		last := len(sector) - 4
		for p := 0; p < last; p += 4 {
			c.fat = append(c.fat, le.Uint32(sector[p:]))
		}
		next = le.Uint32(sector[last:])
	}

	dir, err := c.chain(le.Uint32(h[48:]), -1, cfbMaxDir)
	if err != nil {
		return nil, err
	}
	if len(dir) < 128 || dir[66] != 5 {
		return nil, errCFB
	}
	root := cfbEntry{start: le.Uint32(dir[116:]), size: int64(le.Uint32(dir[120:]))}
	// 只取根存储下的流：内嵌的语言转换是子存储，里面有同名的 Property、_StringPool
	seen := make([]bool, len(dir)/128)
	for queue := []uint32{le.Uint32(dir[76:])}; len(queue) > 0; {
		id := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if int64(id) >= int64(len(seen)) || seen[id] {
			continue
		}
		seen[id] = true
		e := dir[int(id)*128:][:128]
		queue = append(queue, le.Uint32(e[68:]), le.Uint32(e[72:]))
		if e[66] != 2 {
			continue
		}
		units := make([]uint16, 0, 32)
		for i := 0; i+2 < min(int(le.Uint16(e[64:])), 64); i += 2 {
			units = append(units, le.Uint16(e[i:]))
		}
		c.streams[msiStreamName(units)] = cfbEntry{start: le.Uint32(e[116:]), size: int64(le.Uint32(e[120:]))}
	}
	if root.size > 0 {
		if c.mini, err = c.chain(root.start, root.size, cfbMaxMini); err != nil {
			return nil, err
		}
		if c.miniFat, err = c.chain(le.Uint32(h[60:]), -1, cfbMaxMini); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *cfbFile) sector(n uint32) ([]byte, error) {
	off := (int64(n) + 1) * c.sectorSize
	if off >= c.size {
		return nil, errCFB
	}
	data := make([]byte, c.sectorSize)
	// 最后一个扇区可能不满
	if n, err := c.r.ReadAt(data, off); err != nil && (!errors.Is(err, io.EOF) || n == 0) {
		return nil, err
	}
	return data, nil
}

func (c *cfbFile) next(n uint32) (uint32, error) {
	perSector := uint32(c.sectorSize / 4)
	index := n / perSector
	if int64(index) >= int64(len(c.fat)) {
		return 0, errCFB
	}
	table, ok := c.fatCache[index]
	if !ok {
		var err error
		if table, err = c.sector(c.fat[index]); err != nil {
			return 0, err
		}
		c.fatCache[index] = table
	}
	return binary.LittleEndian.Uint32(table[n%perSector*4:]), nil
}

// chain 沿 FAT 读一条扇区链；want 为 -1 时读到链尾。
func (c *cfbFile) chain(start uint32, want, limit int64) ([]byte, error) {
	if want > limit {
		return nil, errors.New("MSI 数据流过大")
	}
	var out []byte
	for n := start; n < cfbEndOfChain-2 && (want < 0 || int64(len(out)) < want); {
		if int64(len(out)) >= limit {
			return nil, errors.New("MSI 数据流过大")
		}
		sector, err := c.sector(n)
		if err != nil {
			return nil, err
		}
		out = append(out, sector...)
		if n, err = c.next(n); err != nil {
			return nil, err
		}
	}
	if want >= 0 {
		if int64(len(out)) < want {
			return nil, errCFB
		}
		out = out[:want]
	}
	return out, nil
}

// stream 读一个数据流；小于阈值的流放在迷你流里，按 64 字节的小扇区串起来。不存在时返回 nil。
func (c *cfbFile) stream(name string, limit int64) ([]byte, error) {
	entry, ok := c.streams[name]
	if !ok {
		return nil, nil
	}
	if entry.size >= c.miniCutoff {
		return c.chain(entry.start, entry.size, limit)
	}
	out := make([]byte, 0, entry.size)
	for n := int64(entry.start); int64(len(out)) < entry.size; {
		off := n * c.miniSize
		if off+c.miniSize > int64(len(c.mini)) || n*4+4 > int64(len(c.miniFat)) {
			return nil, errCFB
		}
		out = append(out, c.mini[off:off+c.miniSize]...)
		n = int64(binary.LittleEndian.Uint32(c.miniFat[n*4:]))
	}
	return out[:entry.size], nil
}

const msiNameAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._"

// msiStreamName 还原 MSI 的流名：两个字符压成一个 0x3800 起的码位，表名以 0x4840 开头（这里换成「!」）。
func msiStreamName(units []uint16) string {
	var out []uint16
	for _, u := range units {
		switch {
		case u >= 0x3800 && u < 0x4800:
			u -= 0x3800
			out = append(out, uint16(msiNameAlphabet[u&0x3f]), uint16(msiNameAlphabet[u>>6&0x3f]))
		case u >= 0x4800 && u < 0x4840:
			out = append(out, uint16(msiNameAlphabet[u-0x4800]))
		case u == 0x4840:
			out = append(out, '!')
		default:
			out = append(out, u)
		}
	}
	return string(utf16.Decode(out))
}

func codepageEncoding(codepage int) encoding.Encoding {
	switch codepage {
	case 874:
		return charmap.Windows874
	case 932:
		return japanese.ShiftJIS
	case 936:
		return simplifiedchinese.GBK
	case 949:
		return korean.EUCKR
	case 950:
		return traditionalchinese.Big5
	case 1250:
		return charmap.Windows1250
	case 1251:
		return charmap.Windows1251
	case 1252:
		return charmap.Windows1252
	case 1253:
		return charmap.Windows1253
	case 1254:
		return charmap.Windows1254
	case 1255:
		return charmap.Windows1255
	case 1256:
		return charmap.Windows1256
	case 1257:
		return charmap.Windows1257
	case 1258:
		return charmap.Windows1258
	}
	return nil // 0（中性）与 65001 按 UTF-8
}

func decodeCodepage(data []byte, codepage int) string {
	if enc := codepageEncoding(codepage); enc != nil {
		if plain, err := enc.NewDecoder().Bytes(data); err == nil {
			data = plain
		}
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(data), ""))
}

// msiProperties 读 Property 表。表按列存放：先是全部键的字符串编号，再是全部值的字符串编号。
func msiProperties(c *cfbFile) (map[string]string, error) {
	pool, err := c.stream("!_StringPool", msiMaxPool)
	if err != nil {
		return nil, err
	}
	data, err := c.stream("!_StringData", msiMaxStrings)
	if err != nil {
		return nil, err
	}
	table, err := c.stream("!Property", msiMaxProperty)
	if err != nil {
		return nil, err
	}
	if len(pool) < 4 || table == nil {
		return nil, errors.New("没有找到 Property 表")
	}
	le := binary.LittleEndian
	codepage := int(le.Uint16(pool))
	refSize := 2
	if le.Uint16(pool[2:])&0x8000 != 0 {
		refSize = 3
	}
	// 字符串编号从 1 开始；长度超过 64 KB 的字符串占两项，第一项长度为 0、引用计数非 0
	strs := [][]byte{nil}
	for p := 4; p+4 <= len(pool); p += 4 {
		length := int(le.Uint16(pool[p:]))
		if length == 0 && le.Uint16(pool[p+2:]) != 0 && p+8 <= len(pool) {
			p += 4
			length = int(le.Uint16(pool[p+2:]))<<16 | int(le.Uint16(pool[p:]))
		}
		if length > len(data) {
			break
		}
		strs = append(strs, data[:length])
		data = data[length:]
	}
	ref := func(p int) []byte {
		id := int(le.Uint16(table[p:]))
		if refSize == 3 {
			id |= int(table[p+2]) << 16
		}
		if id >= len(strs) {
			return nil
		}
		return strs[id]
	}
	rows := len(table) / (2 * refSize)
	wanted := map[string]bool{"ProductName": true, "ProductVersion": true, "Manufacturer": true, "ProductCode": true, VersionCodeKey: true}
	out := map[string]string{}
	for i := range rows {
		if key := string(ref(i * refSize)); wanted[key] {
			out[key] = decodeCodepage(ref((rows+i)*refSize), codepage)
		}
	}
	return out, nil
}

// msiTemplate 摘要信息流（属性集）里的第 7 项 Template。
func msiTemplate(data []byte) string {
	le := binary.LittleEndian
	if len(data) < 48 {
		return ""
	}
	section := int(le.Uint32(data[44:]))
	if section < 0 || section+8 > len(data) {
		return ""
	}
	data = data[section:]
	count := int(le.Uint32(data[4:]))
	for i := 0; i < count && 16+i*8 <= len(data); i++ {
		if le.Uint32(data[8+i*8:]) != 7 {
			continue
		}
		off := int(le.Uint32(data[12+i*8:]))
		if off < 0 || off+8 > len(data) || le.Uint32(data[off:]) != 0x1e { // VT_LPSTR
			return ""
		}
		length := int(le.Uint32(data[off+4:]))
		if length < 0 || length > len(data)-off-8 {
			return ""
		}
		value, _, _ := strings.Cut(string(data[off+8:off+8+length]), "\x00")
		return value
	}
	return ""
}

func inspectMSI(r io.ReaderAt, size int64, info *Info) error {
	c, err := openCFB(r, size)
	if err != nil {
		return err
	}
	if summary, err := c.stream("\x05SummaryInformation", 1<<20); err == nil {
		if platform, _, _ := strings.Cut(msiTemplate(summary), ";"); platform != "" {
			platform, _, _ = strings.Cut(platform, ",")
			info.setArchs(platform)
		}
	}
	props, err := msiProperties(c)
	if err != nil {
		return err
	}
	info.AppName = props["ProductName"]
	info.Publisher = props["Manufacturer"]
	info.ProductCode = props["ProductCode"]
	if code, err := strconv.ParseInt(props[VersionCodeKey], 10, 64); err == nil && code > 0 {
		info.VersionCode = code
	}
	info.applyDesktopVersion(props["ProductVersion"])
	return nil
}
