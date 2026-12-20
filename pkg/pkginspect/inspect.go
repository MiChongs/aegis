// Package pkginspect 在服务端解析安装包，提取发布表单需要的信息。
//
//	APK   清单（包名、版本、SDK、权限、特性）、资源表（应用名、位图图标）、lib/ 下的 ABI、v2/v3 签名证书
//	HAP   module.json（包名、版本、API 版本）、libs/ 下的 ABI
//	IPA   Info.plist（Bundle ID、版本、最低系统、应用名）
//	AAB   只记录文件与 base/lib/ 下的 ABI（清单是 protobuf，且 AAB 不能直接安装）
//	EXE   架构、版本资源（产品名、版本、版本码）、图标、Authenticode 签名证书（windows.go）
//	其他  msi、dmg、AppImage、deb、rpm 等按扩展名判断平台，从文件名里找版本号
//
// 字段与控制台的浏览器端解析器（aegis-console/src/lib/package-inspector）一致，
// 控制台拿到结果后按同一套规则自动填写版本信息。
package pkginspect

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"howett.net/plist"
)

// 种类。
const (
	KindAPK     = "apk"
	KindAAB     = "aab"
	KindIPA     = "ipa"
	KindHAP     = "hap"
	KindDesktop = "desktop"
	KindUnknown = "unknown"
)

// Signer 签名块里第一个签名者的第一张证书。
type Signer struct {
	Scheme   string `json:"scheme"`
	SHA256   string `json:"sha256"`
	Subject  string `json:"subject,omitempty"`
	Issuer   string `json:"issuer,omitempty"`
	NotAfter string `json:"notAfter,omitempty"`
}

// Info 解析结果。
type Info struct {
	Kind        string `json:"kind"`
	Platform    string `json:"platform"`
	FileName    string `json:"fileName"`
	FileSize    int64  `json:"fileSize"`
	AppName     string `json:"appName,omitempty"`
	PackageName string `json:"packageName,omitempty"`
	VersionName string `json:"versionName,omitempty"`
	VersionCode int64  `json:"versionCode,omitempty"`
	MinSdk      int    `json:"minSdk,omitempty"`
	TargetSdk   int    `json:"targetSdk,omitempty"`
	CompileSdk  int    `json:"compileSdk,omitempty"`
	// MinOSLabel 给人看的最低系统要求，如 Android 7.0（API 24）
	MinOSLabel string `json:"minOsLabel,omitempty"`
	// NativeAbis 包里带的原生库架构；空表示没有原生库（任何架构都能装）
	NativeAbis []string `json:"nativeAbis"`
	// Abi 建议的安装包类型（填进安装包的 abi 字段）
	Abi string `json:"abi"`
	// IconDataURL 位图图标的 data URL；自适应图标只有矢量前景时为空
	IconDataURL string   `json:"iconDataUrl,omitempty"`
	Permissions []string `json:"permissions"`
	Features    []string `json:"features"`
	Signer      *Signer  `json:"signer,omitempty"`
	Warnings    []string `json:"warnings"`
}

var androidVersions = map[int]string{
	21: "5.0", 22: "5.1", 23: "6.0", 24: "7.0", 25: "7.1", 26: "8.0", 27: "8.1", 28: "9", 29: "10",
	30: "11", 31: "12", 32: "12L", 33: "13", 34: "14", 35: "15", 36: "16", 37: "17",
}

// AndroidVersionLabel API 级别 → 「Android 7.0（API 24）」。
func AndroidVersionLabel(api int) string {
	if api <= 0 {
		return ""
	}
	if name, ok := androidVersions[api]; ok {
		return fmt.Sprintf("Android %s（API %d）", name, api)
	}
	return fmt.Sprintf("API %d", api)
}

var knownAbis = []string{"arm64-v8a", "armeabi-v7a", "armeabi", "x86_64", "x86", "riscv64", "mips", "mips64"}

var desktopPlatforms = map[string]string{
	".exe": "windows", ".msi": "windows", ".msix": "windows", ".appx": "windows",
	".dmg": "macos", ".pkg": "macos",
	".appimage": "linux", ".deb": "linux", ".rpm": "linux",
}

var (
	fileVersionPattern = regexp.MustCompile(`(?:^|[^\d])(\d+\.\d+(?:\.\d+){0,2})(?:[^\d]|$)`)
	archArm64Pattern   = regexp.MustCompile(`(?:^|[-_.])(arm64|aarch64)(?:[-_.]|$)`)
	archX64Pattern     = regexp.MustCompile(`(?:^|[-_.])(x64|amd64|x86-64)(?:[-_.]|$)`)
	archX86Pattern     = regexp.MustCompile(`(?:^|[-_.])(x86|i386|i686|win32)(?:[-_.]|$)`)
)

