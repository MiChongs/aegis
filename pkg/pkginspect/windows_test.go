package pkginspect

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// testdata 里的两个 exe 由 MSVC（cl + rc）编译：版本资源写了 ProductName「Inspect Demo」、ProductVersion 1.4.2、
// 自定义的 VersionCode 1040299 与一个 32×32 图标。
//   - InspectDemo-Setup-1.4.2-x64.exe：signtool 用自签证书（O=Aegis, CN=Aegis Test Signing）签名后，
//     在末尾追加了一段数据，与 Voyage 安装包「外壳 + 载荷」的结构相同；
//   - inspect-demo-unsigned.exe：同一个程序，没有签名。
//
// 证书 SHA-256 取自 openssl x509 -outform der | sha256sum。
const demoExeCertSHA256 = "d5d398a5c8c3568ce5d08155edd5a0ac704caccab67641b3f0195e886b1f22de"

func TestInspectWindowsExe(t *testing.T) {
	data, err := os.ReadFile("testdata/InspectDemo-Setup-1.4.2-x64.exe")
	if err != nil {
		t.Fatal(err)
	}
	info := inspectBytes(t, data, "InspectDemo-Setup-1.4.2-x64.exe")
	if info.Kind != KindDesktop || info.Platform != "windows" || info.Abi != "x64" || !slices.Equal(info.NativeAbis, []string{"x64"}) {
		t.Fatalf("类型 = %s %s %s %v", info.Kind, info.Platform, info.Abi, info.NativeAbis)
	}
	if info.AppName != "Inspect Demo" || info.VersionName != "1.4.2" || info.VersionCode != 1040299 {
		t.Fatalf("版本资源 = %q %q %d", info.AppName, info.VersionName, info.VersionCode)
	}
	if !strings.HasPrefix(info.IconDataURL, "data:image/x-icon;base64,") {
		t.Fatalf("图标 = %.40q", info.IconDataURL)
	}
	if info.Signer == nil || info.Signer.Scheme != "authenticode" || info.Signer.SHA256 != demoExeCertSHA256 ||
		info.Signer.Subject != "O=Aegis, CN=Aegis Test Signing" || info.Signer.NotAfter == "" {
		t.Fatalf("签名 = %+v", info.Signer)
	}
	if len(info.Warnings) != 0 {
		t.Fatalf("不应有提醒：%v", info.Warnings)
	}
}

func TestInspectWindowsExeUnsigned(t *testing.T) {
	data, err := os.ReadFile("testdata/inspect-demo-unsigned.exe")
	if err != nil {
		t.Fatal(err)
	}
	info := inspectBytes(t, data, "setup.exe")
	if info.VersionCode != 1040299 || info.Signer != nil || !slices.Contains(info.Warnings, "安装包没有数字签名，Windows 会提示发布者未知") {
		t.Fatalf("未签名的 exe = %+v", info)
	}
}

func TestSplitWindowsVersion(t *testing.T) {
	for _, c := range []struct {
		in   string
		name string
		code int64
	}{
		{"1.4.2+42", "1.4.2", 42},
		{"1.0.11-alpha.3+1001103", "1.0.11-alpha.3", 1001103},
		{"1.4.2", "1.4.2", 0},
		{"", "", 0},
	} {
		name, code := splitWindowsVersion(c.in)
		if name != c.name || code != c.code {
			t.Fatalf("%q → %q %d", c.in, name, code)
		}
	}
	if got := numericVersion([4]uint16{1, 4, 2, 0}); got != "1.4.2" {
		t.Fatalf("numericVersion = %s", got)
	}
	if got := numericVersion([4]uint16{1, 0, 0, 7}); got != "1.0.0.7" {
		t.Fatalf("numericVersion = %s", got)
	}
}
