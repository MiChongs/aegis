package pkginspect

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"maps"
	"math/rand"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/klauspost/compress/zstd"
	"google.golang.org/protobuf/encoding/protowire"
	"howett.net/plist"
)

// 样本全部由代码拼出最小结构，与控制台 scripts/package-inspector.test.mjs 用同一组取值。

func expect(t *testing.T, label string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s = %v，应为 %v", label, got, want)
	}
}

func expectWarning(t *testing.T, info *Info, part string) {
	t.Helper()
	if !slices.ContainsFunc(info.Warnings, func(w string) bool { return strings.Contains(w, part) }) {
		t.Errorf("提醒里应有「%s」：%v", part, info.Warnings)
	}
}

// storedZip 条目不压缩的 ZIP：内层安装包走随机读取这条路。
func storedZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fw, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(files[name])
	}
	_ = w.Close()
	return out.Bytes()
}

// ── AAB ──

func pbBytes(field protowire.Number, body []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(nil, field, protowire.BytesType), body)
}

func pbStringAttr(name, value string) []byte {
	return pbBytes(4, append(pbBytes(2, []byte(name)), pbBytes(3, []byte(value))...))
}

// pbIntAttr 值只在 compiled_item 里：Item{prim=7} → Primitive{int_decimal=6}
func pbIntAttr(name string, value uint64) []byte {
	prim := protowire.AppendVarint(protowire.AppendTag(nil, 6, protowire.VarintType), value)
	return pbBytes(4, append(pbBytes(2, []byte(name)), pbBytes(6, pbBytes(7, prim))...))
}

func pbNode(name string, parts ...[]byte) []byte {
	return pbBytes(1, append(pbBytes(3, []byte(name)), bytes.Join(parts, nil)...))
}

func aabManifest() []byte {
	return pbNode("manifest",
		pbStringAttr("package", "com.example.aab"), pbIntAttr("versionCode", 1040299), pbStringAttr("versionName", "1.4.2"),
		pbBytes(5, pbNode("uses-sdk", pbIntAttr("minSdkVersion", 24), pbStringAttr("targetSdkVersion", "35"))),
		pbBytes(5, pbNode("uses-permission", pbStringAttr("name", "android.permission.INTERNET"))),
		pbBytes(5, pbNode("application", pbStringAttr("label", "@string/app_name"))),
	)
}

func aabSample(t *testing.T) []byte {
	return zipOf(t, map[string][]byte{
		"BundleConfig.pb":                     {},
		"base/manifest/AndroidManifest.xml":   aabManifest(),
		"base/lib/arm64-v8a/libdemo.so":       []byte("x"),
		"base/lib/armeabi-v7a/libdemo.so":     []byte("x"),
		"base/assets/lib/ignored/libother.so": []byte("x"),
	})
}

func TestInspectAAB(t *testing.T) {
	info := inspectBytes(t, aabSample(t), "demo.aab")
	expect(t, "kind", info.Kind, KindAAB)
	expect(t, "包名", info.PackageName, "com.example.aab")
	expect(t, "版本", fmt.Sprint(info.VersionName, "/", info.VersionCode), "1.4.2/1040299")
	expect(t, "SDK", fmt.Sprint(info.MinSdk, "/", info.TargetSdk), "24/35")
	expect(t, "系统", info.MinOSLabel, "Android 7.0（API 24）")
	expect(t, "架构", info.NativeAbis, []string{"arm64-v8a", "armeabi-v7a"})
	expect(t, "权限", info.Permissions, []string{"android.permission.INTERNET"})
	expect(t, "应用名（资源引用）", info.AppName, "")
}

func TestAABManifestDepthLimit(t *testing.T) {
	node := pbNode("x")
	for range 5000 {
		node = pbNode("x", pbBytes(5, node))
	}
	info := inspectBytes(t, zipOf(t, map[string][]byte{"base/manifest/AndroidManifest.xml": node}), "deep.aab")
	expectWarning(t, info, "没有找到可解析的清单")
}

// ── APKS / XAPK / APKM ──

