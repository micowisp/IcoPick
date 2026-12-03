# -*- coding: utf-8 -*-
"""v24 打包版冒烟：启动计时 / 展开 / 实时生成 / 收起 / 截屏取消 / 展开态关闭按钮。

用法: python tests/smoke_v24_exe.py [exe路径]
"""
import ctypes
import glob
import os
import subprocess
import sys
import time
from ctypes import wintypes

from PIL import ImageGrab

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
_DIST = os.path.join(ROOT, "dist")
_CANDS = sorted(glob.glob(os.path.join(_DIST, "IcoPick-*.exe")))
EXE = sys.argv[1] if len(sys.argv) > 1 else (
    _CANDS[0] if _CANDS else os.path.join(_DIST, "IcoPick.exe"))
with open(EXE, "rb") as _fh:
    assert b"PerMonitorV2" in _fh.read(), "exe 清单缺少 PerMonitorV2（缩放变化会发糊）"

u = ctypes.windll.user32

WIN_W, WIN_H, QR_W, TITLE_H = 540, 340, 860, 36
QR_Y, CHIP_ROW1_Y = 69, 159
COL_X, HALF_W, BTN_GAP = 292, 111, 6
EX_X, EX_PAD, EX_CW = 540, 16, 288
ROW_H, FOLD_W = 34, 72
FOLD_CY = 241 + ROW_H // 2          # 收起在 Logo 行右侧
FOLD_CX = EX_X + EX_PAD + EX_CW - FOLD_W // 2


def click(x, y, right=False):
    u.SetCursorPos(int(x), int(y))
    time.sleep(0.04)
    down, up = (8, 16) if right else (2, 4)
    u.mouse_event(down, 0, 0, 0, 0)
    time.sleep(0.03)
    u.mouse_event(up, 0, 0, 0, 0)
    time.sleep(0.12)


def find_window(timeout=25.0):
    t0 = time.perf_counter()
    while time.perf_counter() - t0 < timeout:
        found = []

        @ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, wintypes.LPARAM)
        def cb(h, _l):
            if u.IsWindowVisible(h):
                n = u.GetWindowTextLengthW(h)
                if n:
                    b = ctypes.create_unicode_buffer(n + 1)
                    u.GetWindowTextW(h, b, n + 1)
                    if b.value.startswith("IcoPick"):
                        found.append(h)
            return True

        u.EnumWindows(cb, 0)
        if found:
            return found[0], time.perf_counter() - t0
        time.sleep(0.02)
    return None, None


def rect(hwnd):
    r = wintypes.RECT()
    u.GetWindowRect(hwnd, ctypes.byref(r))
    return r.left, r.top, r.right, r.bottom


def size(hwnd):
    l, t, r, b = rect(hwnd)
    return r - l, b - t


def wait_size(hwnd, want, timeout=4.0):
    t_end = time.time() + timeout
    while time.time() < t_end:
        if size(hwnd) == want:
            return True
        time.sleep(0.05)
    return False


def grab(hwnd, name, pad=8):
    l, t, r, b = rect(hwnd)
    ImageGrab.grab(bbox=(l - pad, t - pad, r + pad, b + pad),
                   all_screens=True).save(os.path.join(HERE, name))
    print("  saved", name)


def raise_win(hwnd):
    """把被测窗口提到最前，避免桌面其他前台窗口挡住点击。"""
    u.SetWindowPos(hwnd, -1, 0, 0, 0, 0, 0x0001 | 0x0002 | 0x0010)  # HWND_TOPMOST
    u.SetForegroundWindow(hwnd)
    time.sleep(0.15)


def window_at(x, y):
    h = u.WindowFromPoint(wintypes.POINT(int(x), int(y)))
    if not h:
        return 0
    return u.GetAncestor(h, 2) or h      # GA_ROOT


def click_on(hwnd, x, y, right=False, tries=6):
    """确认点击坐标确实位于被测窗口上再点击（防焦点被抢导致点击丢失）。"""
    for _ in range(tries):
        u.SetCursorPos(int(x), int(y))
        time.sleep(0.03)
        if window_at(x, y) == hwnd:
            click(x, y, right=right)
            return True
        raise_win(hwnd)
        time.sleep(0.15)
    return False


