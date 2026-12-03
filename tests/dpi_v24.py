# -*- coding: utf-8 -*-
"""v24 DPI 视觉核对：收起 / 展开 / 生成 / 信息栏边界，100% 与 150%。

用法: python _test/dpi_v24.py [100|150]
"""
import ctypes
import os
import sys
import time

SCALE_ARG = (sys.argv[1] if len(sys.argv) > 1 else "100").strip()
if SCALE_ARG in ("100", "150"):
    os.environ["ICON_EXTRACT_SCALE"] = str(int(SCALE_ARG) / 100.0)

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from ctypes import wintypes

import app as A
from PIL import Image

OUT = os.path.dirname(os.path.abspath(__file__))
TAG = f"v24_dpi{SCALE_ARG}"


class BITMAPINFOHEADER(ctypes.Structure):
    _fields_ = [
        ("biSize", ctypes.c_uint32), ("biWidth", ctypes.c_int32),
        ("biHeight", ctypes.c_int32), ("biPlanes", ctypes.c_uint16),
        ("biBitCount", ctypes.c_uint16), ("biCompression", ctypes.c_uint32),
        ("biSizeImage", ctypes.c_uint32), ("biXPelsPerMeter", ctypes.c_int32),
        ("biYPelsPerMeter", ctypes.c_int32), ("biClrUsed", ctypes.c_uint32),
        ("biClrImportant", ctypes.c_uint32),
    ]


def capture(hwnd, path):
    user32, gdi32 = ctypes.windll.user32, ctypes.windll.gdi32
    rect = wintypes.RECT()
    user32.GetWindowRect(hwnd, ctypes.byref(rect))
    w, h = rect.right - rect.left, rect.bottom - rect.top
    if w <= 0 or h <= 0:
        print("skip empty hwnd", hwnd, path)
        return
    hdc = user32.GetWindowDC(hwnd)
    mdc = gdi32.CreateCompatibleDC(hdc)
    bmp = gdi32.CreateCompatibleBitmap(hdc, w, h)
    gdi32.SelectObject(mdc, bmp)
    user32.PrintWindow(hwnd, mdc, 2)  # PW_RENDERFULLCONTENT
    bi = BITMAPINFOHEADER()
    bi.biSize = ctypes.sizeof(BITMAPINFOHEADER)
    bi.biWidth = w
    bi.biHeight = -h
    bi.biPlanes = 1
    bi.biBitCount = 32
    buf = ctypes.create_string_buffer(w * h * 4)
    gdi32.GetDIBits(mdc, bmp, 0, h, buf, ctypes.byref(bi), 0)
    img = Image.frombuffer("RGBA", (w, h), buf, "raw", "BGRA", 0, 1)
    img.convert("RGB").save(path)
    gdi32.DeleteObject(bmp)
    gdi32.DeleteDC(mdc)
    user32.ReleaseDC(hwnd, hdc)
    print("saved", os.path.basename(path), (w, h))


def hwnd_of(win):
    return ctypes.windll.user32.GetParent(win.winfo_id()) or win.winfo_id()


def pump(root, seconds=0.3):
    end = time.time() + seconds
    while time.time() < end:
        root.update()
        time.sleep(0.015)


def wait_idle(root, ui, tries=120):
    for _ in range(tries):
        root.update()
        time.sleep(0.03)
        if not ui._busy:
            return


root = A._create_root()
ui = A.IconExtractorApp(root)
pump(root, 0.9)
print("scale", A.SCALE, "win", root.winfo_width(), root.winfo_height(),
      "qr_w", A.QR_W)

capture(hwnd_of(root), os.path.join(OUT, f"{TAG}_1_empty.png"))

ui.load(os.path.join(OUT, "demo_full.apk"))
wait_idle(root, ui)
pump(root, 0.4)
bar = ui._app_info
print("info bar", bar._visible, bar.W, bar.H)
capture(hwnd_of(root), os.path.join(OUT, f"{TAG}_2_loaded.png"))
if bar._visible:
    capture(hwnd_of(bar.win), os.path.join(OUT, f"{TAG}_2_info.png"))

# 边界：信息栏可见时展开面板
ui.on_make_qr()
pump(root, 0.5)
print("expanded", ui._qr_expanded, "win", root.winfo_width())
capture(hwnd_of(root), os.path.join(OUT, f"{TAG}_3_expanded.png"))
if bar._visible:
    capture(hwnd_of(bar.win), os.path.join(OUT, f"{TAG}_3_info.png"))

panel = ui._qr_panel
panel.text.insert("1.0", "IcoPick v24 DPI 核对")
pump(root, 0.2)
panel._ok()
pump(root, 0.6)
print("generated", ui.current.width, ui.status.cget("text"))
capture(hwnd_of(root), os.path.join(OUT, f"{TAG}_4_generated.png"))

ui._qr_collapse()
pump(root, 0.4)
print("collapsed", root.winfo_width())
capture(hwnd_of(root), os.path.join(OUT, f"{TAG}_5_collapsed.png"))

ui._finish_load(A.extract_icon(os.path.join(OUT, "demo_legacy.apk")),
                "导入", "demo_legacy")
pump(root, 0.3)
print("bar hidden", not ui._app_info._visible)

root.destroy()
print("DONE", TAG)