func extOf(name string) string {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".appimage") {
		return ".appimage"
	}
	return path.Ext(lower)
}

// fromFileName 从文件名里猜版本号与架构：Voyage-1.4.2-x64-setup.exe → 1.4.2、x64。
func fromFileName(name string) (version, arch string) {
	if m := fileVersionPattern.FindStringSubmatch(name); m != nil {
		version = m[1]
	}
	lower := strings.ToLower(name)
	for _, candidate := range []string{"arm64-v8a", "armeabi-v7a", "x86_64", "universal"} {
		if strings.Contains(lower, candidate) {
			return version, candidate
		}
	}
	switch {
	case archArm64Pattern.MatchString(lower):
		arch = "arm64"
	case archX64Pattern.MatchString(lower):
		arch = "x64"
	case archX86Pattern.MatchString(lower):
		arch = "x86"
	}
	return version, arch
}

// abiForAndroid 只带一种架构才是分架构包；没有原生库或多架构合包都算通用包。
func abiForAndroid(nativeAbis []string) string {
	if len(nativeAbis) == 1 && nativeAbis[0] != "armeabi" {
		return nativeAbis[0]
	}
	return "universal"
}

func collectAbis(zr *zip.Reader, prefix string) []string {
	found := map[string]struct{}{}
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, prefix) || !strings.HasSuffix(f.Name, ".so") {
			continue
		}
		if abi, _, ok := strings.Cut(strings.TrimPrefix(f.Name, prefix), "/"); ok && abi != "" {
			found[abi] = struct{}{}
		}
	}
	out := make([]string, 0, len(found))
	for _, abi := range knownAbis {
		if _, ok := found[abi]; ok {
			out = append(out, abi)
			delete(found, abi)
		}
	}
	rest := make([]string, 0, len(found))
	for abi := range found {
		rest = append(rest, abi)
	}
	slices.Sort(rest)
	return append(out, rest...)
}

func zipFile(zr *zip.Reader, name string) *zip.File {
	for _, f := range zr.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// readZip 读一个条目，超过 limit 字节视为异常并返回错误。
func readZip(zr *zip.Reader, name string, limit int64) ([]byte, error) {
	f := zipFile(zr, name)
	if f == nil {
		return nil, nil
	}
	if f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("%s 超过 %d 字节", name, limit)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s 超过 %d 字节", name, limit)
	}
	return data, nil
}

// Inspect 解析一个安装包。r 必须支持随机读取（ZIP 的中央目录在文件末尾）。
// 文件不是有效安装包时返回带中文说明的错误；能读出多少信息就返回多少，读不出的项写进 Warnings。
func Inspect(r io.ReaderAt, size int64, fileName string) (*Info, error) {
	ext := extOf(fileName)
	version, arch := fromFileName(fileName)
	info := &Info{
		Kind:        KindUnknown,
		Platform:    "android",
		FileName:    fileName,
		FileSize:    size,
		NativeAbis:  []string{},
		Abi:         "universal",
		Permissions: []string{},
		Features:    []string{},
		Warnings:    []string{},
	}
	if arch != "" {
		info.Abi = arch
	}

	if platform, ok := desktopPlatforms[ext]; ok {
		info.Kind = KindDesktop
		info.Platform = platform
		info.VersionName = version
		if ext == ".exe" {
			inspectWindowsExe(r, size, info)
			return info, nil
		}
		if version == "" {
			info.Warnings = append(info.Warnings, "桌面安装包无法读取内部版本信息，请确认版本号")
		}
		return info, nil
	}

	zr, err := zip.NewReader(r, size)
	if err != nil {
		if slices.Contains([]string{".apk", ".apks", ".aab", ".ipa", ".hap", ".zip"}, ext) {
			return nil, fmt.Errorf("文件不是有效的安装包（无法按 ZIP 读取）")
		}
		info.VersionName = version
		info.Platform = "all"
		info.Warnings = append(info.Warnings, "无法识别的文件类型，只记录文件本身")
		return info, nil
	}

	switch {
	case ext == ".aab" || zipFile(zr, "base/manifest/AndroidManifest.xml") != nil:
		info.Kind = KindAAB
		info.NativeAbis = collectAbis(zr, "base/lib/")
		info.Abi = "universal"
		info.VersionName = version
		info.Warnings = append(info.Warnings, "AAB 需由应用商店生成安装包，手机无法直接安装；服务端只记录文件，版本信息请手动填写")
	case zipFile(zr, "AndroidManifest.xml") != nil:
		info.Kind = KindAPK
		inspectAPK(zr, r, size, info)
	case ext == ".ipa" || hasPrefix(zr, "Payload/"):
		info.Kind = KindIPA
		info.Platform = "ios"
		inspectIPA(zr, info)
	case ext == ".hap" || zipFile(zr, "module.json") != nil:
		info.Kind = KindHAP
		info.Platform = "harmony"
		inspectHAP(zr, info)
	default:
		info.VersionName = version
		info.Platform = "all"
	}
	return info, nil
}

