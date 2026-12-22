package receipt

import (
	"bytes"
	"compress/gzip"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"aegis/pkg/fontkit"

	"github.com/signintech/gopdf"
)

// 内嵌字体。由 scripts/receiptfonts/build.py 从 Noto 可变字体生成，许可见 fonts/OFL.txt。
//
// 为什么不用系统字体：Linux 发行版（Alpine 的 font-noto-cjk、Debian 的 fonts-noto-cjk）装的
// Noto CJK 是 CFF 轮廓，PDF 引擎只能嵌 TrueType 轮廓，装了也用不上 —— 中文凭证会整份降级成英文、
// 用户昵称变成一串问号。字体随二进制走之后，凭证与运行环境无关。
//
//go:embed fonts/*.ttf.gz
var fontFS embed.FS

// FontConfig 补充字体的来源。
//
// 内嵌字体已覆盖简繁中文（含扩展 A 区）、日文、韩文、拉丁、希腊与西里尔字符，**不需要任何配置**。
// 这里配置的字体只在出现内嵌字体没有的字符时才会被读取，用来补生僻字或其它文字。
type FontConfig struct {
	// RegularPath / BoldPath 显式指定字体文件（TrueType 轮廓的 .ttf 或 .ttc）
	RegularPath string
	BoldPath    string
	// Dirs 额外的字体搜索目录，按顺序扫描
	Dirs []string
	// DisableSystemScan 不在系统字体目录里找补充字体
	DisableSystemScan bool
}

// fontFace 一个可以画进 PDF 的字型。
type fontFace struct {
	*fontkit.Face
	// family 注册进 PDF 引擎的族名，每个字型独占一个
	family string
	// parsed 引擎侧的解析结果。解析一次全局复用，每份凭证只复制一个很小的结构体
	parsed *gopdf.FontContainer
}

func newFontFace(family string, face *fontkit.Face) (*fontFace, error) {
	parsed := &gopdf.FontContainer{}
	if err := parsed.AddTTFFontData(family, face.Data); err != nil {
		return nil, fmt.Errorf("receipt: 解析字型 %s 失败：%w", face, err)
	}
	return &fontFace{Face: face, family: family, parsed: parsed}, nil
}

// embeddedFace 按需解压并解析一个内嵌字型，进程内只做一次。
// 一份纯中文凭证用不到韩文字型，就不会为它付出解压与常驻内存的代价。
func embeddedFace(name string) func() (*fontFace, error) {
	return sync.OnceValues(func() (*fontFace, error) {
		packed, err := fontFS.ReadFile("fonts/" + name + ".ttf.gz")
		if err != nil {
			return nil, fmt.Errorf("receipt: 内嵌字体 %s 缺失：%w", name, err)
		}
		reader, err := gzip.NewReader(bytes.NewReader(packed))
		if err != nil {
			return nil, fmt.Errorf("receipt: 内嵌字体 %s 损坏：%w", name, err)
		}
		raw, err := io.ReadAll(reader)
		if err != nil {
			return nil, fmt.Errorf("receipt: 内嵌字体 %s 损坏：%w", name, err)
		}
		face, err := fontkit.Load("embedded:"+name, raw, 0)
		if err != nil {
			return nil, err
		}
		return newFontFace("noto-"+name, face)
	})
}

var (
	faceSC      = embeddedFace("sc-regular")
	faceSCBold  = embeddedFace("sc-bold")
	faceKR      = embeddedFace("kr-regular")
	faceKRBold  = embeddedFace("kr-bold")
	faceExt     = embeddedFace("ext-regular")
	faceExtBold = embeddedFace("ext-bold")

	// 查找次序。粗体只收常用字，生僻字回落到常规体 —— 字重略轻好过缺字。
	regularChain = []func() (*fontFace, error){faceSC, faceKR, faceExt}
	boldChain    = []func() (*fontFace, error){faceSCBold, faceSC, faceKRBold, faceExtBold}
)

// fontLibrary 逐字符选字型。
type fontLibrary struct {
	cfg FontConfig

	extraOnce sync.Once
	extra     []*fontFace
}

// faceFor 能画出 r 的第一个字型；都画不出来时返回 nil。
// error 只在内嵌资源本身坏掉时出现，那是构建事故。
func (l *fontLibrary) faceFor(r rune, bold bool) (*fontFace, error) {
	chain := regularChain
	if bold {
		chain = boldChain
	}
	for _, load := range chain {
		face, err := load()
		if err != nil {
			return nil, err
		}
		if face.Covers(r) {
			return face, nil
		}
	}
	l.extraOnce.Do(l.loadExtra)
	for _, face := range l.extra {
		if face.Covers(r) {
			return face, nil
		}
	}
	return nil, nil
}

