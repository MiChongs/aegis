package pkginspect

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// MSIX / APPX 与它们的合包（msixbundle / appxbundle）。
//
//	单包  AppxManifest.xml：Identity（Name、Version、ProcessorArchitecture、Publisher）、显示名、最低系统版本、图标
//	合包  AppxMetadata/AppxBundleManifest.xml：Identity 与各架构的应用包；显示名与图标取自其中一个应用包

const xmlMaxBytes = 4 << 20

// decodeXML 宽松解析：不校验声明的编码（这里处理的文件都是 UTF-8），非严格模式容忍未知实体。
func decodeXML(data []byte, v any) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	d.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	return d.Decode(v)
}

type appxIdentity struct {
	Name      string `xml:"Name,attr"`
	Version   string `xml:"Version,attr"`
	Publisher string `xml:"Publisher,attr"`
	Arch      string `xml:"ProcessorArchitecture,attr"`
}

type appxManifest struct {
	Identity   appxIdentity `xml:"Identity"`
	Properties struct {
		DisplayName          string `xml:"DisplayName"`
		PublisherDisplayName string `xml:"PublisherDisplayName"`
		Logo                 string `xml:"Logo"`
	} `xml:"Properties"`
	Families []struct {
		Name       string `xml:"Name,attr"`
		MinVersion string `xml:"MinVersion,attr"`
	} `xml:"Dependencies>TargetDeviceFamily"`
	OSMinVersion string `xml:"Prerequisites>OSMinVersion"`
	Applications []struct {
		Visual struct {
			DisplayName string `xml:"DisplayName,attr"`
			Logo        string `xml:"Square150x150Logo,attr"`
		} `xml:"VisualElements"`
	} `xml:"Applications>Application"`
}

type appxBundleManifest struct {
	Identity appxIdentity `xml:"Identity"`
	Packages []struct {
		Type     string `xml:"Type,attr"`
		Arch     string `xml:"Architecture,attr"`
		FileName string `xml:"FileName,attr"`
	} `xml:"Packages>Package"`
}

func inspectMSIX(r io.ReaderAt, size int64, info *Info) error {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return errors.New("无法按 ZIP 读取")
	}
	bundle, err := readZip(zr, "AppxMetadata/AppxBundleManifest.xml", xmlMaxBytes)
	if err != nil {
		return err
	}
	if bundle == nil {
		return inspectAppx(zr, info)
	}
	var m appxBundleManifest
	if err := decodeXML(bundle, &m); err != nil {
		return errors.New("AppxBundleManifest.xml 格式错误")
	}
	var archs []string
	appFile := ""
	for _, p := range m.Packages {
		if !strings.EqualFold(p.Type, "application") {
			continue // resource 类型是语言与缩放资源包
		}
		archs = append(archs, p.Arch)
		if appFile == "" {
			appFile = strings.ReplaceAll(p.FileName, "\\", "/")
		}
	}
	opener := newNestedOpener(r, size)
	defer opener.close()
	if f := zipFile(zr, appFile); f != nil {
		if inner, _, _, err := opener.open(f); err == nil {
			_ = inspectAppx(inner, info)
		}
	}
	info.setArchs(archs...)
	applyAppxIdentity(m.Identity, info)
	return nil
}

func inspectAppx(zr *zip.Reader, info *Info) error {
	data, err := readZip(zr, "AppxManifest.xml", xmlMaxBytes)
	if err != nil {
		return err
	}
	var m appxManifest
	if data == nil || decodeXML(data, &m) != nil {
		return errors.New("没有找到可解析的 AppxManifest.xml")
	}
	info.setArchs(m.Identity.Arch)
	info.AppName = literalResource(m.Properties.DisplayName)
	info.Publisher = literalResource(m.Properties.PublisherDisplayName)
	logos := []string{}
	for _, app := range m.Applications {
		info.AppName = firstNonEmpty(info.AppName, literalResource(app.Visual.DisplayName))
		logos = append(logos, app.Visual.Logo)
	}
	info.IconDataURL = appxLogo(zr, append(logos, m.Properties.Logo))
	minVersion := m.OSMinVersion
	for i, family := range m.Families {
		if i == 0 || family.Name == "Windows.Desktop" {
			minVersion = family.MinVersion
		}
	}
	info.MinOSLabel = windowsVersionLabel(strings.TrimSpace(minVersion))
	applyAppxIdentity(m.Identity, info)
	return nil
}

func applyAppxIdentity(id appxIdentity, info *Info) {
	info.PackageName = id.Name
	info.Publisher = firstNonEmpty(info.Publisher, id.Publisher)
	info.applyDesktopVersion(trimQuadVersion(id.Version))
}

// literalResource 「ms-resource:」开头的是资源引用，编译在 resources.pri 里，取不到。
func literalResource(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(strings.ToLower(value), "ms-resource:") {
		return ""
	}
	return value
}

// trimQuadVersion MSIX 的版本恒为四段，末尾的 0 段去掉，与 exe 的数字版本同一规则。
func trimQuadVersion(text string) string {
	var parts [4]uint16
	items := strings.Split(strings.TrimSpace(text), ".")
	if len(items) != 4 {
		return strings.TrimSpace(text)
	}
	for i, item := range items {
		n, err := strconv.ParseUint(item, 10, 16)
		if err != nil {
			return strings.TrimSpace(text)
		}
		parts[i] = uint16(n)
	}
	return numericVersion(parts)
}

// windowsVersionLabel 10.0.17763.0 → 「Windows 10（10.0.17763）」；内部版本 22000 起是 Windows 11。
func windowsVersionLabel(version string) string {
	if version == "" {
		return ""
	}
	short := trimQuadVersion(version)
	parts := strings.Split(version, ".")
	if parts[0] != "10" {
		return "Windows（" + firstNonEmpty(short, version) + "）"
	}
	name := "Windows 10"
	if len(parts) > 2 {
		if build, err := strconv.Atoi(parts[2]); err == nil && build >= 22000 {
			name = "Windows 11"
		}
	}
	return name + "（" + short + "）"
}

// appxLogo 清单里写的是 Assets\Logo.png，实际文件通常带限定词（Logo.scale-200.png）。取最大的一张，跳过高对比度版本。
func appxLogo(zr *zip.Reader, refs []string) string {
	for _, ref := range refs {
		ref = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(ref), "\\", "/"))
		if ref == "" || !bitmapPattern.MatchString(ref) {
			continue
		}
		ext := path.Ext(ref)
		stem := strings.TrimSuffix(ref, ext)
		var best *zip.File
		for _, f := range zr.File {
			name := strings.ToLower(f.Name)
			if plain, err := url.PathUnescape(name); err == nil {
				name = plain
			}
			if name != ref && !(strings.HasPrefix(name, stem+".") && strings.HasSuffix(name, ext)) {
				continue
			}
			if strings.Contains(name, "contrast-") || f.UncompressedSize64 > iconMaxBytes {
				continue
			}
			if best == nil || f.UncompressedSize64 > best.UncompressedSize64 {
				best = f
			}
		}
		if best == nil {
			continue
		}
		if data, err := readZip(zr, best.Name, iconMaxBytes); err == nil && len(data) > 0 {
			return "data:" + imageMime(ref) + ";base64," + base64.StdEncoding.EncodeToString(data)
		}
	}
	return ""
}
