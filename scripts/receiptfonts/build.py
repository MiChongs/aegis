#!/usr/bin/env python3
"""生成 pkg/receipt/fonts/ 下的内嵌字体（产物提交进仓库，平时不必运行）。

    pip install fonttools
    python scripts/receiptfonts/build.py --src <放三个可变字体的目录> [--only sc-regular]

源文件来自 https://github.com/google/fonts/tree/main/ofl （SIL OFL 1.1）：
    sc.ttf    notosanssc/NotoSansSC[wght].ttf
    kr.ttf    notosanskr/NotoSansKR[wght].ttf
    sans.ttf  notosans/NotoSans[wdth,wght].ttf

三件事必须在这里做掉，PDF 引擎自己做不了：
  - 只取 TrueType（glyf）轮廓的字体。Linux 发行版的 Noto CJK 是 CFF 轮廓，gopdf 嵌不进去；
  - 可变字体固化成静态字重，否则取到的是默认实例（Thin）；
  - 去掉 hinting 与排版特性表，gopdf 不读它们。
"""
import argparse, gzip, io, os
from fontTools import subset
from fontTools.ttLib import TTFont
from fontTools.varLib import instancer

HANGUL = [*range(0x1100, 0x1200), *range(0x3130, 0x3190), *range(0xAC00, 0xD7A4)]
# 思源黑体没有的拉丁扩展、西里尔扩展、越南文与货币符号（₽ ₹ ฿ …）由 Noto Sans 补
EXTENDED = [*range(0x20, 0x530), *range(0x1E00, 0x2000), *range(0x2000, 0x2070), *range(0x20A0, 0x20D0), 0xE3F, 0x2116, 0x2122]


def common_han():
    """GB2312 + Big5 常用字：粗体只用于标题与名称，生僻字回落到常规体。"""
    out = set(range(0x20, 0x3100))
    out.update(range(0xFF00, 0xFFF0))
    for hi in range(0xA1, 0xFF):
        for lo in range(0x40, 0xFF):
            for codec in ("gb2312", "big5"):
                if codec == "big5" and hi > 0xC6:
                    continue  # C9 起是次常用字
                try:
                    out.add(ord(bytes([hi, lo]).decode(codec)))
                except (UnicodeDecodeError, TypeError):
                    pass
    return out


TARGETS = {
    "sc-regular": ("sc.ttf", 400, lambda cmap: cmap),
    "sc-bold": ("sc.ttf", 700, lambda cmap: common_han()),
    "kr-regular": ("kr.ttf", 400, lambda cmap: HANGUL),
    "kr-bold": ("kr.ttf", 700, lambda cmap: HANGUL),
    "ext-regular": ("sans.ttf", 400, lambda cmap: EXTENDED),
    "ext-bold": ("sans.ttf", 700, lambda cmap: EXTENDED),
}


def build(name, src, out):
    file, weight, pick = TARGETS[name]
    font = TTFont(os.path.join(src, file))
    wanted = set(pick(set(font.getBestCmap()))) & set(font.getBestCmap())
    opts = subset.Options()
    opts.hinting = False
    opts.layout_features = []
    opts.name_IDs = [0, 1, 2, 4, 6, 13, 14]
    opts.notdef_outline = True
    opts.drop_tables += ["GSUB", "GPOS", "GDEF", "BASE", "vhea", "vmtx", "VORG", "VVAR", "STAT", "DSIG", "MVAR"]
    sub = subset.Subsetter(opts)
    sub.populate(unicodes=wanted)
    sub.subset(font)
    limits = {a.axisTag: (weight if a.axisTag == "wght" else a.defaultValue) for a in font["fvar"].axes}
    font = instancer.instantiateVariableFont(font, limits, inplace=True, overlap=instancer.OverlapMode.KEEP_AND_DONT_SET_FLAGS)
    bold = weight >= 700
    font["head"].macStyle = 1 if bold else 0
    font["OS/2"].usWeightClass = weight
    for rec in font["name"].names:
        if rec.nameID == 2:
            rec.string = "Bold" if bold else "Regular"
    buf = io.BytesIO()
    font.save(buf)
    path = os.path.join(out, name + ".ttf.gz")
    with open(path, "wb") as fh:  # mtime=0：同样的输入产出逐字节相同的文件
        with gzip.GzipFile(filename="", mode="wb", fileobj=fh, compresslevel=9, mtime=0) as gz:
            gz.write(buf.getvalue())
    print(f"{name}: {len(wanted)} 字，{len(buf.getvalue())} → {os.path.getsize(path)} 字节", flush=True)


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("--src", required=True)
    ap.add_argument("--out", default=os.path.join(os.path.dirname(__file__), "..", "..", "pkg", "receipt", "fonts"))
    ap.add_argument("--only", choices=TARGETS)
    a = ap.parse_args()
    for target in [a.only] if a.only else TARGETS:
        build(target, a.src, a.out)
