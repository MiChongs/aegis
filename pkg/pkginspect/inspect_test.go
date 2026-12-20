package pkginspect

import (
	"archive/zip"
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"howett.net/plist"
)

// testdata/inspect-demo-1.4.2-arm64-v8a.apk 由 aapt2 链接、apksigner 以 v2 + v3 签名生成（无 v1）：
// 包名 com.example.inspect，1.4.2（42），minSdk 24，targetSdk 35，应用名 Inspect Demo，
// 位图图标、INTERNET 与 CAMERA（sdk-23）权限、非必需的 leanback 特性、lib/arm64-v8a 下一个原生库。
// 证书主体按 DER 原始顺序为 O=Aegis, CN=Aegis Test，SHA-256 取自 apksigner verify --print-certs。
const (
	demoAPK        = "testdata/inspect-demo-1.4.2-arm64-v8a.apk"
	demoCertSHA256 = "43f41ccc9d8b68a47a19cb5f62ceea501bc948a4f19467bc3f15f62aacf81fee"
)

func inspectBytes(t *testing.T, data []byte, name string) *Info {
	t.Helper()
	info, err := Inspect(bytes.NewReader(data), int64(len(data)), name)
	if err != nil {
		t.Fatalf("Inspect(%s): %v", name, err)
	}
	return info
}

func TestInspectAPK(t *testing.T) {
	data, err := os.ReadFile(demoAPK)
	if err != nil {
		t.Fatal(err)
	}
	info := inspectBytes(t, data, "inspect-demo-1.4.2-arm64-v8a.apk")
	if info.Kind != KindAPK || info.Platform != "android" {
		t.Fatalf("kind/platform = %s/%s", info.Kind, info.Platform)
	}
	if info.PackageName != "com.example.inspect" || info.VersionName != "1.4.2" || info.VersionCode != 42 {
		t.Fatalf("版本信息不对：%s %s %d", info.PackageName, info.VersionName, info.VersionCode)
	}
	if info.AppName != "Inspect Demo" {
		t.Fatalf("应用名 = %q", info.AppName)
	}
	if info.MinSdk != 24 || info.TargetSdk != 35 || info.MinOSLabel != "Android 7.0（API 24）" {
		t.Fatalf("SDK = %d/%d %q", info.MinSdk, info.TargetSdk, info.MinOSLabel)
	}
	if !slices.Equal(info.NativeAbis, []string{"arm64-v8a"}) || info.Abi != "arm64-v8a" {
		t.Fatalf("ABI = %v %s", info.NativeAbis, info.Abi)
	}
	if !slices.Equal(info.Permissions, []string{"android.permission.INTERNET", "android.permission.CAMERA"}) {
		t.Fatalf("权限 = %v", info.Permissions)
	}
	if !slices.Contains(info.Features, leanback) {
		t.Fatalf("特性 = %v", info.Features)
	}
	if !strings.HasPrefix(info.IconDataURL, "data:image/png;base64,") {
		t.Fatalf("图标 = %.40q", info.IconDataURL)
	}
	if info.Signer == nil {
		t.Fatal("没有读到签名")
	}
	if info.Signer.Scheme != "v3" || info.Signer.SHA256 != demoCertSHA256 {
		t.Fatalf("签名 = %+v", info.Signer)
	}
	if info.Signer.Subject != "O=Aegis, CN=Aegis Test" || info.Signer.NotAfter == "" {
		t.Fatalf("证书主体 / 有效期 = %q %q", info.Signer.Subject, info.Signer.NotAfter)
	}
	if len(info.Warnings) != 0 {
		t.Fatalf("不应有提醒：%v", info.Warnings)
	}
}