func TestInspectAPKBundles(t *testing.T) {
	apk, err := os.ReadFile(demoAPK)
	if err != nil {
		t.Fatal(err)
	}
	split := storedZip(t, map[string][]byte{"lib/x86_64/libdemo.so": []byte("x")})
	check := func(label string, info *Info) {
		t.Helper()
		expect(t, label+" kind", info.Kind+"/"+info.Platform, "apks/android")
		expect(t, label+" 版本", fmt.Sprint(info.PackageName, " ", info.VersionName, " ", info.VersionCode), "com.example.inspect 1.4.2 42")
		expect(t, label+" 架构", fmt.Sprint(info.NativeAbis, info.Abi), "[arm64-v8a x86_64]universal")
		if info.Signer == nil || info.Signer.SHA256 != demoCertSHA256 {
			t.Errorf("%s 没有读到主包签名：%+v", label, info.Signer)
		}
		expectWarning(t, info, "分包安装包不能直接安装")
	}
	check("apks", inspectBytes(t, storedZip(t, map[string][]byte{
		"splits/base-master.apk": apk, "splits/base-x86_64.apk": split, "splits/base-xxhdpi.apk": split, "toc.pb": {},
	}), "demo.apks"))
	// 压缩存放的主包要先解压
	check("xapk", inspectBytes(t, zipOf(t, map[string][]byte{
		"com.example.inspect.apk": apk, "config.x86_64.apk": split,
		"manifest.json": []byte(`{"package_name":"com.example.inspect","split_apks":[{"file":"com.example.inspect.apk","id":"base"},{"file":"config.x86_64.apk","id":"config.x86_64"}]}`),
	}), "demo.xapk"))
	check("apkm", inspectBytes(t, storedZip(t, map[string][]byte{
		"base.apk": apk, "split_config.x86_64.apk": split, "info.json": []byte(`{"pname":"com.example.inspect"}`),
	}), "demo.apkm"))

	// 主包坏了：用清单补上
	broken := inspectBytes(t, storedZip(t, map[string][]byte{
		"base.apk": []byte("broken"), "split_config.arm64_v8a.apk": split,
		"manifest.json": []byte(`{"package_name":"com.example.x","name":"Demo","version_code":"77","version_name":"7.7.0","min_sdk_version":"24"}`),
	}), "demo.xapk")
	expect(t, "清单补缺", fmt.Sprint(broken.PackageName, broken.AppName, broken.VersionName, broken.VersionCode, broken.MinSdk, broken.Abi), fmt.Sprint("com.example.x", "Demo", "7.7.0", int64(77), 24, "arm64-v8a"))
	expectWarning(t, broken, "无法解析")
}

// ── HarmonyOS .app / wgt ──

func TestInspectHarmonyApp(t *testing.T) {
	hap := func(name, abi string) []byte {
		return zipOf(t, map[string][]byte{
			"module.json":              []byte(`{"app":{"bundleName":"com.example.hap","versionName":"2.0.1","versionCode":2000100,"minAPIVersion":12,"targetAPIVersion":14,"label":"` + name + `"}}`),
			"libs/" + abi + "/libx.so": []byte("x"),
		})
	}
	data := zipOf(t, map[string][]byte{
		"pack.info":         []byte(`{"summary":{"app":{"bundleName":"com.example.hap","version":{"code":2000100,"name":"2.0.1"}},"modules":[{"apiVersion":{"compatible":12,"target":14}}]},"packages":[{"name":"feature-default","moduleType":"feature"},{"name":"entry-default","moduleType":"entry"}]}`),
		"entry-default.hap": hap("入口", "arm64-v8a"), "feature-default.hap": hap("功能", "x86_64"),
	})
	info := inspectBytes(t, data, "demo.app")
	expect(t, "kind", info.Kind+"/"+info.Platform, "hap/harmony")
	expect(t, "版本", fmt.Sprint(info.PackageName, " ", info.VersionName, " ", info.VersionCode), "com.example.hap 2.0.1 2000100")
	expect(t, "应用名", info.AppName, "入口")
	expect(t, "API", fmt.Sprint(info.MinSdk, "/", info.TargetSdk, " ", info.MinOSLabel), "12/14 HarmonyOS API 12")
	expect(t, "架构", fmt.Sprint(info.NativeAbis, info.Abi), "[arm64-v8a x86_64]universal")
}

func TestInspectWGT(t *testing.T) {
	info := inspectBytes(t, zipOf(t, map[string][]byte{
		"manifest.json": []byte(`{"id":"__UNI__ABCDEF","name":"Demo","version":{"name":"1.2.3","code":"123"}}`),
	}), "demo.wgt")
	expect(t, "wgt", fmt.Sprint(info.Kind, " ", info.Platform, " ", info.PackageName, " ", info.AppName, " ", info.VersionName, " ", info.VersionCode), "wgt all __UNI__ABCDEF Demo 1.2.3 123")
	plain := inspectBytes(t, zipOf(t, map[string][]byte{"index.html": []byte("x")}), "site-3.2.1.zip")
	expect(t, "普通 zip", plain.Kind+"/"+plain.Platform+"/"+plain.VersionName, "unknown/all/3.2.1")
	archive := inspectBytes(t, []byte("\x1f\x8b"), "site-3.2.1.tar.gz")
	expect(t, "tar.gz", archive.Kind+"/"+archive.Platform+"/"+archive.VersionName, "unknown/all/3.2.1")
}

