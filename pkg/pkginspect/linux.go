package pkginspect

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// Linux 安装包。
//
//	deb       ar 归档里的 control.tar（不压缩 / gz / xz / zst）→ control 文件的 Package、Version、Architecture、Installed-Size
//	rpm       主头部的 NAME、VERSION、RELEASE、ARCH、SIZE；RELEASE 记进 buildNumber
//	AppImage  ELF 头里的架构；版本只在内嵌的 squashfs 里，取自文件名

const (
	debControlMax = 8 << 20
	rpmMaxEntries = 1 << 16
	rpmMaxStore   = 256 << 20
)

var archNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,31}$`)

// normalizeArch 各平台的架构写法收敛成 x64 / x86 / arm64 / arm；通用包返回空串，其余写法原样小写返回。
func normalizeArch(raw string) string {
	arch := strings.ToLower(strings.TrimSpace(raw))
	switch arch {
	case "", "all", "any", "noarch", "neutral", "universal":
		return ""
	case "x64", "amd64", "x86_64", "x86-64":
		return "x64"
	case "x86", "i386", "i486", "i586", "i686", "intel":
		return "x86"
	case "arm64", "aarch64", "arm64e":
		return "arm64"
	case "arm", "armhf", "armel", "armv6hl", "armv7", "armv7l", "armv7hl":
		return "arm"
	}
	if !archNamePattern.MatchString(arch) {
		return ""
	}
	return arch
}

// setArchs 写入架构列表与建议的 abi：只有一种时用它，没有或多种时是 universal。
func (info *Info) setArchs(raw ...string) {
	info.NativeAbis = []string{}
	for _, item := range raw {
		arch := normalizeArch(item)
		if arch == "" {
			continue
		}
		duplicate := false
		for _, have := range info.NativeAbis {
			duplicate = duplicate || have == arch
		}
		if !duplicate {
			info.NativeAbis = append(info.NativeAbis, arch)
		}
	}
	info.Abi = "universal"
	if len(info.NativeAbis) == 1 {
		info.Abi = info.NativeAbis[0]
	}
}

// readRange 读 [off, off+n)，越界或超过 limit 时报错，不按文件里声明的长度盲目分配。
func readRange(r io.ReaderAt, size, off, n, limit int64) ([]byte, error) {
	if off < 0 || n < 0 || off > size || n > size-off {
		return nil, errors.New("数据超出文件范围")
	}
	if n > limit {
		return nil, fmt.Errorf("数据超过 %d 字节", limit)
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(io.NewSectionReader(r, off, n), data); err != nil {
		return nil, err
	}
	return data, nil
}

// readLimited 读完整个流，超过 limit 字节报错。
func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("数据超过 %d 字节", limit)
	}
	return data, nil
}

var emailSuffixPattern = regexp.MustCompile(`\s*<[^<>]*>\s*$`)

// maintainerName 「名称 <邮箱>」→ 名称。
func maintainerName(raw string) string {
	raw = strings.TrimSpace(raw)
	return firstNonEmpty(emailSuffixPattern.ReplaceAllString(raw, ""), raw)
}

func inspectDeb(r io.ReaderAt, size int64, info *Info) error {
	magic, err := readRange(r, size, 0, 8, 8)
	if err != nil || string(magic) != "!<arch>\n" {
		return errors.New("不是有效的 deb 包")
	}
	off := int64(8)
	for range 16 { // debian-binary、control.tar.*、data.tar.*，签名过的包会多几项
		header, err := readRange(r, size, off, 60, 60)
		if err != nil {
			break
		}
		name := strings.TrimSuffix(strings.TrimSpace(string(header[:16])), "/")
		length, err := strconv.ParseInt(strings.TrimSpace(string(header[48:58])), 10, 64)
		if err != nil || length < 0 {
			break
		}
		if suffix, ok := strings.CutPrefix(name, "control.tar"); ok {
			data, err := readRange(r, size, off+60, length, debControlMax)
			if err != nil {
				return err
			}
			control, err := readDebControl(data, suffix)
			if err != nil {
				return err
			}
			applyDebControl(control, info)
			return nil
		}
		off += 60 + length + length&1
	}
	return errors.New("没有找到 control.tar")
}

func readDebControl(data []byte, suffix string) (string, error) {
	var tarball io.Reader
	switch suffix {
	case "":
		tarball = bytes.NewReader(data)
	case ".gz":
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return "", err
		}
		tarball = zr
	case ".xz":
		plain, err := decodeXZ(data, debControlMax)
		if err != nil {
			return "", err
		}
		tarball = bytes.NewReader(plain)
	case ".zst":
		zr, err := zstd.NewReader(bytes.NewReader(data), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
		if err != nil {
			return "", err
		}
		defer zr.Close()
		tarball = zr
	default:
		return "", fmt.Errorf("不支持的压缩格式 control.tar%s", suffix)
	}
	tr := tar.NewReader(io.LimitReader(tarball, debControlMax))
	for {
		header, err := tr.Next()
		if err != nil {
			return "", errors.New("control.tar 里没有 control 文件")
		}
		if path.Clean(header.Name) == "control" {
			text, err := readLimited(tr, 1<<20)
			return string(text), err
		}
	}
}

var debEpochPattern = regexp.MustCompile(`^\d+:`)

func applyDebControl(control string, info *Info) {
	fields := map[string]string{}
	for line := range strings.Lines(control) {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue // 上一个字段的续行
		}
		if key, value, ok := strings.Cut(line, ":"); ok {
			fields[strings.ToLower(key)] = strings.TrimSpace(value)
		}
	}
	info.PackageName = fields["package"]
	info.Publisher = maintainerName(fields["maintainer"])
	info.setArchs(fields["architecture"])
	info.applyDesktopVersion(debEpochPattern.ReplaceAllString(fields["version"], ""))
	// Installed-Size 的单位是 KiB
	if kib, err := strconv.ParseInt(fields["installed-size"], 10, 64); err == nil && kib > 0 && kib < 1<<40 {
		info.InstalledSize = kib << 10
	}
}

const (
	rpmTagName     = 1000
	rpmTagVersion  = 1001
	rpmTagRelease  = 1002
	rpmTagSize     = 1009
	rpmTagVendor   = 1011
	rpmTagPackager = 1015
	rpmTagArch     = 1022
	rpmTagLongSize = 5009
)

var rpmHeaderMagic = []byte{0x8e, 0xad, 0xe8, 0x01}

// rpmHeader 读 off 处的头部结构，返回索引与数据区。
func rpmHeader(r io.ReaderAt, size, off int64) (index []byte, storeOff, storeSize int64, err error) {
	head, err := readRange(r, size, off, 16, 16)
	if err != nil || !bytes.Equal(head[:4], rpmHeaderMagic) {
		return nil, 0, 0, errors.New("rpm 头部损坏")
	}
	count, store := int64(binary.BigEndian.Uint32(head[8:])), int64(binary.BigEndian.Uint32(head[12:]))
	if count > rpmMaxEntries || store > rpmMaxStore {
		return nil, 0, 0, errors.New("rpm 头部过大")
	}
	index, err = readRange(r, size, off+16, count*16, rpmMaxEntries*16)
	return index, off + 16 + count*16, store, err
}

func inspectRPM(r io.ReaderAt, size int64, info *Info) error {
	lead, err := readRange(r, size, 0, 96, 96)
	if err != nil || !bytes.Equal(lead[:4], []byte{0xed, 0xab, 0xee, 0xdb}) {
		return errors.New("不是有效的 rpm 包")
	}
	// 96 字节的 lead 之后是签名头部，按 8 字节对齐后才是主头部
	_, storeOff, storeSize, err := rpmHeader(r, size, 96)
	if err != nil {
		return err
	}
	index, storeOff, storeSize, err := rpmHeader(r, size, (storeOff+storeSize+7)&^7)
	if err != nil {
		return err
	}
	text := map[uint32]string{}
	for ; len(index) >= 16; index = index[16:] {
		tag, kind := binary.BigEndian.Uint32(index), binary.BigEndian.Uint32(index[4:])
		off := int64(binary.BigEndian.Uint32(index[8:]))
		if off >= storeSize {
			continue
		}
		switch tag {
		case rpmTagName, rpmTagVersion, rpmTagRelease, rpmTagVendor, rpmTagPackager, rpmTagArch:
			if kind != 6 { // STRING
				continue
			}
			value, err := readRange(r, size, storeOff+off, min(4096, storeSize-off), 4096)
			if err != nil {
				return err
			}
			value, _, _ = bytes.Cut(value, []byte{0})
			text[tag] = strings.ToValidUTF8(string(value), "")
		case rpmTagSize, rpmTagLongSize:
			width := int64(4)
			if kind == 5 { // INT64
				width = 8
			}
			value, err := readRange(r, size, storeOff+off, width, 8)
			if err != nil {
				return err
			}
			n := int64(binary.BigEndian.Uint32(value))
			if width == 8 {
				n = int64(binary.BigEndian.Uint64(value))
			}
			info.InstalledSize = max(info.InstalledSize, n)
		}
	}
	if text[rpmTagName] == "" {
		return errors.New("rpm 头部没有包名")
	}
	info.PackageName = text[rpmTagName]
	info.Publisher = maintainerName(firstNonEmpty(text[rpmTagVendor], text[rpmTagPackager]))
	info.BuildNumber = text[rpmTagRelease]
	info.setArchs(text[rpmTagArch])
	info.applyDesktopVersion(text[rpmTagVersion])
	return nil
}

func inspectAppImage(r io.ReaderAt, size int64, info *Info) error {
	head, err := readRange(r, size, 0, 20, 20)
	if err != nil || string(head[:4]) != elf.ELFMAG {
		return errors.New("不是有效的 AppImage")
	}
	var order binary.ByteOrder = binary.LittleEndian
	if head[5] == byte(elf.ELFDATA2MSB) {
		order = binary.BigEndian
	}
	switch elf.Machine(order.Uint16(head[18:])) {
	case elf.EM_X86_64:
		info.setArchs("x64")
	case elf.EM_386:
		info.setArchs("x86")
	case elf.EM_AARCH64:
		info.setArchs("arm64")
	case elf.EM_ARM:
		info.setArchs("arm")
	case elf.EM_RISCV:
		info.setArchs("riscv64")
	}
	info.warn("AppImage 的版本信息在内嵌文件系统里，版本号取自文件名，请确认")
	info.warnMissingVersionCode()
	return nil
}