// rezip 把条目原样写进一个新 ZIP：签名块随之消失，等同未签名的包。
func rezip(t *testing.T, data []byte, extra map[string][]byte) []byte {
	t.Helper()
	src, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, f := range src.File {
		if err := w.Copy(f); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range extra {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(body)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestInspectAPKWithoutSigningBlock(t *testing.T) {
	data, _ := os.ReadFile(demoAPK)
	info := inspectBytes(t, rezip(t, data, nil), "demo.apk")
	if info.Signer != nil || !slices.Contains(info.Warnings, "安装包未签名，无法安装") {
		t.Fatalf("未签名的包：signer=%v warnings=%v", info.Signer, info.Warnings)
	}
	v1 := inspectBytes(t, rezip(t, data, map[string][]byte{"META-INF/CERT.RSA": []byte("x")}), "demo.apk")
	if !slices.Contains(v1.Warnings, "只有 v1 签名，Android 11 起部分设备会拒绝安装") {
		t.Fatalf("只有 v1 签名的包：%v", v1.Warnings)
	}
	// 再加一个架构就是合包，类型回到 universal
	multi := inspectBytes(t, rezip(t, data, map[string][]byte{"lib/x86_64/libdemo.so": []byte("x")}), "demo.apk")
	if !slices.Equal(multi.NativeAbis, []string{"arm64-v8a", "x86_64"}) || multi.Abi != "universal" {
		t.Fatalf("合包：%v %s", multi.NativeAbis, multi.Abi)
	}
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for name, body := range files {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(body)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestInspectHAP(t *testing.T) {
	data := zipOf(t, map[string][]byte{
		"module.json":            []byte(`{"app":{"bundleName":"com.example.hap","versionName":"2.0.1","versionCode":2000100,"minAPIVersion":12,"targetAPIVersion":14,"label":"$string:app_name"}}`),
		"libs/arm64-v8a/libx.so": []byte("x"),
	})
	info := inspectBytes(t, data, "demo.hap")
	if info.Kind != KindHAP || info.Platform != "harmony" || info.PackageName != "com.example.hap" ||
		info.VersionName != "2.0.1" || info.VersionCode != 2000100 || info.MinOSLabel != "HarmonyOS API 12" ||
		info.TargetSdk != 14 || info.AppName != "" || info.Abi != "arm64-v8a" {
		t.Fatalf("HAP = %+v", info)
	}
}

func TestInspectIPA(t *testing.T) {
	doc, err := plist.Marshal(map[string]any{
		"CFBundleIdentifier": "com.example.ios", "CFBundleDisplayName": "Demo",
		"CFBundleShortVersionString": "3.1.0", "CFBundleVersion": "310", "MinimumOSVersion": "15.0",
	}, plist.BinaryFormat)
	if err != nil {
		t.Fatal(err)
	}
	info := inspectBytes(t, zipOf(t, map[string][]byte{"Payload/Demo.app/Info.plist": doc}), "demo.ipa")
	if info.Kind != KindIPA || info.Platform != "ios" || info.PackageName != "com.example.ios" || info.AppName != "Demo" ||
		info.VersionName != "3.1.0" || info.VersionCode != 310 || info.MinOSLabel != "iOS 15.0" {
		t.Fatalf("IPA = %+v", info)
	}
}

func TestInspectDesktopAndInvalid(t *testing.T) {
	info := inspectBytes(t, []byte("MZ"), "Voyage-1.4.2-x64-setup.exe")
	if info.Kind != KindDesktop || info.Platform != "windows" || info.VersionName != "1.4.2" || info.Abi != "x64" {
		t.Fatalf("桌面包 = %+v", info)
	}
	if !slices.Contains(info.Warnings, "不是有效的 Windows 可执行文件，只记录文件本身") {
		t.Fatalf("坏的 exe 应提醒：%v", info.Warnings)
	}
	dmg := inspectBytes(t, []byte("x"), "Voyage-2.0.0.dmg")
	if dmg.Platform != "macos" || dmg.VersionName != "2.0.0" {
		t.Fatalf("dmg = %+v", dmg)
	}
	if _, err := Inspect(bytes.NewReader([]byte("not a zip")), 9, "broken.apk"); err == nil {
		t.Fatal("坏的 APK 应报错")
	}
	other := inspectBytes(t, []byte("plain"), "notes.txt")
	if other.Platform != "all" || len(other.Warnings) == 0 {
		t.Fatalf("未知类型 = %+v", other)
	}
}