// ── 苹果平台 ──

func pngChunk(kind string, body []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	out = append(append(out, kind...), body...)
	return append(out, 0, 0, 0, 0) // 解析时不核对 CRC
}

// cgbiPNG 2×2、BGRA 预乘、裸 deflate，第二行用 Up 过滤：红、半透明绿 / 蓝、全透明。
func cgbiPNG() []byte {
	first := []byte{0, 0, 255, 255, 0, 64, 0, 128}
	second := []byte{255, 0, 0, 255, 0, 0, 0, 0}
	raw := append([]byte{0}, first...)
	raw = append(raw, 2)
	for i := range second {
		raw = append(raw, second[i]-first[i])
	}
	var packed bytes.Buffer
	w, _ := flate.NewWriter(&packed, 9)
	_, _ = w.Write(raw)
	_ = w.Close()
	out := append([]byte{}, pngSignature...)
	out = append(out, pngChunk("CgBI", []byte{0x50, 0, 0x20, 2})...)
	out = append(out, pngChunk("IHDR", []byte{0, 0, 0, 2, 0, 0, 0, 2, 8, 6, 0, 0, 0})...)
	out = append(out, pngChunk("IDAT", packed.Bytes())...)
	return append(out, pngChunk("IEND", nil)...)
}

func plistBytes(t *testing.T, doc map[string]any, format int) []byte {
	t.Helper()
	data, err := plist.Marshal(doc, format)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestIPAIcon(t *testing.T) {
	doc := plistBytes(t, map[string]any{"CFBundleIdentifier": "com.example.ios", "CFBundleShortVersionString": "3.1.0", "CFBundleVersion": "310"}, plist.BinaryFormat)
	info := inspectBytes(t, zipOf(t, map[string][]byte{"Payload/Demo.app/Info.plist": doc, "Payload/Demo.app/AppIcon60x60@2x.png": cgbiPNG()}), "demo.ipa")
	expect(t, "构建号", info.BuildNumber, "310")
	encoded, ok := strings.CutPrefix(info.IconDataURL, "data:image/png;base64,")
	if !ok {
		t.Fatalf("图标 = %.40q", info.IconDataURL)
	}
	data, _ := base64.StdEncoding.DecodeString(encoded)
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		x, y int
		want color.NRGBA
	}{{0, 0, color.NRGBA{255, 0, 0, 255}}, {1, 0, color.NRGBA{0, 128, 0, 128}}, {0, 1, color.NRGBA{0, 0, 255, 255}}, {1, 1, color.NRGBA{}}} {
		expect(t, fmt.Sprintf("像素 %d,%d", c.x, c.y), color.NRGBAModel.Convert(img.At(c.x, c.y)), c.want)
	}
	bad := inspectBytes(t, zipOf(t, map[string][]byte{"Payload/Demo.app/Info.plist": doc, "Payload/Demo.app/AppIcon60x60@2x.png": cgbiPNG()[:60]}), "demo.ipa")
	if bad.IconDataURL != "" || len(bad.Warnings) != 0 {
		t.Errorf("坏图标应静默跳过：%q %v", bad.IconDataURL, bad.Warnings)
	}
}

func fatMachO() []byte {
	out := binary.BigEndian.AppendUint32(nil, 0xcafebabe)
	out = binary.BigEndian.AppendUint32(out, 2)
	for _, cpu := range []uint32{0x01000007, 0x0100000c} {
		out = binary.BigEndian.AppendUint32(out, cpu)
		out = append(out, make([]byte, 16)...)
	}
	return out
}

func macAppSample(t *testing.T) []byte {
	icon := append(append([]byte{}, pngSignature...), "icon"...)
	icns := append([]byte("icns"), binary.BigEndian.AppendUint32(nil, uint32(16+len(icon)))...)
	icns = append(append(icns, "ic08"...), binary.BigEndian.AppendUint32(nil, uint32(8+len(icon)))...)
	return zipOf(t, map[string][]byte{
		"Demo.app/Contents/Info.plist": plistBytes(t, map[string]any{
			"CFBundleIdentifier": "com.example.mac", "CFBundleName": "Demo & Co", "CFBundleShortVersionString": "1.4.2", "CFBundleVersion": "42",
			"LSMinimumSystemVersion": "11.0", "CFBundleExecutable": "Demo", "CFBundleIconFile": "AppIcon",
		}, plist.XMLFormat),
		"Demo.app/Contents/MacOS/Demo":                                fatMachO(),
		"Demo.app/Contents/Resources/AppIcon.icns":                    append(icns, icon...),
		"Demo.app/Contents/Frameworks/Helper.app/Contents/Info.plist": []byte("not a plist"),
		"__MACOSX/Demo.app/Contents/Info.plist":                       []byte("x"),
	})
}