def overlays():
    out = []
    sx, sy = u.GetSystemMetrics(76), u.GetSystemMetrics(77)
    sw, sh = u.GetSystemMetrics(78), u.GetSystemMetrics(79)

    @ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, wintypes.LPARAM)
    def cb(h, _l):
        if u.IsWindowVisible(h):
            r = wintypes.RECT()
            u.GetWindowRect(h, ctypes.byref(r))
            if (r.left <= sx and r.top <= sy
                    and r.right >= sx + sw and r.bottom >= sy + sh):
                out.append(h)
        return True

    u.EnumWindows(cb, 0)
    return out


for _img in {os.path.basename(EXE), "IcoPick.exe", "IcoPick-Portable.exe"}:
    subprocess.run(["taskkill", "/IM", _img, "/F"], capture_output=True)
time.sleep(0.5)

t0 = time.perf_counter()
p = subprocess.Popen([EXE, os.path.join(HERE, "demo_full.apk")])
hwnd, dt = find_window()
assert hwnd, "窗口未出现"
print("startup %.0f ms" % (dt * 1000))
time.sleep(1.8)  # 等 APK 载入 + 信息栏出现
raise_win(hwnd)
assert size(hwnd) == (WIN_W, WIN_H), size(hwnd)
grab(hwnd, "v24_exe_1_main.png")

l, t, _, _ = rect(hwnd)

