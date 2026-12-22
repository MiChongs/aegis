package pkginspect

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/encoding/protowire"
)

// 包里还有包的格式与 AAB：
//
//	AAB               base/manifest/AndroidManifest.xml，protobuf 编码（aapt.pb.XmlNode）
//	APKS / XAPK / APKM  base apk 按普通 APK 解析，架构合并 base 与各 split；清单 manifest.json（XAPK）、info.json（APKM）补缺
//	HarmonyOS .app    pack.info 与内含的各个 hap
//	wgt               uni-app 热更新资源包的 manifest.json

// nestedMaxBytes 一次解析里为内层压缩包解压到临时文件的总上限。
const nestedMaxBytes = 512 << 20

// nestedOpener 打开 ZIP 里的 ZIP：未压缩的条目直接在原文件上随机读取，压缩过的先解压到临时文件。
type nestedOpener struct {
	r      io.ReaderAt
	size   int64
	budget int64
	files  []*os.File
}

func newNestedOpener(r io.ReaderAt, size int64) *nestedOpener {
	return &nestedOpener{r: r, size: size, budget: nestedMaxBytes}
}

func (o *nestedOpener) close() {
	for _, f := range o.files {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}
}

func (o *nestedOpener) open(f *zip.File) (*zip.Reader, io.ReaderAt, int64, error) {
	if f.Flags&1 != 0 {
		return nil, nil, 0, errors.New("条目已加密")
	}
	if f.Method == zip.Store {
		off, err := f.DataOffset()
		if err != nil {
			return nil, nil, 0, err
		}
		n := int64(f.CompressedSize64)
		if n < 0 || off > o.size || n > o.size-off {
			return nil, nil, 0, errors.New("条目超出文件范围")
		}
		section := io.NewSectionReader(o.r, off, n)
		zr, err := zip.NewReader(section, n)
		return zr, section, n, err
	}
	if f.UncompressedSize64 > uint64(o.budget) {
		return nil, nil, 0, errors.New("内层安装包过大")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, nil, 0, err
	}
	defer rc.Close()
	tmp, err := os.CreateTemp("", "aegis-pkginspect-*.zip")
	if err != nil {
		return nil, nil, 0, err
	}
	o.files = append(o.files, tmp)
	n, err := io.Copy(tmp, io.LimitReader(rc, o.budget+1))
	if err != nil {
		return nil, nil, 0, err
	}
	if o.budget -= n; o.budget < 0 {
		return nil, nil, 0, errors.New("内层安装包过大")
	}
	zr, err := zip.NewReader(tmp, n)
	return zr, tmp, n, err
}

// ── AAB ──────────────────────────

const (
	pbMaxDepth    = 64
	pbMaxElements = 100_000
)

type pbElement struct {
	name     string
	attrs    map[string]string
	children []*pbElement
}

func (e *pbElement) find(name string) []*pbElement {
	var out []*pbElement
	for _, child := range e.children {
		if child.name == name {
			out = append(out, child)
		}
	}
	return out
}

// pbEach 逐个字段回调；长度前缀字段给 value，变长整数字段给 varint，其余类型跳过。
func pbEach(data []byte, visit func(field protowire.Number, value []byte, varint uint64, isVarint bool)) error {
	for len(data) > 0 {
		field, kind, n := protowire.ConsumeTag(data)
		if n < 0 {
			return protowire.ParseError(n)
		}
		data = data[n:]
		switch kind {
		case protowire.BytesType:
			value, n := protowire.ConsumeBytes(data)
			if n < 0 {
				return protowire.ParseError(n)
			}
			visit(field, value, 0, false)
			data = data[n:]
		case protowire.VarintType:
			value, n := protowire.ConsumeVarint(data)
			if n < 0 {
				return protowire.ParseError(n)
			}
			visit(field, nil, value, true)
			data = data[n:]
		default:
			n := protowire.ConsumeFieldValue(field, kind, data)
			if n < 0 {
				return protowire.ParseError(n)
			}
			data = data[n:]
		}
	}
	return nil
}