func TestInspectMacApp(t *testing.T) {
	info := inspectBytes(t, macAppSample(t), "Demo-mac.zip")
	expect(t, "kind", info.Kind+"/"+info.Platform, "desktop/macos")
	expect(t, "版本", fmt.Sprint(info.PackageName, " ", info.AppName, " ", info.VersionName, " ", info.VersionCode, " ", info.BuildNumber), "com.example.mac Demo & Co 1.4.2 42 42")
	expect(t, "系统", info.MinOSLabel, "macOS 11.0")
	expect(t, "架构", fmt.Sprint(info.NativeAbis, info.Abi), "[x64 arm64]universal")
	expect(t, "图标", strings.HasPrefix(info.IconDataURL, "data:image/png;base64,"), true)
	expect(t, "提醒", len(info.Warnings), 0)
	expect(t, "单架构", machOArchs([]byte{0xcf, 0xfa, 0xed, 0xfe, 0x0c, 0, 0, 1}), "[arm64]")
}

func zlibBytes(data string) []byte {
	var out bytes.Buffer
	w := zlib.NewWriter(&out)
	_, _ = w.Write([]byte(data))
	_ = w.Close()
	return out.Bytes()
}

// xarOf 各文件依次放进堆区；路径里带「/」的放进目录节点。
func xarOf(files [][2]string) []byte {
	var heap []byte
	toc := `<?xml version="1.0" encoding="UTF-8"?><xar><toc>`
	for i, f := range files {
		body := zlibBytes(f[1])
		dir, name, nested := strings.Cut(f[0], "/")
		if !nested {
			dir, name = "", f[0]
		} else {
			toc += fmt.Sprintf(`<file id="d%d"><name>%s</name><type>directory</type>`, i, dir)
		}
		toc += fmt.Sprintf(`<file id="%d"><data><offset>%d</offset><size>%d</size><length>%d</length><encoding style="application/x-gzip"/></data><name>%s</name><type>file</type></file>`, i, len(heap), len(f[1]), len(body), name)
		if nested {
			toc += `</file>`
		}
		heap = append(heap, body...)
	}
	toc += `</toc></xar>`
	packed := zlibBytes(toc)
	out := append([]byte("xar!"), 0, 28, 0, 1)
	out = binary.BigEndian.AppendUint64(out, uint64(len(packed)))
	out = binary.BigEndian.AppendUint64(out, uint64(len(toc)))
	out = binary.BigEndian.AppendUint32(out, 1)
	return append(append(out, packed...), heap...)
}

const samplePackageInfo = `<pkg-info identifier="com.example.mac.pkg" version="1.4.2" install-location="/Applications"><payload installKBytes="2048" numberOfFiles="3"/><bundle path="./Demo.app" id="com.example.mac" CFBundleShortVersionString="1.4.2" CFBundleVersion="42"/></pkg-info>`

func productPkgSample() []byte {
	return xarOf([][2]string{
		{"Distribution", `<?xml version="1.0"?><installer-gui-script minSpecVersion="2"><title>Demo</title><product id="com.example.mac" version="1.5.0"/><options hostArchitectures="arm64"/><volume-check><allowed-os-versions><os-version min="12.0"/></allowed-os-versions></volume-check><pkg-ref id="com.example.mac.pkg" version="1.4.2">#demo.pkg</pkg-ref></installer-gui-script>`},
		{"helper.pkg/PackageInfo", `<pkg-info identifier="com.example.helper" version="9"><payload installKBytes="1"/></pkg-info>`},
		{"demo.pkg/PackageInfo", samplePackageInfo},
	})
}

func TestInspectPkg(t *testing.T) {
	component := inspectBytes(t, xarOf([][2]string{{"PackageInfo", samplePackageInfo}}), "demo.pkg")
	expect(t, "组件包", fmt.Sprint(component.Platform, " ", component.PackageName, " ", component.VersionName, " ", component.VersionCode, " ", component.InstalledSize), "macos com.example.mac.pkg 1.4.2 42 2097152")
	product := inspectBytes(t, productPkgSample(), "demo.pkg")
	expect(t, "产品包", fmt.Sprint(product.PackageName, " ", product.AppName, " ", product.VersionName, " ", product.VersionCode, " ", product.Abi, " ", product.MinOSLabel), "com.example.mac Demo 1.5.0 42 arm64 macOS 12.0")
}

func TestInspectDMG(t *testing.T) {
	data := make([]byte, 1024)
	copy(data[512:], "koly")
	info := inspectBytes(t, data, "Demo-2.0.0-arm64.dmg")
	expect(t, "dmg", info.Platform+" "+info.VersionName+" "+info.Abi, "macos 2.0.0 arm64")
	expectWarning(t, info, "取自文件名")
	expectWarning(t, inspectBytes(t, []byte("x"), "Demo-2.0.0.dmg"), "koly")
}

