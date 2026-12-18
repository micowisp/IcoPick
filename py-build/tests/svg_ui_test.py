# -*- coding: utf-8 -*-
"""SVG 导入的 UI 层冒烟：走 load() 完整线程链路 -> 预览 -> 尺寸档位 -> 导出合成。

用法： python tests/svg_ui_test.py   （需要有桌面会话）
"""
import os
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, ROOT)

import app as A
import make_fixtures as F

F.build_svg_samples()


def pump(root, s=0.4):
    end = time.time() + s
    while time.time() < end:
        root.update()
        time.sleep(0.015)


def wait_idle(root, timeout=8.0):
    end = time.time() + timeout
    while time.time() < end:
        root.update()
        if not ui._busy:
            return True
        time.sleep(0.02)
    return False


root = A._create_root()
ui = A.IconExtractorApp(root)
pump(root, 0.6)

print("== 导入 SVG")
ui.load(os.path.join(HERE, "demo_rect.svg"))
assert wait_idle(root), "加载超时"
assert ui.current is not None, "SVG 未加载进 current"
assert ui.current.kind == "SVG", ui.current.kind
print("  kind", ui.current.kind, "size", (ui.current.width, ui.current.height),
      "native", ui.current.native_sizes)

print("== 尺寸档位（原生高亮）")
ui._pick_size("128")
pump(root, 0.2)
img, exact = ui._compose(128, for_ico=False)
assert img.size == (128, 128), img.size
print("  128 档位导出", img.size, "exact", exact)

print("== ICO 合成")
ui._pick_size("512")
ico, exact = ui._compose(512, for_ico=True)
assert ico.size[0] <= 256 and ico.size[0] >= 16, ico.size
print("  ICO", ico.size)

print("== 网络字节 SVG")
from icon_extract import extract_image_bytes
text = F.SVG_SAMPLES["demo_wide.svg"].encode("utf-8")
net = extract_image_bytes(text, "http://x/a.svg")
assert net.kind == "SVG" and net.native_for(128)
print("  ok", net.kind, net.image.size)

print("\nSVG UI TEST PASS")
root.destroy()