type protoXMLParser struct{ elements int }

// node XmlNode{element=1} → XmlElement{name=3, attribute=4, child=5}；文本节点返回 nil。
func (p *protoXMLParser) node(data []byte, depth int) (*pbElement, error) {
	if p.elements++; depth > pbMaxDepth || p.elements > pbMaxElements {
		return nil, errors.New("清单层级或元素过多")
	}
	var body []byte
	if err := pbEach(data, func(field protowire.Number, value []byte, _ uint64, _ bool) {
		if field == 1 && value != nil {
			body = value
		}
	}); err != nil || body == nil {
		return nil, err
	}
	el := &pbElement{attrs: map[string]string{}}
	var inner error
	err := pbEach(body, func(field protowire.Number, value []byte, _ uint64, isVarint bool) {
		if inner != nil || isVarint {
			return
		}
		switch field {
		case 3:
			el.name = string(value)
		case 4:
			if name, text := protoAttribute(value); name != "" {
				el.attrs[name] = text
			}
		case 5:
			child, err := p.node(value, depth+1)
			if err != nil {
				inner = err
			} else if child != nil {
				el.children = append(el.children, child)
			}
		}
	})
	return el, errors.Join(err, inner)
}

// protoAttribute XmlAttribute{name=2, value=3, compiled_item=6}；没有文本值时取
// Item{prim=7} → Primitive{int_decimal=6, int_hexadecimal=7, boolean=8} 里的整数。
func protoAttribute(data []byte) (name, text string) {
	var item, prim []byte
	_ = pbEach(data, func(field protowire.Number, value []byte, _ uint64, _ bool) {
		switch field {
		case 2:
			name = string(value)
		case 3:
			text = string(value)
		case 6:
			item = value
		}
	})
	if text != "" {
		return name, text
	}
	_ = pbEach(item, func(field protowire.Number, value []byte, _ uint64, _ bool) {
		if field == 7 {
			prim = value
		}
	})
	_ = pbEach(prim, func(field protowire.Number, _ []byte, varint uint64, isVarint bool) {
		if isVarint && field >= 6 && field <= 8 {
			text = strconv.FormatUint(varint, 10)
		}
	})
	return name, text
}

func inspectAAB(zr *zip.Reader, info *Info) {
	info.NativeAbis = collectAbis(zr, "base/lib/")
	info.Abi = "universal"
	info.warn("AAB 需由应用商店生成安装包，手机无法直接安装")
	data, err := readZip(zr, "base/manifest/AndroidManifest.xml", 16<<20)
	var manifest *pbElement
	if err == nil && data != nil {
		manifest, err = new(protoXMLParser).node(data, 0)
	}
	if err != nil || manifest == nil {
		info.warn("没有找到可解析的清单")
		return
	}
	number := func(el *pbElement, name string) int64 {
		n, _ := strconv.ParseInt(el.attrs[name], 10, 64)
		return max(n, 0)
	}
	info.PackageName = manifest.attrs["package"]
	info.VersionCode = number(manifest, "versionCode")
	if name := manifest.attrs["versionName"]; !strings.HasPrefix(name, "@") {
		info.VersionName = firstNonEmpty(name, info.VersionName)
	}
	info.CompileSdk = int(number(manifest, "compileSdkVersion"))
	for _, sdk := range manifest.find("uses-sdk") {
		info.MinSdk = int(number(sdk, "minSdkVersion"))
		info.TargetSdk = int(number(sdk, "targetSdkVersion"))
	}
	info.MinOSLabel = AndroidVersionLabel(info.MinSdk)
	for _, app := range manifest.find("application") {
		if label := app.attrs["label"]; !strings.HasPrefix(label, "@") {
			info.AppName = label
		}
	}
	for _, el := range append(manifest.find("uses-permission"), manifest.find("uses-permission-sdk-23")...) {
		if name := el.attrs["name"]; name != "" {
			info.Permissions = append(info.Permissions, name)
		}
	}
	for _, el := range manifest.find("uses-feature") {
		name := el.attrs["name"]
		if name == "" {
			continue
		}
		info.Features = append(info.Features, name)
		if required := el.attrs["required"]; name == leanback && required != "false" && required != "0" {
			info.Platform = "android_tv"
		}
	}
}

