package pkginspect

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"io"
	"regexp"
	"strings"

	"github.com/shogo82148/androidbinary"
)

// 二进制清单与资源表的解码用 shogo82148/androidbinary（MIT）。

// leanback 电视专用包的标志：清单里必需（required 不为 false）的 android.software.leanback。
// 这样的包平台填 android_tv，检测时只发给电视版，不会被当成手机升级包。
const leanback = "android.software.leanback"

type manifestName struct {
	Name androidbinary.String `xml:"http://schemas.android.com/apk/res/android name,attr"`
}

type manifestFeature struct {
	Name     androidbinary.String `xml:"http://schemas.android.com/apk/res/android name,attr"`
	Required androidbinary.String `xml:"http://schemas.android.com/apk/res/android required,attr"`
}

type androidManifest struct {
	Package     androidbinary.String `xml:"package,attr"`
	VersionCode androidbinary.Int32  `xml:"http://schemas.android.com/apk/res/android versionCode,attr"`
	VersionName androidbinary.String `xml:"http://schemas.android.com/apk/res/android versionName,attr"`
	CompileSdk  androidbinary.Int32  `xml:"http://schemas.android.com/apk/res/android compileSdkVersion,attr"`
	SDK         struct {
		Min    androidbinary.Int32 `xml:"http://schemas.android.com/apk/res/android minSdkVersion,attr"`
		Target androidbinary.Int32 `xml:"http://schemas.android.com/apk/res/android targetSdkVersion,attr"`
	} `xml:"uses-sdk"`
	Permissions      []manifestName    `xml:"uses-permission"`
	PermissionsSdk23 []manifestName    `xml:"uses-permission-sdk-23"`
	Features         []manifestFeature `xml:"uses-feature"`
	App              struct {
		Label      androidbinary.String `xml:"http://schemas.android.com/apk/res/android label,attr"`
		Icon       androidbinary.String `xml:"http://schemas.android.com/apk/res/android icon,attr"`
		RoundIcon  androidbinary.String `xml:"http://schemas.android.com/apk/res/android roundIcon,attr"`
		Debuggable androidbinary.String `xml:"http://schemas.android.com/apk/res/android debuggable,attr"`
		TestOnly   androidbinary.String `xml:"http://schemas.android.com/apk/res/android testOnly,attr"`
	} `xml:"application"`
}

// text 取属性的字符串值；引用解析不出来（没有资源表、资源缺失）时返回空串。
func text(v androidbinary.String) (out string) {
	defer func() {
		if recover() != nil {
			out = ""
		}
	}()
	s, err := v.String()
	if err != nil || androidbinary.IsResID(s) {
		return ""
	}
	return s
}

func number(v androidbinary.Int32) (out int64) {
	defer func() {
		if recover() != nil {
			out = 0
		}
	}()
	n, err := v.Int32()
	if err != nil {
		return 0
	}
	return int64(n)
}

