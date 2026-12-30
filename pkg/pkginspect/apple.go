package pkginspect

import (
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/flate"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"howett.net/plist"
)

// 苹果平台：
//
//	IPA 图标     Payload/*.app/AppIcon*.png，CgBI 私有格式还原成普通 PNG
//	zip 里的 .app  Contents/Info.plist、主程序的 Mach-O 架构、icns 图标
//	pkg          xar 归档：目录（TOC）里的 Distribution 与 PackageInfo
//	dmg          只核对 koly 尾部；内容在 HFS+ / APFS 映像里，版本取自文件名

func readPlist(zr *zip.Reader, name string) (map[string]any, error) {
	data, err := readZip(zr, name, 8<<20)
	if err != nil || data == nil {
		return nil, errors.New("Info.plist 读取失败")
	}
	var doc map[string]any
	if _, err := plist.Unmarshal(data, &doc); err != nil {
		return nil, errors.New("Info.plist 格式错误")
	}
	return doc, nil
}

func plistString(doc map[string]any, key string) string {
	value, _ := doc[key].(string)
	return value
}

// applyBundlePlist iOS 与 macOS 共有的字段。
func applyBundlePlist(doc map[string]any, info *Info) {
	info.PackageName = plistString(doc, "CFBundleIdentifier")
	info.AppName = firstNonEmpty(plistString(doc, "CFBundleDisplayName"), plistString(doc, "CFBundleName"))
	info.VersionName = plistString(doc, "CFBundleShortVersionString")
	info.applyBuildNumber(plistString(doc, "CFBundleVersion"))
}

// applyBuildNumber 构建号是整数时同时作为版本码。
func (info *Info) applyBuildNumber(build string) {
	info.BuildNumber = build
	if build == "" {
		return
	}
	if code, err := strconv.ParseInt(build, 10, 64); err == nil {
		info.VersionCode = code
	} else {
		info.warn(fmt.Sprintf("构建号「%s」不是整数，请手动填写版本码", build))
	}
}

// ── IPA 图标 ──────────────────────────

const (
	appleIconSourceMax = 4 << 20
	appleIconMaxEdge   = 2048
)

var ipaIconPattern = regexp.MustCompile(`^Payload/[^/]+\.app/AppIcon[^/]*\.png$`)

