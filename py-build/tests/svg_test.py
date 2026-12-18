# -*- coding: utf-8 -*-
"""SVG 导入支持回归测试（无需启动 GUI）。

用法： python tests/svg_test.py
"""
import gzip
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, ROOT)

import icon_extract as E
import svg_extract as S
import make_fixtures as F

F.build_svg_samples()

PASS = 0


def check(name, cond, detail=""):
    global PASS
    assert cond, f"FAIL: {name} {detail}"
    PASS += 1
    print(f"  ok  {name}")


def center(im, rgba=True):
    im = im.convert("RGBA") if rgba else im
    return im.getpixel((im.width // 2, im.height // 2))


print("[1] 类型识别")
check("detect svg", E.detect_kind(os.path.join(HERE, "demo_rect.svg")) == "SVG")
check("detect svgz by sniff", S.looks_like_svg(
    b'<?xml version="1.0"?><svg viewBox="0 0 1 1"></svg>'))
check("plain xml 不误判", not S.looks_like_svg(b'<?xml?><manifest></manifest>'))

print("[2] extract_icon 全档位变体")
res = E.extract_icon(os.path.join(HERE, "demo_rect.svg"))
check("kind=SVG", res.kind == "SVG", res.kind)
check("非应用包", not res.is_app_package)
check("原始为方形 100", res.width == 100 and res.height == 100, (res.width, res.height))
for size in S.SVG_VARIANT_SIZES:
    v = res.native_for(size)
    check(f"原生档位 {size}", v is not None and max(v.size) == size,
          None if v is None else v.size)
check("红色正确", center(res.image)[:3] == (232, 17, 35), center(res.image))

print("[3] 按 width/height 决定原始尺寸")
icon_res = E.extract_icon(os.path.join(HERE, "demo_icon.svg"))
check("原始 192", max(icon_res.image.size) == 192, icon_res.image.size)
check("星形中心偏白", sum(center(icon_res.image)[:3]) > 600, center(icon_res.image))

print("[4] 非方形宽高比")
wide = E.extract_icon(os.path.join(HERE, "demo_wide.svg"))
check("宽高比 2:1", (wide.width, wide.height) == (512, 256) or
      abs(wide.width / wide.height - 2.0) < 0.05, wide.image.size)
check("档位 256 原生", wide.native_for(256) is not None and
      max(wide.native_for(256).size) == 256,
      None if wide.native_for(256) is None else wide.native_for(256).size)

print("[5] gzip 压缩的 svgz")
raw = F.SVG_SAMPLES["demo_wide.svg"].encode("utf-8")
gz_path = os.path.join(HERE, "demo_wide.svgz")
with open(gz_path, "wb") as fh:
    fh.write(gzip.compress(raw))
check("svgz 识别", E.detect_kind(gz_path) == "SVG")
gz_res = E.extract_icon(gz_path)
check("svgz 渲染", gz_res.kind == "SVG" and gz_res.image is not None)

print("[6] 网络字节入口")
net = E.extract_image_bytes(F.SVG_SAMPLES["demo_rect.svg"].encode("utf-8"), "http://x/icon.svg")
check("bytes -> SVG", net.kind == "SVG")
check("bytes 变体齐全", net.native_for(128) is not None)
net_gz = E.extract_image_bytes(gzip.compress(raw), "http://x/icon.svgz")
check("bytes gzip -> SVG", net_gz.kind == "SVG")

print(f"\nALL PASS  ({PASS} checks)")
