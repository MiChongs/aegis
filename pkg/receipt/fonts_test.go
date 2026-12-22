package receipt

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"aegis/pkg/fontkit"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// 与运行环境无关是内嵌字体的全部意义：关掉系统字体，中文与其它语言都不能缺一个字。
// 没装任何字体的 Linux 容器就是这个场景。
func TestEveryLocaleRendersWithoutSystemFonts(t *testing.T) {
	r := newTestRenderer(t, FontConfig{DisableSystemScan: true, Dirs: []string{filepath.Join(t.TempDir(), "none")}})
	for _, info := range r.Locales() {
		// 换几种币种：₽ ₹ ฿ ₩ 都不在中文字体里
		for _, currency := range []string{"CNY", "RUB", "INR", "THB", "KRW", "VND", ""} {
			doc := sampleDocument()
			doc.Currency = currency
			doc.Customer.Name = "𫖯𬬭𬭎 龘靐 龍鳳 あア 한국어 Łódź Ёлка Việt"
			res, err := r.Render(doc, Options{LocalePrefs: []string{info.Tag}})
			if err != nil {
				t.Fatalf("%s/%s：%v", info.Tag, currency, err)
			}
			if len(res.MissingGlyphs) > 0 {
				t.Errorf("%s/%s 缺字：%q", info.Tag, currency, string(res.MissingGlyphs))
			}
			if res.Locale != info.Tag {
				t.Errorf("%s 被换成了 %s", info.Tag, res.Locale)
			}
		}
	}
	if len(r.fonts.extra) != 0 {
		t.Error("不该读取任何外部字体")
	}
}

// 国标与大五码的全部字符都要画得出来，常规体与粗体各查一遍。
func TestEmbeddedFontsCoverChineseCharsets(t *testing.T) {
	lib := &fontLibrary{cfg: FontConfig{DisableSystemScan: true}}
	check := func(name string, decode func([]byte) (string, error), hiFrom, hiTo, loFrom, loTo int) {
		total := 0
		var missing []rune
		for hi := hiFrom; hi <= hiTo; hi++ {
			for lo := loFrom; lo <= loTo; lo++ {
				text, err := decode([]byte{byte(hi), byte(lo)})
				runes := []rune(text)
				if err != nil || len(runes) != 1 || runes[0] < 0x4E00 || runes[0] > 0x9FFF {
					continue
				}
				total++
				for _, bold := range []bool{false, true} {
					if face, err := lib.faceFor(runes[0], bold); err != nil {
						t.Fatal(err)
					} else if face == nil {
						missing = append(missing, runes[0])
					}
				}
			}
		}
		if total < 6000 || len(missing) > 0 {
			t.Errorf("%s：共 %d 字，缺 %d 字 %q", name, total, len(missing), string(missing))
		}
	}
	gbk, big5 := simplifiedchinese.GBK, traditionalchinese.Big5
	check("GBK", func(b []byte) (string, error) { return gbk.NewDecoder().String(string(b)) }, 0x81, 0xFE, 0x40, 0xFE)
	check("Big5", func(b []byte) (string, error) { return big5.NewDecoder().String(string(b)) }, 0xA1, 0xF9, 0x40, 0xFE)
}

// 渲染器全局共用一份字体，凭证却会并发生成。
func TestConcurrentRendersAreIndependent(t *testing.T) {
	r := newTestRenderer(t, FontConfig{DisableSystemScan: true})
	var wg sync.WaitGroup
	for _, info := range r.Locales() {
		for range 4 {
			wg.Go(func() {
				res, err := r.Render(sampleDocument(), Options{LocalePrefs: []string{info.Tag}})
				if err != nil {
					t.Errorf("%s：%v", info.Tag, err)
					return
				}
				if title := r.Localizer(info.Tag).T(TitleKey(TypeReceipt)); !strings.Contains(allText(res.PDF), title) {
					t.Errorf("%s：抬头 %q 不见了", info.Tag, title)
				}
			})
		}
	}
	wg.Wait()
}

// 显式配置排在最前；目录不存在是常态，不该报错。
func TestExtraFontPathOrder(t *testing.T) {
	paths := extraFontPaths(FontConfig{
		RegularPath: "/opt/fonts/a.ttf", BoldPath: "/opt/fonts/b.ttf",
		Dirs: []string{filepath.Join(t.TempDir(), "nope"), ""}, DisableSystemScan: true,
	})
	if len(paths) < 2 || paths[0] != "/opt/fonts/a.ttf" || paths[1] != "/opt/fonts/b.ttf" {
		t.Fatalf("显式配置未排在最前：%v", paths)
	}
}

// 配错的补充字体在启动时就要说出来，而不是等某个生僻字出现才发现。
func TestCheckFontsReportsUnusableConfig(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "font.otf")
	if err := os.WriteFile(bad, append([]byte("OTTO"), make([]byte, 64)...), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := newTestRenderer(t, FontConfig{}).CheckFonts(); len(got) != 0 {
		t.Errorf("没有配置时不该有问题：%v", got)
	}
	got := newTestRenderer(t, FontConfig{RegularPath: bad}).CheckFonts()
	if len(got) != 1 || !errors.Is(got[0], fontkit.ErrCFFOutlines) {
		t.Errorf("得到 %v，期望 ErrCFFOutlines", got)
	}
}