// ── APKS / XAPK / APKM ──────────────────────────

// looseInt 接受数字、数字字符串，其余写法记作 0：第三方打包工具写出来的类型并不统一。
type looseInt int64

func (n *looseInt) UnmarshalJSON(data []byte) error {
	value, err := strconv.ParseInt(strings.Trim(string(data), `" `), 10, 64)
	if err == nil && value > 0 {
		*n = looseInt(value)
	}
	return nil
}

// decodeJSON 个别字段类型不符时保留其余字段。
func decodeJSON(data []byte, v any) bool {
	err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), v)
	var mismatch *json.UnmarshalTypeError
	return err == nil || errors.As(err, &mismatch)
}

type xapkManifest struct {
	PackageName string   `json:"package_name"`
	Name        string   `json:"name"`
	VersionCode looseInt `json:"version_code"`
	VersionName string   `json:"version_name"`
	MinSdk      looseInt `json:"min_sdk_version"`
	TargetSdk   looseInt `json:"target_sdk_version"`
	Icon        string   `json:"icon"`
	SplitApks   []struct {
		File string `json:"file"`
		ID   string `json:"id"`
	} `json:"split_apks"`
}

type apkmInfo struct {
	PackageName string   `json:"pname"`
	AppName     string   `json:"app_name"`
	Title       string   `json:"apk_title"`
	VersionName string   `json:"release_version"`
	VersionCode looseInt `json:"versioncode"`
	MinSdk      looseInt `json:"min_api"`
}

var splitAbiPattern = regexp.MustCompile(`(?:^|[._-])(arm64_v8a|armeabi_v7a|armeabi|x86_64|x86|riscv64|mips64|mips)(?:[._-]|$)`)

// splitAbi 从分包文件名认架构：split_config.arm64_v8a.apk、base-x86_64.apk → arm64-v8a、x86_64。
func splitAbi(name string) string {
	stem := strings.TrimSuffix(strings.ToLower(path.Base(name)), ".apk")
	m := splitAbiPattern.FindStringSubmatch(strings.ReplaceAll(strings.ReplaceAll(stem, "arm64-v8a", "arm64_v8a"), "armeabi-v7a", "armeabi_v7a"))
	if m == nil {
		return ""
	}
	switch m[1] {
	case "arm64_v8a":
		return "arm64-v8a"
	case "armeabi_v7a":
		return "armeabi-v7a"
	}
	return m[1]
}

// pickBaseAPK 主包：清单指定的 → 约定的文件名 → 以包名命名的 → 不像配置分包的里面最大的一个。
func pickBaseAPK(apks []*zip.File, declared, packageName string) *zip.File {
	for _, name := range []string{declared, "base.apk", "splits/base-master.apk", "universal.apk", packageName + ".apk"} {
		for _, f := range apks {
			if name != "" && f.Name == name {
				return f
			}
		}
	}
	var best *zip.File
	bestIsSplit := true
	for _, f := range apks {
		base := strings.ToLower(path.Base(f.Name))
		isSplit := strings.HasPrefix(base, "split_") || strings.HasPrefix(base, "config.") || (strings.HasPrefix(base, "base-") && base != "base-master.apk")
		if best == nil || (bestIsSplit && !isSplit) || (bestIsSplit == isSplit && f.UncompressedSize64 > best.UncompressedSize64) {
			best, bestIsSplit = f, isSplit
		}
	}
	return best
}

func sortAbis(found map[string]struct{}) []string {
	out := []string{}
	for _, abi := range knownAbis {
		if _, ok := found[abi]; ok {
			out = append(out, abi)
			delete(found, abi)
		}
	}
	rest := []string{}
	for abi := range found {
		rest = append(rest, abi)
	}
	slices.Sort(rest)
	return append(out, rest...)
}

