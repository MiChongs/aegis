// Package pkginspect 在服务端解析安装包，提取发布表单需要的信息。
//
//	APK   清单（包名、版本、SDK、权限、特性）、资源表（应用名、位图图标）、lib/ 下的 ABI、v2/v3 签名证书
//	AAB   protobuf 清单、base/lib/ 下的 ABI（bundle.go）
//	APKS / XAPK / APKM  主包按 APK 解析，架构合并各分包（bundle.go）
//	HAP   module.json（包名、版本、API 版本）、libs/ 下的 ABI；HarmonyOS 的 .app 读 pack.info 与内含的 hap（bundle.go）
//	IPA   Info.plist（Bundle ID、版本、最低系统、应用名）、图标
//	EXE   架构、版本资源（产品名、版本、版本码）、图标、Authenticode 签名证书（windows.go）
//	MSI   Property 表与摘要信息（msi.go）；MSIX / APPX 与合包读清单（msix.go）
//	macOS pkg 的 Distribution / PackageInfo、zip 里的 .app；dmg 只核对格式（apple.go）
//	Linux deb 的 control、rpm 的头部、AppImage 的 ELF 架构（linux.go）
//	wgt   uni-app 热更新包的 manifest.json（bundle.go）
//	其他  从文件名里找版本号
//
// 所有读取都有上限，长度与偏移以文件里的声明为准之前先核对范围；内层压缩包未压缩时直接随机读取。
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
	"strings"
)

// 种类。
const (
	KindAPK     = "apk"
	KindAAB     = "aab"
	KindAPKS    = "apks" // 分包集合：apks / xapk / apkm
	KindIPA     = "ipa"
	KindHAP     = "hap" // 含 HarmonyOS 的 .app
	KindWGT     = "wgt"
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
	// BuildNumber 包里写的原始构建号：苹果的 CFBundleVersion、rpm 的 RELEASE
	BuildNumber string `json:"buildNumber,omitempty"`
	// Publisher 发布者：MSI 的 Manufacturer、MSIX 的发布者、deb 的 Maintainer、rpm 的 Vendor
	Publisher string `json:"publisher,omitempty"`
	// ProductCode MSI 的产品代码（GUID）
	ProductCode string `json:"productCode,omitempty"`
	// InstalledSize 安装后占用的字节数（deb、rpm、pkg）
	InstalledSize int64 `json:"installedSize,omitempty"`
	MinSdk        int   `json:"minSdk,omitempty"`
	TargetSdk     int   `json:"targetSdk,omitempty"`
	CompileSdk    int   `json:"compileSdk,omitempty"`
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

// zipExtensions 必须能按 ZIP 打开的扩展名，打不开就是坏文件。
var zipExtensions = []string{".apk", ".apks", ".xapk", ".apkm", ".aab", ".ipa", ".hap", ".app", ".wgt", ".zip"}

var apkBundleExtensions = []string{".apks", ".xapk", ".apkm"}

var knownAbis = []string{"arm64-v8a", "armeabi-v7a", "armeabi", "x86_64", "x86", "riscv64", "mips", "mips64"}

var desktopPlatforms = map[string]string{
	".exe": "windows", ".msi": "windows", ".msix": "windows", ".appx": "windows",
	".msixbundle": "windows", ".appxbundle": "windows",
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
	return sortAbis(found)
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
// 解析的是来历不明的文件，解析库对坏数据 panic 时同样按「读不出」处理。
func Inspect(r io.ReaderAt, size int64, fileName string) (result *Info, err error) {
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
	defer func() {
		if recover() != nil {
			info.warn("安装包结构异常，信息可能不完整")
			result, err = info, nil
		}
	}()

	if platform, ok := desktopPlatforms[ext]; ok {
		info.Kind = KindDesktop
		info.Platform = platform
		info.VersionName = version
		if ext == ".exe" {
			inspectWindowsExe(r, size, info)
			return info, nil
		}
		if err := inspectDesktop(ext, r, size, info); err != nil {
			info.warn("安装包内部信息读取失败：" + err.Error())
		}
		if info.VersionName == "" {
			info.warn("桌面安装包无法读取内部版本信息，请确认版本号")
		}
		return info, nil
	}

	zr, err := zip.NewReader(r, size)
	if err != nil {
		if slices.Contains(zipExtensions, ext) {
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
		info.VersionName = version
		inspectAAB(zr, info)
	case zipFile(zr, "AndroidManifest.xml") != nil:
		info.Kind = KindAPK
		inspectAPK(zr, r, size, info)
	case slices.Contains(apkBundleExtensions, ext):
		info.Kind = KindAPKS
		info.VersionName = version
		inspectAPKBundle(zr, r, size, info)
	case ext == ".app":
		info.Kind = KindHAP
		info.Platform = "harmony"
		info.VersionName = version
		inspectHarmonyApp(zr, r, size, info)
	case ext == ".wgt":
		info.Kind = KindWGT
		info.Platform = "all"
		info.VersionName = version
		inspectWGT(zr, info)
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
		if plistPath := findMacPlist(zr); plistPath != "" {
			info.Kind = KindDesktop
			info.Platform = "macos"
			inspectMacApp(zr, plistPath, info)
		}
	}
	return info, nil
}

func inspectDesktop(ext string, r io.ReaderAt, size int64, info *Info) error {
	switch ext {
	case ".msi":
		return inspectMSI(r, size, info)
	case ".msix", ".appx", ".msixbundle", ".appxbundle":
		return inspectMSIX(r, size, info)
	case ".dmg":
		return inspectDMG(r, size, info)
	case ".pkg":
		return inspectPkg(r, size, info)
	case ".deb":
		return inspectDeb(r, size, info)
	case ".rpm":
		return inspectRPM(r, size, info)
	case ".appimage":
		return inspectAppImage(r, size, info)
	}
	return nil
}

func (info *Info) warn(message string) {
	if !slices.Contains(info.Warnings, message) {
		info.Warnings = append(info.Warnings, message)
	}
}

func (info *Info) warnMissingVersionCode() {
	if info.VersionCode == 0 {
		info.warn("安装包没有写入版本码，请手动填写")
	}
}

// applyDesktopVersion 写入包内的版本号；「1.4.2+42」这样的构建号后缀与 exe 同一规则作为版本码，已有版本码时不覆盖。
// 包内没有版本号时保留从文件名猜到的那个。
func (info *Info) applyDesktopVersion(text string) {
	name, code := splitWindowsVersion(strings.TrimSpace(text))
	info.VersionName = firstNonEmpty(name, info.VersionName)
	if info.VersionCode == 0 {
		info.VersionCode = code
	}
	info.warnMissingVersionCode()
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
	doc, err := readPlist(zr, plistPath)
	if err != nil {
		info.warn(err.Error())
		return
	}
	applyBundlePlist(doc, info)
	info.IconDataURL = ipaIcon(zr)
	if minOS := plistString(doc, "MinimumOSVersion"); minOS != "" {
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