// ── MSI ──

func msiEncodeName(name string) []uint16 {
	if strings.HasPrefix(name, "\x05") {
		return utf16.Encode([]rune(name))
	}
	index := func(c byte) uint16 { return uint16(strings.IndexByte(msiNameAlphabet, c)) }
	out := []uint16{0x4840}
	for i := 0; i < len(name); i += 2 {
		if i+1 < len(name) {
			out = append(out, 0x3800+index(name[i])+index(name[i+1])<<6)
		} else {
			out = append(out, 0x4800+index(name[i]))
		}
	}
	return out
}

// cfbOf 512 字节扇区的复合文档；不足 4096 字节的流进迷你流，其余直接占扇区。
func cfbOf(names []string, streams map[string][]byte) []byte {
	le := binary.LittleEndian
	pad := func(b []byte, n int) []byte { return append(b, make([]byte, (n-len(b)%n)%n)...) }
	var sectors []byte
	var fat, miniFat []uint32
	var mini []byte
	add := func(body []byte) uint32 { // 写一条连续的扇区链
		start := uint32(len(fat))
		body = pad(body, 512)
		sectors = append(sectors, body...)
		for i := range len(body) / 512 {
			fat = append(fat, start+uint32(i)+1)
		}
		fat[len(fat)-1] = cfbEndOfChain
		return start
	}
	entry := func(units []uint16, kind byte, start uint32, size int) []byte {
		e := make([]byte, 128)
		for i, u := range units {
			le.PutUint16(e[i*2:], u)
		}
		le.PutUint16(e[64:], uint16(len(units)*2+2))
		e[66] = kind
		for _, p := range []int{68, 72, 76} { // 左、右兄弟与子节点，默认没有
			le.PutUint32(e[p:], 0xffffffff)
		}
		le.PutUint32(e[116:], start)
		le.PutUint32(e[120:], uint32(size))
		return e
	}
	var entries []byte
	for _, name := range names {
		body := streams[name]
		var start uint32
		if len(body) >= 4096 {
			start = add(body)
		} else {
			start = uint32(len(miniFat))
			mini = pad(append(mini, body...), 64)
			for uint32(len(miniFat)) < uint32(len(mini)/64) {
				miniFat = append(miniFat, uint32(len(miniFat))+1)
			}
			miniFat[len(miniFat)-1] = cfbEndOfChain
		}
		entries = append(entries, entry(msiEncodeName(name), 2, start, len(body))...)
	}
	// 末尾是一个子存储（多语言安装包内嵌的语言转换），里面的同名流不该被读到
	sub := entry(utf16.Encode([]rune("1028")), 1, 0, 0)
	le.PutUint32(sub[76:], uint32(len(names)+2))
	entries = append(append(entries, sub...), entry(msiEncodeName("Property"), 2, 0, 6)...)
	for i := range names {
		le.PutUint32(entries[i*128+72:], uint32(i+2))
	}
	root := entry(utf16.Encode([]rune("Root Entry")), 5, add(mini), len(mini))
	le.PutUint32(root[76:], 1)
	dirStart := add(append(root, entries...))
	var miniFatBytes []byte
	for _, n := range miniFat {
		miniFatBytes = le.AppendUint32(miniFatBytes, n)
	}
	for len(miniFatBytes)%512 != 0 {
		miniFatBytes = le.AppendUint32(miniFatBytes, 0xffffffff)
	}
	miniFatStart := add(miniFatBytes)
	fatSector := uint32(len(fat))
	fatSectors := 1
	for (len(fat)+fatSectors)*4 > fatSectors*512 {
		fatSectors++
	}
	for range fatSectors {
		fat = append(fat, 0xfffffffd)
	}
	var fatBytes []byte
	for _, n := range fat {
		fatBytes = le.AppendUint32(fatBytes, n)
	}
	for len(fatBytes)%512 != 0 {
		fatBytes = le.AppendUint32(fatBytes, 0xffffffff)
	}

	h := make([]byte, 512)
	copy(h, []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1})
	le.PutUint16(h[24:], 0x3e)
	le.PutUint16(h[26:], 3)
	le.PutUint16(h[28:], 0xfffe)
	le.PutUint16(h[30:], 9)
	le.PutUint16(h[32:], 6)
	le.PutUint32(h[44:], uint32(fatSectors))
	le.PutUint32(h[48:], dirStart)
	le.PutUint32(h[56:], 4096)
	le.PutUint32(h[60:], miniFatStart)
	le.PutUint32(h[64:], 1)
	le.PutUint32(h[68:], cfbEndOfChain)
	for i := 76; i < 512; i += 4 {
		le.PutUint32(h[i:], 0xffffffff)
	}
	for i := range fatSectors {
		le.PutUint32(h[76+i*4:], fatSector+uint32(i))
	}
	return append(append(h, sectors...), fatBytes...)
}