# 截屏识别兜底（当前为 APK，无二维码）→ 遮罩出现 → 右键取消
_before = set(overlays())
new_ov = set()
for _ in range(2):                      # 点击偶发被抢焦点，允许一次重试
    click_on(hwnd, l + COL_X + HALF_W + BTN_GAP + HALF_W // 2, t + QR_Y + 17)
    t_end = time.time() + 2.5
    while time.time() < t_end and not (set(overlays()) - _before):
        time.sleep(0.05)
    new_ov = set(overlays()) - _before
    if new_ov:
        break
assert new_ov, "识别无码图片未出现截屏遮罩"
print("overlay up", len(new_ov))
time.sleep(0.35)
ImageGrab.grab(all_screens=True).save(os.path.join(HERE, "v24_exe_2_overlay.png"))
print("  saved v24_exe_2_overlay.png")
click(960, 540, right=True)
t_end = time.time() + 3
while time.time() < t_end and (set(overlays()) - _before):
    time.sleep(0.05)
assert not (set(overlays()) - _before), "右键未取消截屏遮罩"
ImageGrab.grab(bbox=(l - 8, t - 8, l + WIN_W + 8, t + WIN_H + 8),
               all_screens=True).save(os.path.join(HERE, "v24_exe_3_cancel.png"))
print("  saved v24_exe_3_cancel.png")

def set_clipboard_text(text):
    k32 = ctypes.windll.kernel32
    k32.GlobalAlloc.restype = ctypes.c_void_p
    k32.GlobalAlloc.argtypes = [ctypes.c_uint, ctypes.c_size_t]
    k32.GlobalLock.restype = ctypes.c_void_p
    k32.GlobalLock.argtypes = [ctypes.c_void_p]
    k32.GlobalUnlock.argtypes = [ctypes.c_void_p]
    u.OpenClipboard.argtypes = [ctypes.c_void_p]
    u.SetClipboardData.restype = ctypes.c_void_p
    u.SetClipboardData.argtypes = [ctypes.c_uint, ctypes.c_void_p]
    buf = ctypes.create_unicode_buffer(text)
    size = ctypes.sizeof(buf)
    for _ in range(20):
        if u.OpenClipboard(None):
            break
        time.sleep(0.05)
    else:
        raise RuntimeError("OpenClipboard failed")
    try:
        u.EmptyClipboard()
        h = k32.GlobalAlloc(0x0002, size)
        p = k32.GlobalLock(h)
        ctypes.memmove(p, buf, size)
        k32.GlobalUnlock(h)
        assert u.SetClipboardData(13, h), "SetClipboardData failed"
    finally:
        u.CloseClipboard()


def ctrl_key(vk):
    u.keybd_event(0x11, 0, 0, 0)
    u.keybd_event(vk, 0, 0, 0)
    u.keybd_event(vk, 0, 2, 0)
    u.keybd_event(0x11, 0, 2, 0)
    time.sleep(0.12)


# 展开
ok = False
for _ in range(2):
    raise_win(hwnd)
    l, t, _, _ = rect(hwnd)
    click_on(hwnd, l + COL_X + HALF_W // 2, t + QR_Y + 17)
    if wait_size(hwnd, (QR_W, WIN_H), 2.0):
        ok = True
        break
assert ok, size(hwnd)
grab(hwnd, "v24_exe_4_expanded.png")
print("expanded", size(hwnd))

# 再次点击生成二维码 → 收起；再点一次重新展开
ok = False
for _ in range(2):
    raise_win(hwnd)
    l, t, _, _ = rect(hwnd)
    click_on(hwnd, l + COL_X + HALF_W // 2, t + QR_Y + 17)
    if wait_size(hwnd, (WIN_W, WIN_H), 2.0):
        ok = True
        break
assert ok, "再次点击生成二维码应收起面板"
ok = False
for _ in range(2):
    raise_win(hwnd)
    l, t, _, _ = rect(hwnd)
    click_on(hwnd, l + COL_X + HALF_W // 2, t + QR_Y + 17)
    if wait_size(hwnd, (QR_W, WIN_H), 2.0):
        ok = True
        break
assert ok, "第三次点击应重新展开"
print("toggle collapse/expand ok")
l, t, _, _ = rect(hwnd)  # 展开时可能被屏幕右缘夹紧，刷新坐标
raise_win(hwnd)

# 文本框粘贴即实时生成（无生成按钮，避免输入法干扰用 Ctrl+A/Ctrl+V）
raise_win(hwnd)
set_clipboard_text("IcoPick smoke 123")
click_on(hwnd, l + COL_X + EX_CW // 2, t + CHIP_ROW1_Y + 40)
time.sleep(0.15)
ctrl_key(0x41)   # Ctrl+A
ctrl_key(0x56)   # Ctrl+V
time.sleep(0.8)
assert size(hwnd) == (QR_W, WIN_H), "实时生成后面板不应收起"
grab(hwnd, "v24_exe_5_generated.png")
print("live preview typed, panel kept open")

# 拖拽标题栏：窗口移动但面板保持展开
raise_win(hwnd)
lx0, ty0, _, _ = rect(hwnd)
u.SetCursorPos(lx0 + 150, ty0 + 18)
time.sleep(0.06)
u.mouse_event(2, 0, 0, 0, 0)
time.sleep(0.06)
for dx, dy in ((20, 12), (40, 24), (60, 30)):
    u.SetCursorPos(lx0 + 150 + dx, ty0 + 18 + dy)
    time.sleep(0.04)
u.mouse_event(4, 0, 0, 0, 0)
time.sleep(0.5)
assert size(hwnd) == (QR_W, WIN_H), "拖拽后窗口不应收起"
lx1, ty1, _, _ = rect(hwnd)
assert (lx1, ty1) != (lx0, ty0), "窗口应可拖动"
l, t, _, _ = rect(hwnd)
grab(hwnd, "v24_exe_5b_dragged.png")
print("dragged", (lx1 - lx0, ty1 - ty0), "panel kept open")

# 收起（Logo 行右侧）
ok = False
for _ in range(2):
    raise_win(hwnd)
    l, t, _, _ = rect(hwnd)
    click_on(hwnd, l + FOLD_CX, t + FOLD_CY)
    if wait_size(hwnd, (WIN_W, WIN_H), 2.0):
        ok = True
        break
assert ok, size(hwnd)
grab(hwnd, "v24_exe_6_collapsed.png")
print("collapsed", size(hwnd))

# 展开态点关闭按钮（验证被遮挡修复）
ok = False
for _ in range(2):
    raise_win(hwnd)
    l, t, _, _ = rect(hwnd)
    click_on(hwnd, l + COL_X + HALF_W // 2, t + QR_Y + 17)
    if wait_size(hwnd, (QR_W, WIN_H), 2.0):
        ok = True
        break
assert ok, size(hwnd)
raise_win(hwnd)
l, t, _, _ = rect(hwnd)
click_on(hwnd, l + QR_W - 14 - 14, t + TITLE_H // 2)
try:
    p.wait(timeout=4)
    print("closed via titlebar X while expanded: exit", p.returncode)
except subprocess.TimeoutExpired:
    subprocess.run(["taskkill", "/PID", str(p.pid), "/F"], capture_output=True)
    raise SystemExit("FAIL: 展开态关闭按钮未生效")

print("SMOKE OK")