func inspectAPK(zr *zip.Reader, r io.ReaderAt, size int64, info *Info) {
	manifestBytes, err := readZip(zr, "AndroidManifest.xml", 16<<20)
	if err != nil || manifestBytes == nil {
		info.Warnings = append(info.Warnings, "没有找到可解析的 AndroidManifest.xml")
		return
	}
	var table *androidbinary.TableFile
	if arsc, err := readZip(zr, "resources.arsc", 128<<20); err == nil && arsc != nil {
		if parsed, err := androidbinary.NewTableFile(bytes.NewReader(arsc)); err == nil {
			table = parsed
		}
	}
	if table == nil {
		info.Warnings = append(info.Warnings, "资源表解析失败，应用名与图标可能缺失")
	}
	xmlFile, err := androidbinary.NewXMLFile(bytes.NewReader(manifestBytes))
	if err != nil {
		info.Warnings = append(info.Warnings, "AndroidManifest.xml 解析失败")
		return
	}
	var m androidManifest
	if err := xmlFile.Decode(&m, table, nil); err != nil {
		info.Warnings = append(info.Warnings, "AndroidManifest.xml 解析失败")
		return
	}
	applyManifest(&m, info)

	if table != nil {
		info.IconDataURL = resolveIcon(zr, table, m.App.Icon, m.App.RoundIcon)
	}
	info.NativeAbis = collectAbis(zr, "lib/")
	info.Abi = abiForAndroid(info.NativeAbis)

	signer, err := ReadAPKSigner(r, size)
	switch {
	case err == nil && signer != nil:
		info.Signer = signer
	case hasV1Signature(zr):
		info.Warnings = append(info.Warnings, "只有 v1 签名，Android 11 起部分设备会拒绝安装")
	case err == nil:
		info.Warnings = append(info.Warnings, "安装包未签名，无法安装")
	}
	if text(m.App.Debuggable) == "true" {
		info.Warnings = append(info.Warnings, "这是可调试（debuggable）版本")
	}
	if text(m.App.TestOnly) == "true" {
		info.Warnings = append(info.Warnings, "这是 testOnly 安装包，普通方式无法安装")
	}
}

func applyManifest(m *androidManifest, info *Info) {
	info.PackageName = text(m.Package)
	info.VersionCode = number(m.VersionCode)
	info.VersionName = text(m.VersionName)
	info.CompileSdk = int(number(m.CompileSdk))
	info.MinSdk = int(number(m.SDK.Min))
	if info.MinSdk == 0 {
		info.MinSdk = 1
	}
	info.TargetSdk = int(number(m.SDK.Target))
	if info.TargetSdk == 0 {
		info.TargetSdk = info.MinSdk
	}
	info.MinOSLabel = AndroidVersionLabel(info.MinSdk)
	info.AppName = text(m.App.Label)
	for _, p := range append(append([]manifestName{}, m.Permissions...), m.PermissionsSdk23...) {
		if name := text(p.Name); name != "" {
			info.Permissions = append(info.Permissions, name)
		}
	}
	for _, f := range m.Features {
		name := text(f.Name)
		if name == "" {
			continue
		}
		info.Features = append(info.Features, name)
		if name == leanback && text(f.Required) != "false" {
			info.Platform = "android_tv"
		}
	}
}

var bitmapPattern = regexp.MustCompile(`(?i)\.(png|webp|jpe?g)$`)

const iconMaxBytes = 512 << 10

// resolveIcon 按高密度、Android 8 以前的配置取图标：这样拿到的是位图而不是自适应图标的 XML。
// 只有矢量自适应图标的应用取不到位图，返回空串。
func resolveIcon(zr *zip.Reader, table *androidbinary.TableFile, refs ...androidbinary.String) string {
	configs := []*androidbinary.ResTableConfig{
		{Density: 640, SDKVersion: 25},
		{Density: 480, SDKVersion: 25},
		{Density: 640},
		nil,
	}
	for _, ref := range refs {
		for _, config := range configs {
			p := text(ref.WithTableFile(table).WithResTableConfig(config))
			if p == "" || !bitmapPattern.MatchString(p) {
				continue
			}
			data, err := readZip(zr, p, iconMaxBytes)
			if err != nil || len(data) == 0 {
				continue
			}
			return "data:" + imageMime(p) + ";base64," + base64.StdEncoding.EncodeToString(data)
		}
	}
	return ""
}

func imageMime(p string) string {
	lower := strings.ToLower(p)
	switch {
	case strings.HasSuffix(lower, ".webp"):
		return "image/webp"
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "image/jpeg"
	default:
		return "image/png"
	}
}

var v1SignaturePattern = regexp.MustCompile(`(?i)^META-INF/.+\.(RSA|DSA|EC)$`)

func hasV1Signature(zr *zip.Reader) bool {
	for _, f := range zr.File {
		if v1SignaturePattern.MatchString(f.Name) {
			return true
		}
	}
	return false
}