func msiSample(refSize, codepage int, props [][2][]byte) []byte {
	le := binary.LittleEndian
	flags := uint16(0)
	if refSize == 3 {
		flags = 0x8000
	}
	pool := le.AppendUint16(le.AppendUint16(nil, uint16(codepage)), flags)
	var data, keys, values []byte
	id := 0
	intern := func(s []byte) []byte {
		id++
		if len(s) > 0xffff {
			pool = le.AppendUint16(le.AppendUint16(pool, 0), 1)
			pool = le.AppendUint16(le.AppendUint16(pool, uint16(len(s))), uint16(len(s)>>16))
		} else {
			pool = le.AppendUint16(le.AppendUint16(pool, uint16(len(s))), 1)
		}
		data = append(data, s...)
		return le.AppendUint32(nil, uint32(id))[:refSize]
	}
	for _, p := range props {
		keys = append(keys, intern(p[0])...)
		values = append(values, intern(p[1])...)
	}
	// 摘要信息：头部 28 字节 + 属性集标识 16 字节 + 偏移 4 字节，Template 是第 7 项
	template := "x64;1033\x00\x00\x00\x00"
	summary := make([]byte, 48)
	le.PutUint32(summary[44:], 48)
	for _, n := range []uint32{uint32(24 + len(template)), 1, 7, 16, 0x1e, 9} {
		summary = le.AppendUint32(summary, n)
	}
	return cfbOf([]string{"\x05SummaryInformation", "Property", "_StringPool", "_StringData"}, map[string][]byte{
		"\x05SummaryInformation": append(summary, template...),
		"Property":               append(keys, values...), "_StringPool": pool, "_StringData": data,
	})
}

func msiProps(name []byte) [][2][]byte {
	return [][2][]byte{
		{[]byte("Comments"), bytes.Repeat([]byte("a"), 70000)}, // 超过 64 KB 的字符串在池里占两项
		{[]byte("ProductName"), name},
		{[]byte("ProductVersion"), []byte("1.4.2")},
		{[]byte("Manufacturer"), []byte("Aegis")},
		{[]byte("ProductCode"), []byte("{11111111-2222-3333-4444-555555555555}")},
		{[]byte("VersionCode"), []byte("1040299")},
	}
}

func TestInspectMSI(t *testing.T) {
	for _, refSize := range []int{2, 3} {
		info := inspectBytes(t, msiSample(refSize, 936, msiProps([]byte{0xd1, 0xdd, 0xca, 0xbe})), "setup.msi")
		expect(t, "msi", fmt.Sprint(info.Kind, " ", info.Platform, " ", info.AppName, " ", info.VersionName, " ", info.VersionCode, " ", info.Publisher, " ", info.Abi),
			"desktop windows 演示 1.4.2 1040299 Aegis x64")
		expect(t, "ProductCode", info.ProductCode, "{11111111-2222-3333-4444-555555555555}")
		expect(t, "提醒", info.Warnings, []string{})
	}
	expectWarning(t, inspectBytes(t, []byte("x"), "setup-1.0.0.msi"), "不是有效的 MSI")
}

// ── MSIX ──

const sampleAppxManifest = `<?xml version="1.0" encoding="utf-8"?><Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10" xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10"><Identity Name="Aegis.Demo" Publisher="CN=Aegis" Version="1.4.2.0" ProcessorArchitecture="x64"/><Properties><DisplayName>Demo</DisplayName><PublisherDisplayName>Aegis &amp; Co</PublisherDisplayName><Logo>Assets\StoreLogo.png</Logo></Properties><Dependencies><TargetDeviceFamily Name="Windows.Desktop" MinVersion="10.0.17763.0" MaxVersionTested="10.0.22621.0"/></Dependencies><Applications><Application Id="App"><uap:VisualElements DisplayName="Demo" Square150x150Logo="Assets\Square150x150Logo.png"/></Application></Applications></Package>`

func msixSample(t *testing.T) []byte {
	return storedZip(t, map[string][]byte{
		"AppxManifest.xml":                                      []byte(sampleAppxManifest),
		"Assets/Square150x150Logo.scale-200.png":                []byte("normal"),
		"Assets/Square150x150Logo.scale-200_contrast-black.png": []byte("high contrast"),
	})
}