// ipaIcon 取最大的一张 AppIcon；还原失败就换下一张，都不行时没有图标，不提醒。
func ipaIcon(zr *zip.Reader) string {
	var icons []*zip.File
	for _, f := range zr.File {
		if ipaIconPattern.MatchString(f.Name) && f.UncompressedSize64 <= appleIconSourceMax {
			icons = append(icons, f)
		}
	}
	slices.SortStableFunc(icons, func(a, b *zip.File) int { return int(b.UncompressedSize64) - int(a.UncompressedSize64) })
	for _, f := range icons[:min(len(icons), 4)] {
		data, err := readZip(zr, f.Name, appleIconSourceMax)
		if err != nil {
			continue
		}
		if data, err = normalizePNG(data); err == nil && len(data) <= iconMaxBytes {
			return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
		}
	}
	return ""
}

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// normalizePNG 普通 PNG 原样返回；CgBI（Xcode 的 pngcrush 产物）还原成普通 PNG。
// CgBI 与普通 PNG 的区别：IDAT 是没有 zlib 头的裸 deflate，像素按 BGRA 排列且预乘了透明度。
func normalizePNG(data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, pngSignature) {
		return nil, errors.New("不是 PNG")
	}
	var header, idat []byte
	cgbi := false
	for p := 8; p+12 <= len(data); {
		length := int(binary.BigEndian.Uint32(data[p:]))
		if length < 0 || length > len(data)-p-12 {
			return nil, errors.New("PNG 损坏")
		}
		body := data[p+8 : p+8+length]
		switch string(data[p+4 : p+8]) {
		case "CgBI":
			cgbi = true
		case "IHDR":
			header = body
		case "IDAT":
			idat = append(idat, body...)
		}
		p += 12 + length
	}
	if !cgbi {
		return data, nil
	}
	if len(header) != 13 {
		return nil, errors.New("PNG 损坏")
	}
	width, height := int(binary.BigEndian.Uint32(header)), int(binary.BigEndian.Uint32(header[4:]))
	channels := map[byte]int{2: 3, 6: 4}[header[9]]
	if width <= 0 || height <= 0 || width > appleIconMaxEdge || height > appleIconMaxEdge || header[8] != 8 || channels == 0 || header[12] != 0 {
		return nil, errors.New("不支持的 CgBI 格式")
	}
	stride := width * channels
	raw := make([]byte, height*(stride+1))
	if _, err := io.ReadFull(flate.NewReader(bytes.NewReader(idat)), raw); err != nil {
		return nil, err
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	previous := make([]byte, stride)
	for y := range height {
		line := raw[y*(stride+1)+1 : (y+1)*(stride+1)]
		if err := unfilterPNG(raw[y*(stride+1)], line, previous, channels); err != nil {
			return nil, err
		}
		for x := range width {
			px := line[x*channels:]
			alpha := byte(255)
			if channels == 4 {
				alpha = px[3]
			}
			img.SetNRGBA(x, y, color.NRGBA{R: unpremultiply(px[2], alpha), G: unpremultiply(px[1], alpha), B: unpremultiply(px[0], alpha), A: alpha})
		}
		previous = line
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func unpremultiply(value, alpha byte) byte {
	if alpha == 0 || alpha == 255 {
		return value
	}
	return byte(min((int(value)*255+int(alpha)/2)/int(alpha), 255))
}

// unfilterPNG 就地还原一行的 PNG 行过滤。
func unfilterPNG(filter byte, line, previous []byte, bpp int) error {
	for i := range line {
		var left, up, corner int
		if i >= bpp {
			left, corner = int(line[i-bpp]), int(previous[i-bpp])
		}
		up = int(previous[i])
		switch filter {
		case 0:
			return nil
		case 1:
			line[i] += byte(left)
		case 2:
			line[i] += byte(up)
		case 3:
			line[i] += byte((left + up) / 2)
		case 4:
			line[i] += byte(paeth(left, up, corner))
		default:
			return errors.New("PNG 行过滤类型错误")
		}
	}
	return nil
}

func paeth(a, b, c int) int {
	pa, pb, pc := absInt(b-c), absInt(a-c), absInt(a+b-2*c)
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}

func absInt(n int) int { return max(n, -n) }

// ── zip 里的 macOS .app ──────────────────────────

var macPlistPattern = regexp.MustCompile(`^(?:[^/]+/)*[^/]+\.app/Contents/Info\.plist$`)

// findMacPlist 层级最浅的那个 .app：Electron 这类应用的 Frameworks 里还套着好几个辅助 .app。
func findMacPlist(zr *zip.Reader) string {
	best, bestDepth := "", 0
	for _, f := range zr.File {
		depth := strings.Count(f.Name, "/")
		if (best == "" || depth < bestDepth) && !strings.HasPrefix(f.Name, "__MACOSX/") && macPlistPattern.MatchString(f.Name) {
			best, bestDepth = f.Name, depth
		}
	}
	return best
}

func inspectMacApp(zr *zip.Reader, plistPath string, info *Info) {
	doc, err := readPlist(zr, plistPath)
	if err != nil {
		info.warn(err.Error())
		return
	}
	fallbackVersion := info.VersionName
	applyBundlePlist(doc, info)
	info.VersionName = firstNonEmpty(info.VersionName, fallbackVersion)
	if info.VersionName == "" {
		info.warn("桌面安装包无法读取内部版本信息，请确认版本号")
	}
	if info.BuildNumber == "" {
		info.warnMissingVersionCode()
	}
	if minOS := plistString(doc, "LSMinimumSystemVersion"); minOS != "" {
		info.MinOSLabel = "macOS " + minOS
	}
	contents := strings.TrimSuffix(plistPath, "Info.plist")
	if f := zipFile(zr, contents+"MacOS/"+plistString(doc, "CFBundleExecutable")); f != nil {
		if archs := machOArchs(readZipHead(f, 4096)); len(archs) > 0 {
			info.setArchs(archs...)
		}
	}
	if icon := plistString(doc, "CFBundleIconFile"); icon != "" {
		if path.Ext(icon) != ".icns" {
			icon += ".icns"
		}
		if data, err := readZip(zr, contents+"Resources/"+icon, 8<<20); err == nil {
			if data = icnsPNG(data); data != nil {
				info.IconDataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
			}
		}
	}
}

// readZipHead 只解压条目开头的 n 字节。
func readZipHead(f *zip.File, n int64) []byte {
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	data, _ := io.ReadAll(io.LimitReader(rc, n))
	return data
}

// machOArchs 单架构或 universal（fat）可执行文件头里的架构。
func machOArchs(head []byte) []string {
	if len(head) < 8 {
		return nil
	}
	cpu := func(kind uint32) string {
		switch kind {
		case 0x01000007:
			return "x64"
		case 0x0100000c:
			return "arm64"
		case 7:
			return "x86"
		}
		return ""
	}
	switch magic := binary.BigEndian.Uint32(head); magic {
	case 0xcffaedfe, 0xcefaedfe:
		return []string{cpu(binary.LittleEndian.Uint32(head[4:]))}
	case 0xcafebabe, 0xcafebabf:
		width := 20
		if magic == 0xcafebabf {
			width = 32
		}
		count := int(min(binary.BigEndian.Uint32(head[4:]), 16))
		var out []string
		for i := 0; i < count && 8+i*width+4 <= len(head); i++ {
			out = append(out, cpu(binary.BigEndian.Uint32(head[8+i*width:])))
		}
		return out
	}
	return nil
}

// icnsPNG icns 里适合做图标预览的一张 PNG（老式位图与 JPEG 2000 条目跳过）。
func icnsPNG(data []byte) []byte {
	if len(data) < 8 || string(data[:4]) != "icns" {
		return nil
	}
	found := map[string][]byte{}
	for p := 8; p+8 <= len(data); {
		length := int(binary.BigEndian.Uint32(data[p+4:]))
		if length < 8 || length > len(data)-p {
			break
		}
		if body := data[p+8 : p+length]; bytes.HasPrefix(body, pngSignature) && len(body) <= iconMaxBytes {
			found[string(data[p:p+4])] = body
		}
		p += length
	}
	for _, kind := range []string{"ic08", "ic13", "ic07", "ic09", "ic14", "ic10", "ic12", "ic11"} {
		if body := found[kind]; body != nil {
			return body
		}
	}
	return nil
}

// ── pkg（xar） ──────────────────────────

const (
	xarMaxTOC      = 32 << 20
	xarMaxDocument = 4 << 20
	xarMaxPackages = 32
)

type xarFile struct {
	Name string `xml:"name"`
	Data struct {
		Offset   int64 `xml:"offset"`
		Length   int64 `xml:"length"`
		Encoding struct {
			Style string `xml:"style,attr"`
		} `xml:"encoding"`
	} `xml:"data"`
	Files []xarFile `xml:"file"`
}

type pkgDistribution struct {
	Title   string `xml:"title"`
	Product struct {
		ID      string `xml:"id,attr"`
		Version string `xml:"version,attr"`
	} `xml:"product"`
	Options struct {
		HostArchs string `xml:"hostArchitectures,attr"`
	} `xml:"options"`
	OSVersions []struct {
		Min string `xml:"min,attr"`
	} `xml:"volume-check>allowed-os-versions>os-version"`
	Refs []struct {
		ID      string `xml:"id,attr"`
		Version string `xml:"version,attr"`
	} `xml:"pkg-ref"`
}

type pkgInfo struct {
	Identifier string `xml:"identifier,attr"`
	Version    string `xml:"version,attr"`
	Payload    struct {
		InstallKBytes int64 `xml:"installKBytes,attr"`
	} `xml:"payload"`
	Bundles []struct {
		Path  string `xml:"path,attr"`
		Build string `xml:"CFBundleVersion,attr"`
	} `xml:"bundle"`
}

func inspectPkg(r io.ReaderAt, size int64, info *Info) error {
	head, err := readRange(r, size, 0, 28, 28)
	if err != nil || string(head[:4]) != "xar!" {
		return errors.New("不是有效的 pkg 安装包")
	}
	headerSize := int64(binary.BigEndian.Uint16(head[4:]))
	tocSize := int64(binary.BigEndian.Uint64(head[8:]))
	packed, err := readRange(r, size, headerSize, tocSize, xarMaxTOC)
	if err != nil {
		return err
	}
	zr, err := zlib.NewReader(bytes.NewReader(packed))
	if err != nil {
		return errors.New("xar 目录损坏")
	}
	tocXML, err := readLimited(zr, xarMaxTOC)
	if err != nil {
		return errors.New("xar 目录损坏")
	}
	var toc struct {
		Files []xarFile `xml:"toc>file"`
	}
	if err := decodeXML(tocXML, &toc); err != nil {
		return errors.New("xar 目录格式错误")
	}

	heap := headerSize + tocSize
	read := func(f xarFile, v any) bool {
		data, err := readXarFile(r, size, heap, f)
		return err == nil && decodeXML(data, v) == nil
	}
	var dist pkgDistribution
	var packages []pkgInfo
	for _, f := range toc.Files {
		if f.Name == "Distribution" {
			read(f, &dist)
		}
		for _, item := range append([]xarFile{f}, f.Files...) { // 组件包在顶层，产品包把每个组件放在 X.pkg/ 目录里
			var p pkgInfo
			if item.Name == "PackageInfo" && len(packages) < xarMaxPackages && read(item, &p) && p.Identifier != "" {
				packages = append(packages, p)
			}
		}
	}
	// 主组件：占用空间最大的那个
	var main pkgInfo
	for i, p := range packages {
		if i == 0 || p.Payload.InstallKBytes > main.Payload.InstallKBytes {
			main = p
		}
	}
	if main.Identifier == "" {
		for _, ref := range dist.Refs { // 同一个 id 会出现多次，只有一处带版本
			if main.Identifier == "" || (main.Version == "" && ref.Version != "") {
				main.Identifier, main.Version = ref.ID, ref.Version
			}
		}
	}
	info.PackageName = firstNonEmpty(dist.Product.ID, main.Identifier)
	if info.PackageName == "" {
		return errors.New("没有找到 Distribution 或 PackageInfo")
	}
	if title := strings.TrimSpace(dist.Title); !strings.Contains(title, "_") {
		info.AppName = title // 带下划线的是本地化键，如 SU_TITLE
	}
	if kib := main.Payload.InstallKBytes; kib > 0 && kib < 1<<40 {
		info.InstalledSize = kib << 10
	}
	info.setArchs(strings.Split(dist.Options.HostArchs, ",")...)
	if len(dist.OSVersions) > 0 && dist.OSVersions[0].Min != "" {
		info.MinOSLabel = "macOS " + dist.OSVersions[0].Min
	}
	for _, b := range main.Bundles {
		if strings.HasSuffix(b.Path, ".app") {
			info.BuildNumber = b.Build
			if code, err := strconv.ParseInt(b.Build, 10, 64); err == nil && code > 0 {
				info.VersionCode = code
			}
			break
		}
	}
	info.applyDesktopVersion(firstNonEmpty(dist.Product.Version, main.Version))
	return nil
}

func readXarFile(r io.ReaderAt, size, heap int64, f xarFile) ([]byte, error) {
	if f.Data.Offset < 0 || f.Data.Offset > size {
		return nil, errors.New("数据超出文件范围")
	}
	data, err := readRange(r, size, heap+f.Data.Offset, f.Data.Length, xarMaxDocument)
	if err != nil {
		return nil, err
	}
	switch f.Data.Encoding.Style {
	case "application/x-gzip": // 名为 gzip，实际是 zlib 流
		zr, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return readLimited(zr, xarMaxDocument)
	case "application/x-bzip2":
		return readLimited(bzip2.NewReader(bytes.NewReader(data)), xarMaxDocument)
	case "", "application/octet-stream":
		return data, nil
	}
	return nil, errors.New("不支持的压缩格式")
}

// ── dmg ──────────────────────────

func inspectDMG(r io.ReaderAt, size int64, info *Info) error {
	tail, err := readRange(r, size, size-512, 512, 512)
	if err != nil || string(tail[:4]) != "koly" {
		return errors.New("没有找到 DMG 的 koly 尾部")
	}
	info.warn("DMG 的应用信息在磁盘映像里，版本号与架构取自文件名，请确认")
	info.warnMissingVersionCode()
	return nil
}
