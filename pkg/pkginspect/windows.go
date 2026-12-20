package pkginspect

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
	"go.mozilla.org/pkcs7"
)

// Windows 可执行文件（exe 安装包）：架构取自文件头的 Machine 字段，版本与名称取自版本资源（VERSIONINFO），
// 图标取自第一个图标组，签名证书取自 Authenticode 签名。版本资源与图标用 tc-hib/winres（0BSD）读取，
// 签名是 PKCS#7，用 go.mozilla.org/pkcs7（MIT）解析；安装器在文件末尾追加的载荷不影响读取。
//
// 版本码：Windows 的版本号是四段 16 位整数，放不下发布中心的版本码。按以下顺序取：
//   1. 版本资源里的自定义字符串 VersionCode（如 "1040299"）；
//   2. ProductVersion 的「+构建号」后缀（Flutter 的写法，如 "1.4.2+42" → 42）。
// 都没有时留空并提醒手动填写。

// VersionCodeKey 版本资源里写版本码的自定义字符串名。
const VersionCodeKey = "VersionCode"

// winCertTypePKCS 是 WIN_CERTIFICATE.wCertificateType 的 WIN_CERT_TYPE_PKCS_SIGNED_DATA。
const winCertTypePKCS = 0x0002

const winCertMaxSize = 8 << 20

var flutterBuildPattern = regexp.MustCompile(`^\s*(\d+(?:\.\d+){0,3}(?:-[0-9A-Za-z.-]+)?)\+(\d+)\s*$`)

func inspectWindowsExe(r io.ReaderAt, size int64, info *Info) {
	info.Kind = KindDesktop
	info.Platform = "windows"
	file, err := pe.NewFile(r)
	if err != nil {
		info.Warnings = append(info.Warnings, "不是有效的 Windows 可执行文件，只记录文件本身")
		return
	}
	defer file.Close()

	if abi := windowsArch(file.Machine); abi != "" {
		info.Abi = abi
		info.NativeAbis = []string{abi}
	}

	versionFound := false
	if rs, err := winres.LoadFromEXE(io.NewSectionReader(r, 0, size)); err == nil {
		versionFound = applyVersionResource(rs, info)
		info.IconDataURL = windowsIcon(rs)
	}
	if !versionFound {
		info.Warnings = append(info.Warnings, "安装包没有版本资源，版本号取自文件名，请确认")
	}
	if info.VersionCode == 0 {
		info.Warnings = append(info.Warnings, "安装包没有写入版本码，请手动填写")
	}

	signer, err := readAuthenticodeSigner(file, r, size)
	switch {
	case err != nil:
		info.Warnings = append(info.Warnings, "签名无法解析："+err.Error())
	case signer == nil:
		info.Warnings = append(info.Warnings, "安装包没有数字签名，Windows 会提示发布者未知")
	default:
		info.Signer = signer
	}
}

func windowsArch(machine uint16) string {
	switch machine {
	case pe.IMAGE_FILE_MACHINE_AMD64:
		return "x64"
	case pe.IMAGE_FILE_MACHINE_I386:
		return "x86"
	case pe.IMAGE_FILE_MACHINE_ARM64:
		return "arm64"
	case pe.IMAGE_FILE_MACHINE_ARMNT:
		return "arm"
	}
	return ""
}

// applyVersionResource 读第一个版本资源。返回是否读到了版本号。
func applyVersionResource(rs *winres.ResourceSet, info *Info) bool {
	var raw []byte
	rs.WalkType(winres.RT_VERSION, func(_ winres.Identifier, _ uint16, data []byte) bool {
		raw = data
		return false
	})
	if raw == nil {
		return false
	}
	vi, err := version.FromBytes(raw)
	if err != nil {
		info.Warnings = append(info.Warnings, "版本资源格式错误")
		return false
	}
	table := mainStringTable(vi)
	info.AppName = strings.TrimSpace(firstNonEmpty(table[version.ProductName], table[version.FileDescription]))

	name, code := splitWindowsVersion(firstNonEmpty(strings.TrimSpace(table[version.ProductVersion]), strings.TrimSpace(table[version.FileVersion])))
	if name == "" {
		name = numericVersion(vi.ProductVersion)
	}
	if name != "" {
		info.VersionName = name
	}
	if custom, err := strconv.ParseInt(strings.TrimSpace(table[VersionCodeKey]), 10, 64); err == nil && custom > 0 {
		code = custom
	}
	info.VersionCode = code
	return name != ""
}