func TestInspectMSIX(t *testing.T) {
	info := inspectBytes(t, msixSample(t), "demo.msix")
	expect(t, "msix", fmt.Sprint(info.Platform, " ", info.PackageName, " ", info.AppName, " ", info.VersionName, " ", info.Abi, " ", info.Publisher, " ", info.MinOSLabel),
		"windows Aegis.Demo Demo 1.4.2 x64 Aegis & Co Windows 10（10.0.17763）")
	expect(t, "图标", info.IconDataURL, "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("normal")))

	bundle := inspectBytes(t, storedZip(t, map[string][]byte{
		"AppxMetadata/AppxBundleManifest.xml": []byte(`<Bundle><Identity Name="Aegis.Demo" Publisher="CN=Aegis" Version="1.5.0.0"/><Packages><Package Type="resource" Version="1.4.2.0" FileName="lang.msix"/><Package Type="application" Version="1.4.2.0" Architecture="x64" FileName="demo_x64.msix"/><Package Type="application" Version="1.4.2.0" Architecture="arm64" FileName="demo_arm64.msix"/></Packages></Bundle>`),
		"demo_x64.msix":                       msixSample(t),
	}), "demo.msixbundle")
	expect(t, "msixbundle", fmt.Sprint(bundle.PackageName, " ", bundle.AppName, " ", bundle.VersionName, " ", bundle.NativeAbis, " ", bundle.Abi, " ", bundle.Publisher),
		"Aegis.Demo Demo 1.5.0 [x64 arm64] universal Aegis & Co")
	expect(t, "合包图标", bundle.IconDataURL != "", true)
	expect(t, "提醒不重复", len(bundle.Warnings), 1)
}

// ── Linux ──

const debControl = "Package: voyage\nVersion: 1:1.4.2+42\nArchitecture: amd64\nMaintainer: Aegis Team <dev@example.com>\nInstalled-Size: 2048\nDescription: demo\n Package: not-a-field\n"

// debControlXZ 是 python lzma.compress(control.tar, preset=9) 的输出，内容即 debControl：标准库写不出 xz。
const debControlXZ = "/Td6WFoAAATm1rRGAgAhARwAAAAQz1jM4Cf/AONdABcLyOfZ5dHD1ZV9QtvcDlxs1FkS8hVsSdcwjmE+JgaKnUj6ffpwB+FcNS4Kmd+QfzsEJmOtihPWLQIw0XDlyHub/PpY82JpIdrakzKvHLnKf0qgkTzAqt8tZTF0gipFV6NMOc7aPimjkcuKRABDF6aeM7JEmx3uCp4sRTXghnmS2MSWBMMUF2XhaMRtLFqgGFyO3jyJCncp86TCgNnHRkuWiQ/kMS2xU0yf1sH4YaAaj2fTIYneOqrt3L/qFZkumR8blXj6sDF3IfBx8gUtZX9BZWAtLJiurCt4Nh+05Q6/lUAAAACPKWsinU1HNgAB/wGAUAAAKs4Um7HEZ/sCAAAAAARZWg=="

func debOf(suffix string, control []byte) []byte {
	out := []byte("!<arch>\n")
	for _, m := range []struct {
		name string
		body []byte
	}{{"debian-binary", []byte("2.0\n")}, {"_odd", []byte("abc")}, {"control.tar" + suffix, control}, {"data.tar", nil}} {
		out = fmt.Appendf(out, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.name, 0, 0, 0, "100644", len(m.body))
		out = append(out, m.body...)
		if len(m.body)%2 == 1 {
			out = append(out, '\n')
		}
	}
	return out
}

func debControlTar(t *testing.T) []byte {
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	if err := w.WriteHeader(&tar.Header{Name: "./control", Mode: 0o644, Size: int64(len(debControl))}); err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(debControl))
	_ = w.Close()
	return out.Bytes()
}

func debSamples(t *testing.T) map[string][]byte {
	plain := debControlTar(t)
	var gz bytes.Buffer
	gw := gzip.NewWriter(&gz)
	_, _ = gw.Write(plain)
	_ = gw.Close()
	zw, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	xz, err := base64.StdEncoding.DecodeString(debControlXZ)
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{"": plain, ".gz": gz.Bytes(), ".xz": xz, ".zst": zw.EncodeAll(plain, nil)}
}

func TestInspectDeb(t *testing.T) {
	for suffix, control := range debSamples(t) {
		info := inspectBytes(t, debOf(suffix, control), "voyage.deb")
		expect(t, "deb"+suffix, fmt.Sprint(info.Platform, " ", info.PackageName, " ", info.VersionName, " ", info.VersionCode, " ", info.Abi, " ", info.Publisher, " ", info.InstalledSize),
			"linux voyage 1.4.2 42 x64 Aegis Team 2097152")
	}
	bad := inspectBytes(t, debOf(".lzma", []byte("x")), "voyage-1.0.0.deb")
	expect(t, "回退文件名", bad.VersionName, "1.0.0")
	expectWarning(t, bad, "不支持的压缩格式")
}