func inspectAPKBundle(zr *zip.Reader, r io.ReaderAt, size int64, info *Info) {
	var xapk xapkManifest
	var apkm apkmInfo
	if data, _ := readZip(zr, "manifest.json", 4<<20); data != nil && !decodeJSON(data, &xapk) {
		info.warn("manifest.json 格式错误")
	}
	if data, _ := readZip(zr, "info.json", 4<<20); data != nil && !decodeJSON(data, &apkm) {
		info.warn("info.json 格式错误")
	}
	declared := ""
	for _, split := range xapk.SplitApks {
		if split.ID == "base" {
			declared = split.File
		}
	}

	var apks []*zip.File
	for _, f := range zr.File {
		if strings.HasSuffix(strings.ToLower(f.Name), ".apk") {
			apks = append(apks, f)
		}
	}
	base := pickBaseAPK(apks, declared, xapk.PackageName)
	fallbackVersion := info.VersionName
	if base == nil {
		info.warn("没有找到 APK 文件")
	} else {
		opener := newNestedOpener(r, size)
		defer opener.close()
		inner, innerReader, innerSize, err := opener.open(base)
		if err == nil && zipFile(inner, "AndroidManifest.xml") == nil {
			err = errors.New("没有 AndroidManifest.xml")
		}
		if err != nil {
			info.warn(fmt.Sprintf("主安装包 %s 无法解析：%v", path.Base(base.Name), err))
		} else {
			inspectAPK(inner, innerReader, innerSize, info)
		}
	}

	found := map[string]struct{}{}
	for _, abi := range info.NativeAbis {
		found[abi] = struct{}{}
	}
	for _, f := range apks {
		if abi := splitAbi(f.Name); abi != "" {
			found[abi] = struct{}{}
		}
	}
	info.NativeAbis = sortAbis(found)
	info.Abi = abiForAndroid(info.NativeAbis)

	info.PackageName = firstNonEmpty(info.PackageName, xapk.PackageName, apkm.PackageName)
	info.AppName = firstNonEmpty(info.AppName, xapk.Name, apkm.AppName, apkm.Title)
	info.VersionName = firstNonEmpty(info.VersionName, xapk.VersionName, apkm.VersionName, fallbackVersion)
	if info.VersionCode == 0 {
		info.VersionCode = int64(max(xapk.VersionCode, apkm.VersionCode))
	}
	if info.MinSdk == 0 {
		info.MinSdk = int(max(xapk.MinSdk, apkm.MinSdk))
		info.MinOSLabel = AndroidVersionLabel(info.MinSdk)
	}
	if info.TargetSdk == 0 {
		info.TargetSdk = int(xapk.TargetSdk)
	}
	if info.IconDataURL == "" {
		for _, name := range []string{xapk.Icon, "icon.png"} {
			if data, err := readZip(zr, name, iconMaxBytes); err == nil && len(data) > 0 && bitmapPattern.MatchString(name) {
				info.IconDataURL = "data:" + imageMime(name) + ";base64," + base64.StdEncoding.EncodeToString(data)
				break
			}
		}
	}
	info.warn("分包安装包不能直接安装，需要用支持该格式的安装器")
}

// ── HarmonyOS .app ──────────────────────────

type harmonyPackInfo struct {
	Summary struct {
		App struct {
			BundleName string `json:"bundleName"`
			Version    struct {
				Name string   `json:"name"`
				Code looseInt `json:"code"`
			} `json:"version"`
		} `json:"app"`
		Modules []struct {
			APIVersion struct {
				Compatible looseInt `json:"compatible"`
				Target     looseInt `json:"target"`
			} `json:"apiVersion"`
		} `json:"modules"`
	} `json:"summary"`
	Packages []struct {
		Name       string `json:"name"`
		ModuleType string `json:"moduleType"`
	} `json:"packages"`
}

