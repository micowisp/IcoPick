# -*- coding: utf-8 -*-
"""展开态桌面实拍：确认标题栏按钮是否被扩展面板遮挡。"""
import ctypes
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

import app as A
from PIL import ImageGrab

OUT = os.path.dirname(os.path.abspath(__file__))


def pump(root, seconds=0.4):
    end = time.time() + seconds
    while time.time() < end:
        root.update()
        time.sleep(0.015)


def hwnd_of(win):
    return ctypes.windll.user32.GetParent(win.winfo_id()) or win.winfo_id()


def grab(hwnd, pad=0):
    rect = (ctypes.c_long * 4)()
    ctypes.windll.user32.GetWindowRect(hwnd, rect)
    l, t, r, b = rect
    return ImageGrab.grab(bbox=(l - pad, t - pad, r + pad, b + pad),
                          all_screens=True)


root = A._create_root()
ui = A.IconExtractorApp(root)
pump(root, 0.9)

h = hwnd_of(root)
im = grab(h)
im.save(os.path.join(OUT, "v24_live_collapsed.png"))

ui.on_make_qr()
pump(root, 0.6)
im = grab(h)
im.save(os.path.join(OUT, "v24_live_expanded.png"))
im.crop((im.width - 200, 0, im.width, 50)).resize((800, 200)).save(
    os.path.join(OUT, "v24_live_expanded_topright.png"))
print("expanded", root.winfo_width(), "img", im.size)

btn = ui.btn_close
print("close btn mapped:", btn.winfo_ismapped(), "x", btn.winfo_x(),
      "y", btn.winfo_y(), "w", btn.winfo_width(),
      "rootx", btn.winfo_rootx() - root.winfo_rootx())

ui._qr_collapse()
pump(root, 0.6)
im = grab(h)
im.crop((im.width - 200, 0, im.width, 50)).resize((800, 200)).save(
    os.path.join(OUT, "v24_live_collapsed_topright.png"))
root.destroy()
print("done")