func TestDecodeXZLimits(t *testing.T) {
	data, _ := base64.StdEncoding.DecodeString(debControlXZ)
	if _, err := decodeXZ(data, 1000); err == nil {
		t.Error("超过上限应报错")
	}
	for n := range data[:len(data)-40] {
		if _, err := decodeXZ(data[:n], 1<<20); err == nil {
			t.Fatalf("截断到 %d 字节应报错", n)
		}
	}
}

func rpmHeaderOf(tags []uint32, values map[uint32]any) []byte {
	be := binary.BigEndian
	var index, store []byte
	for _, tag := range tags {
		index = be.AppendUint32(index, tag)
		switch v := values[tag].(type) {
		case string:
			index = be.AppendUint32(be.AppendUint32(index, 6), uint32(len(store)))
			store = append(append(store, v...), 0)
		case uint32:
			store = append(store, make([]byte, (4-len(store)%4)%4)...)
			index = be.AppendUint32(be.AppendUint32(index, 4), uint32(len(store)))
			store = be.AppendUint32(store, v)
		}
		index = be.AppendUint32(index, 1)
	}
	out := append(slices.Clone(rpmHeaderMagic), 0, 0, 0, 0)
	out = be.AppendUint32(be.AppendUint32(out, uint32(len(tags))), uint32(len(store)))
	return append(append(out, index...), store...)
}

func rpmSample() []byte {
	out := append([]byte{0xed, 0xab, 0xee, 0xdb}, make([]byte, 92)...)
	out = append(out, rpmHeaderOf([]uint32{1000}, map[uint32]any{1000: "sig"})...)
	out = append(out, make([]byte, (8-len(out)%8)%8)...)
	return append(out, rpmHeaderOf([]uint32{1000, 1001, 1002, 1009, 1011, 1022}, map[uint32]any{
		1000: "voyage", 1001: "1.4.2", 1002: "42.fc40", 1009: uint32(4096), 1011: "Aegis", 1022: "aarch64",
	})...)
}

func TestInspectRPM(t *testing.T) {
	info := inspectBytes(t, rpmSample(), "voyage.rpm")
	expect(t, "rpm", fmt.Sprint(info.Platform, " ", info.PackageName, " ", info.VersionName, " ", info.BuildNumber, " ", info.Abi, " ", info.Publisher, " ", info.InstalledSize),
		"linux voyage 1.4.2 42.fc40 arm64 Aegis 4096")
	expectWarning(t, info, "没有写入版本码")
}

func appImageSample() []byte {
	head := make([]byte, 64)
	copy(head, "\x7fELF\x02\x01\x01\x00AI\x02")
	head[18] = 0xb7 // EM_AARCH64
	return head
}

func TestInspectAppImage(t *testing.T) {
	info := inspectBytes(t, appImageSample(), "Demo-1.4.2.AppImage")
	expect(t, "AppImage", info.Platform+" "+info.VersionName+" "+info.Abi, "linux 1.4.2 arm64")
	expectWarning(t, inspectBytes(t, []byte("x"), "Demo-1.4.2.AppImage"), "不是有效的 AppImage")
}

// TestInspectHostileInput 截断与随机改写：不 panic、不挂死，切片字段始终非空。
func TestInspectHostileInput(t *testing.T) {
	samples := map[string][]byte{
		"a.aab": aabSample(t), "a.zip": macAppSample(t), "a.pkg": productPkgSample(), "a.msix": msixSample(t),
		"a.msi": msiSample(2, 0, msiProps([]byte("Demo"))[1:]), "a.rpm": rpmSample(), "a.appimage": appImageSample(),
	}
	for suffix, control := range debSamples(t) {
		samples["a"+suffix+".deb"] = debOf(suffix, control)
	}
	rng := rand.New(rand.NewSource(1))
	for name, data := range samples {
		for i := range 300 {
			mutated := slices.Clone(data)
			if i%3 == 0 {
				mutated = mutated[:rng.Intn(len(mutated))]
			} else {
				for range 1 + rng.Intn(6) {
					mutated[rng.Intn(len(mutated))] = byte(rng.Intn(256))
				}
			}
			info, err := Inspect(bytes.NewReader(mutated), int64(len(mutated)), name)
			if err == nil {
				if slices.Contains(info.Warnings, "安装包结构异常，信息可能不完整") {
					t.Errorf("%s 第 %d 次改写触发了 panic", name, i)
				}
				if raw, err := json.Marshal(info); err != nil || bytes.Contains(raw, []byte(`"nativeAbis":null`)) {
					t.Errorf("%s 输出异常：%s %v", name, raw, err)
				}
			}
		}
	}
}