func mainStringTable(vi *version.Info) map[string]string {
	defer func() { _ = recover() }() // 没有任何字符串表时 GetMainTranslation 会解引用空指针
	table := vi.Table()
	if len(table) == 0 {
		return map[string]string{}
	}
	return table.GetMainTranslation()
}

// splitWindowsVersion 「1.4.2+42」→ 1.4.2 与 42；没有构建号时版本码为 0。
func splitWindowsVersion(text string) (string, int64) {
	if m := flutterBuildPattern.FindStringSubmatch(text); m != nil {
		code, _ := strconv.ParseInt(m[2], 10, 64)
		return m[1], code
	}
	return text, 0
}

// numericVersion 版本资源的定长数字版本：去掉末尾的 0 段，至少保留三段；全 0 视为没有。
func numericVersion(parts [4]uint16) string {
	if parts == [4]uint16{} {
		return ""
	}
	n := 4
	for n > 3 && parts[n-1] == 0 {
		n--
	}
	out := make([]string, n)
	for i := range n {
		out[i] = strconv.Itoa(int(parts[i]))
	}
	return strings.Join(out, ".")
}

// windowsIcon 第一个图标组整组存成 ICO 的 data URL（浏览器可以直接显示 ICO）。
func windowsIcon(rs *winres.ResourceSet) string {
	var first winres.Identifier
	rs.WalkType(winres.RT_GROUP_ICON, func(id winres.Identifier, _ uint16, _ []byte) bool {
		first = id
		return false
	})
	if first == nil {
		return ""
	}
	icon, err := rs.GetIcon(first)
	if err != nil {
		return ""
	}
	var buf bytes.Buffer
	if err := icon.SaveICO(&buf); err != nil || buf.Len() == 0 || buf.Len() > iconMaxBytes {
		return ""
	}
	return "data:image/x-icon;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// readAuthenticodeSigner 读安全目录（数据目录第 4 项，地址是文件偏移）里的 WIN_CERTIFICATE，
// 取 PKCS#7 签名者的证书。没有签名返回 nil, nil。
func readAuthenticodeSigner(file *pe.File, r io.ReaderAt, size int64) (*Signer, error) {
	var dir pe.DataDirectory
	switch header := file.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		if header.NumberOfRvaAndSizes > pe.IMAGE_DIRECTORY_ENTRY_SECURITY {
			dir = header.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY]
		}
	case *pe.OptionalHeader64:
		if header.NumberOfRvaAndSizes > pe.IMAGE_DIRECTORY_ENTRY_SECURITY {
			dir = header.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY]
		}
	}
	if dir.VirtualAddress == 0 || dir.Size < 8 {
		return nil, nil
	}
	if dir.Size > winCertMaxSize || int64(dir.VirtualAddress)+int64(dir.Size) > size {
		return nil, fmt.Errorf("签名目录超出文件范围")
	}
	data := make([]byte, dir.Size)
	if _, err := r.ReadAt(data, int64(dir.VirtualAddress)); err != nil {
		return nil, err
	}
	length := binary.LittleEndian.Uint32(data[0:4])
	certType := binary.LittleEndian.Uint16(data[6:8])
	if certType != winCertTypePKCS || length < 8 || int(length) > len(data) {
		return nil, fmt.Errorf("不支持的签名类型 0x%04x", certType)
	}
	p7, err := pkcs7.Parse(data[8:length])
	if err != nil {
		return nil, fmt.Errorf("PKCS#7 结构异常")
	}
	cert := p7.GetOnlySigner()
	if cert == nil {
		return nil, fmt.Errorf("没有找到签名者证书")
	}
	sum := sha256.Sum256(cert.Raw)
	return &Signer{
		Scheme:   "authenticode",
		SHA256:   hex.EncodeToString(sum[:]),
		Subject:  describeName(cert.RawSubject),
		Issuer:   describeName(cert.RawIssuer),
		NotAfter: cert.NotAfter.UTC().Format("2006-01-02"),
	}, nil
}