// describe 供启动日志与管理端自检使用。不含补充字体的状态：它们用到时才读取。
func (l *fontLibrary) describe() string {
	return "内嵌 Noto Sans（简体、繁体、日文、韩文、拉丁、西里尔）"
}

// loadExtra 读取补充字体。上限是为了不让一个生僻字把系统里几百个字体全读一遍。
func (l *fontLibrary) loadExtra() {
	const maxFaces, maxFiles = 4, 12
	for i, path := range extraFontPaths(l.cfg) {
		if i >= maxFiles || len(l.extra) >= maxFaces {
			return
		}
		if face, err := loadFontFile(fmt.Sprintf("extra-%d", i), path); err == nil {
			l.extra = append(l.extra, face)
		}
	}
}

// checkConfigured 试读显式配置的字体文件，返回读不了的原因。
//
// 补充字体平时用到才读，配错了要等某个生僻字出现才看得出来；
// 因此显式写进配置的那几个在启动时就验一遍。没有配置时什么都不做。
func (l *fontLibrary) checkConfigured() []error {
	var problems []error
	for _, path := range []string{l.cfg.RegularPath, l.cfg.BoldPath} {
		if path = strings.TrimSpace(path); path == "" {
			continue
		}
		if _, err := loadFontFile("check", path); err != nil {
			problems = append(problems, fmt.Errorf("补充字体 %s 不可用：%w", path, err))
		}
	}
	return problems
}

func loadFontFile(family, path string) (*fontFace, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	face, err := fontkit.Load(path, raw, 0)
	if err != nil {
		return nil, err
	}
	return newFontFace(family, face)
}

// extraFontPaths 补充字体的候选路径：显式配置 → 配置的目录与随部署分发的目录 → 系统字体目录。
func extraFontPaths(cfg FontConfig) []string {
	var paths []string
	add := func(candidates ...string) {
		for _, path := range candidates {
			path = strings.TrimSpace(path)
			if path != "" && !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}
	add(cfg.RegularPath, cfg.BoldPath)
	for _, dir := range append(slices.Clone(cfg.Dirs), "assets/fonts", "data/fonts") {
		add(scanDir(dir, 2)...)
	}
	// 系统目录里只收文件名像大字符集的，逐个解析几百个拉丁字体没有意义
	if !cfg.DisableSystemScan {
		for _, dir := range systemFontDirs() {
			for _, path := range scanDir(dir, 3) {
				if wideFontRank(path) < len(wideFontHints) {
					add(path)
				}
			}
		}
	}
	return paths
}

// scanDir 列出目录下的字体文件（含至多 depth 层子目录），字符集大的排在前面。
func scanDir(dir string, depth int) []string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil
	}
	var found []string
	root := filepath.Clean(dir)
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // 目录不存在是常态（多数部署没有 assets/fonts），不该中断扫描
		}
		if entry.IsDir() {
			if path != root && strings.Count(strings.TrimPrefix(path, root), string(filepath.Separator)) > depth {
				return filepath.SkipDir
			}
			return nil
		}
		// .otf 是 CFF 轮廓，PDF 引擎读不了；显式配置时由 fontkit 明确报错
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".ttf", ".ttc":
			found = append(found, path)
		}
		return nil
	})
	sort.SliceStable(found, func(i, j int) bool { return wideFontRank(found[i]) < wideFontRank(found[j]) })
	return found
}

// wideFontHints 字符集足够大、值得拿来补字的常见字体文件名特征，越靠前越优先。
// 前几个专收扩展 B 区以后的生僻字。
var wideFontHints = []string{
	"simsunb", "simsunextg", "hanamin", "hanazono", "babelstone", "plangothic", "jigmo",
	"sarasa", "lxgw", "arialunicode", "droidsansfallback", "wqy", "unifont", "notosans", "dejavusans",
}

func wideFontRank(path string) int {
	name := strings.ToLower(filepath.Base(path))
	name = strings.NewReplacer(" ", "", "-", "", "_", "").Replace(name)
	for rank, hint := range wideFontHints {
		if strings.Contains(name, hint) {
			return rank
		}
	}
	return len(wideFontHints)
}

func systemFontDirs() []string {
	switch runtime.GOOS {
	case "windows":
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		return []string{filepath.Join(root, "Fonts")}
	case "darwin":
		return []string{"/Library/Fonts", "/System/Library/Fonts"}
	default: // linux 及其它类 unix
		dirs := []string{"/usr/share/fonts", "/usr/local/share/fonts"}
		if home, err := os.UserHomeDir(); err == nil {
			dirs = append(dirs, filepath.Join(home, ".fonts"), filepath.Join(home, ".local", "share", "fonts"))
		}
		return dirs
	}
}