const harmonyMaxModules = 64

func inspectHarmonyApp(zr *zip.Reader, r io.ReaderAt, size int64, info *Info) {
	var pack harmonyPackInfo
	data, _ := readZip(zr, "pack.info", 8<<20)
	packOK := data != nil && decodeJSON(data, &pack)
	if !packOK {
		info.warn("没有找到可解析的 pack.info")
	}
	entry := ""
	for _, p := range pack.Packages {
		if p.ModuleType == "entry" && entry == "" {
			entry = p.Name + ".hap"
		}
	}
	var modules []*zip.File
	for _, f := range zr.File {
		name := strings.ToLower(f.Name)
		if strings.HasSuffix(name, ".hap") || strings.HasSuffix(name, ".hsp") {
			modules = append(modules, f)
		}
	}
	// 入口模块排最前，应用名等信息以它为准
	slices.SortStableFunc(modules, func(a, b *zip.File) int {
		rank := func(f *zip.File) int {
			switch {
			case f.Name == entry:
				return 0
			case strings.HasSuffix(strings.ToLower(f.Name), ".hap"):
				return 1
			}
			return 2
		}
		return rank(a) - rank(b)
	})
	if len(modules) > harmonyMaxModules {
		modules = modules[:harmonyMaxModules]
	}

	fallbackVersion := info.VersionName
	info.VersionName = ""
	opener := newNestedOpener(r, size)
	defer opener.close()
	found := map[string]struct{}{}
	parsed := false
	for _, f := range modules {
		inner, _, _, err := opener.open(f)
		if err != nil {
			info.warn(fmt.Sprintf("模块 %s 无法解析：%v", path.Base(f.Name), err))
			continue
		}
		if !parsed {
			parsed = true
			inspectHAP(inner, info)
		}
		for _, abi := range collectAbis(inner, "libs/") {
			found[abi] = struct{}{}
		}
	}
	info.NativeAbis = sortAbis(found)
	info.Abi = abiForAndroid(info.NativeAbis)

	app := pack.Summary.App
	info.PackageName = firstNonEmpty(app.BundleName, info.PackageName)
	info.VersionName = firstNonEmpty(app.Version.Name, info.VersionName, fallbackVersion)
	if app.Version.Code > 0 {
		info.VersionCode = int64(app.Version.Code)
	}
	if info.MinSdk == 0 {
		for _, m := range pack.Summary.Modules {
			if n := int(m.APIVersion.Compatible); n > 0 {
				info.MinSdk = n
				info.MinOSLabel = fmt.Sprintf("HarmonyOS API %d", n)
				break
			}
		}
	}
	if info.TargetSdk == 0 {
		for _, m := range pack.Summary.Modules {
			info.TargetSdk = max(info.TargetSdk, int(m.APIVersion.Target))
		}
	}
	info.warn("app 包用于上架应用市场，设备无法直接安装")
}

// ── uni-app wgt ──────────────────────────

func inspectWGT(zr *zip.Reader, info *Info) {
	info.Abi = "universal"
	data, _ := readZip(zr, "manifest.json", 8<<20)
	var doc struct {
		ID          string   `json:"id"`
		AppID       string   `json:"appid"`
		Name        string   `json:"name"`
		VersionName string   `json:"versionName"`
		VersionCode looseInt `json:"versionCode"`
		Version     struct {
			Name string   `json:"name"`
			Code looseInt `json:"code"`
		} `json:"version"`
	}
	if data == nil || !decodeJSON(data, &doc) {
		info.warn("没有找到可解析的 manifest.json")
		return
	}
	info.PackageName = firstNonEmpty(doc.ID, doc.AppID)
	info.AppName = doc.Name
	info.VersionName = firstNonEmpty(doc.Version.Name, doc.VersionName, info.VersionName)
	info.VersionCode = int64(doc.Version.Code)
	if info.VersionCode == 0 {
		info.VersionCode = int64(doc.VersionCode)
	}
}