func hasPrefix(zr *zip.Reader, prefix string) bool {
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, prefix) {
			return true
		}
	}
	return false
}

var plistPathPattern = regexp.MustCompile(`^Payload/[^/]+\.app/Info\.plist$`)

func inspectIPA(zr *zip.Reader, info *Info) {
	info.Abi = "universal"
	var plistPath string
	for _, f := range zr.File {
		if plistPathPattern.MatchString(f.Name) {
			plistPath = f.Name
			break
		}
	}
	if plistPath == "" {
		info.Warnings = append(info.Warnings, "没有找到 Info.plist")
		return
	}
	data, err := readZip(zr, plistPath, 8<<20)
	if err != nil || data == nil {
		info.Warnings = append(info.Warnings, "Info.plist 读取失败")
		return
	}
	var doc map[string]any
	if _, err := plist.Unmarshal(data, &doc); err != nil {
		info.Warnings = append(info.Warnings, "Info.plist 格式错误")
		return
	}
	str := func(key string) string {
		value, _ := doc[key].(string)
		return value
	}
	info.PackageName = str("CFBundleIdentifier")
	info.AppName = firstNonEmpty(str("CFBundleDisplayName"), str("CFBundleName"))
	info.VersionName = str("CFBundleShortVersionString")
	if build := str("CFBundleVersion"); build != "" {
		if code, err := strconv.ParseInt(build, 10, 64); err == nil {
			info.VersionCode = code
		} else {
			info.Warnings = append(info.Warnings, fmt.Sprintf("构建号「%s」不是整数，请手动填写版本码", build))
		}
	}
	if minOS := str("MinimumOSVersion"); minOS != "" {
		info.MinOSLabel = "iOS " + minOS
	}
}

func inspectHAP(zr *zip.Reader, info *Info) {
	info.NativeAbis = collectAbis(zr, "libs/")
	info.Abi = abiForAndroid(info.NativeAbis)
	data, _ := readZip(zr, "module.json", 8<<20)
	if data == nil {
		data, _ = readZip(zr, "config.json", 8<<20)
	}
	if data == nil {
		info.Warnings = append(info.Warnings, "没有找到 module.json")
		return
	}
	var doc struct {
		App struct {
			BundleName    string          `json:"bundleName"`
			VersionName   string          `json:"versionName"`
			VersionCode   json.Number     `json:"versionCode"`
			MinAPIVersion json.Number     `json:"minAPIVersion"`
			TargetAPI     json.Number     `json:"targetAPIVersion"`
			Label         string          `json:"label"`
			Version       json.RawMessage `json:"version"`
			APIVersion    struct {
				Compatible json.Number `json:"compatible"`
			} `json:"apiVersion"`
		} `json:"app"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		info.Warnings = append(info.Warnings, "module.json 格式错误")
		return
	}
	app := doc.App
	info.PackageName = app.BundleName
	info.VersionName = app.VersionName
	code := app.VersionCode
	if len(app.Version) > 0 {
		// 旧版 config.json：app.version = {name, code}
		var legacy struct {
			Name string      `json:"name"`
			Code json.Number `json:"code"`
		}
		if json.Unmarshal(app.Version, &legacy) == nil {
			info.VersionName = firstNonEmpty(info.VersionName, legacy.Name)
			if code == "" {
				code = legacy.Code
			}
		}
	}
	if n, err := code.Int64(); err == nil {
		info.VersionCode = n
	}
	minAPI := app.MinAPIVersion
	if minAPI == "" {
		minAPI = app.APIVersion.Compatible
	}
	if n, err := minAPI.Int64(); err == nil && n > 0 {
		info.MinSdk = int(n)
		info.MinOSLabel = fmt.Sprintf("HarmonyOS API %d", n)
	}
	if n, err := app.TargetAPI.Int64(); err == nil {
		info.TargetSdk = int(n)
	}
	if app.Label != "" && !strings.HasPrefix(app.Label, "$") {
		info.AppName = app.Label
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
