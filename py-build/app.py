# -*- coding: utf-8 -*-
"""
app.py  -  图标 / 二维码 提取生成器（v6）

* 固定窗口 540 × 340（按系统 DPI 等比放大），无系统边框、不可缩放、无最大化
* 标题栏四个图标统一使用系统线性图标字体（Segoe Fluent Icons / MDL2 Assets），不再手绘
* 圆角使用 ttk.Scale + 图片元素，拖拽条为圆形
* 上排 生成二维码 / 识别二维码，下排 复制图片 / 保存图片
* 尺寸档位：原始 / 512 / 256 / 192 / 128 / 96 / 64 / 48，包内已有该尺寸则蓝色文字标识
* 右下角常驻显示当前导出尺寸
* 单实例：命名互斥体，重复启动会激活已有窗口并自动退出
* 启动优化：二维码生成 / 识别组件按需加载（import 延迟到首次点击）
"""
from __future__ import annotations

import ctypes
import io
import os
import queue
import re
import shutil
import struct
import sys
import tempfile
import threading
import traceback
import webbrowser
from ctypes import wintypes
from datetime import datetime


def _enable_dpi_awareness() -> None:
    """在任何窗口（含 Tk 加载）之前开启 Per-Monitor V2，缩放变化时不被位图拉伸发糊。"""
    if sys.platform != "win32":
        return
    try:
        fn = ctypes.windll.user32.SetProcessDpiAwarenessContext
        fn.argtypes = [ctypes.c_void_p]
        fn.restype = ctypes.c_bool
        if fn(ctypes.c_void_p(-4)):      # DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
            return
    except Exception:
        pass
    try:
        fn = ctypes.windll.shcore.SetProcessDpiAwareness
        fn.argtypes = [ctypes.c_int]
        fn.restype = ctypes.c_long
        if fn(2) >= 0:                   # PROCESS_PER_MONITOR_DPI_AWARE
            return
    except Exception:
        pass
    try:
        ctypes.windll.user32.SetProcessDPIAware()
    except Exception:
        pass


_enable_dpi_awareness()

import tkinter as tk
from tkinter import colorchooser, filedialog, font as tkfont, messagebox, ttk

from PIL import Image, ImageChops, ImageDraw, ImageTk

# 拖放扩展（tkdnd）延迟到首帧后加载：其 import + 包初始化约 50 ms，不阻塞窗口出现
HAS_DND = False
DND_FILES = DND_TEXT = None
TkinterDnD = None

HAS_QR_MAKE = False        # 首次点击「生成二维码」时才 import qrcode
HAS_QR_SCAN = False        # 首次点击「识别二维码」时才 import zxingcpp

from icon_extract import (APP_FORMATS_TEXT, IMAGE_FORMATS_TEXT,
                         SUPPORTED_TEXT, ExtractError, IconResult,
                         extract_icon)

APP_NAME = "IcoPick"
APP_VERSION = "1.1"
APP_TITLE = f"{APP_NAME} · 图标提取/生成器 · 二维码识别/生成器"
MUTEX_NAME = "Local\\IconExtractor_SingleInstance_v6"


# --------------------------------------------------------------------------- #
# DPI / 像素换算
# --------------------------------------------------------------------------- #
def _detect_scale() -> float:
    if sys.platform != "win32":
        return 1.0
    try:
        dpi = int(ctypes.windll.user32.GetDpiForSystem())
        if 96 <= dpi <= 480:
            return min(2.0, dpi / 96.0)
    except Exception:
        pass
    try:
        dc = ctypes.windll.user32.GetDC(0)
        dpi = ctypes.windll.gdi32.GetDeviceCaps(dc, 88)   # LOGPIXELSX
        ctypes.windll.user32.ReleaseDC(0, dc)
        if dpi and 96 <= dpi <= 480:
            return min(2.0, dpi / 96.0)
    except Exception:
        pass
    return 1.0


try:
    # 允许手动指定缩放（老系统 / 远程桌面 DPI 读错时的兜底）
    SCALE = float(os.environ.get("ICON_EXTRACT_SCALE") or 0) or _detect_scale()
except Exception:
    SCALE = _detect_scale()
SCALE = max(1.0, min(2.0, SCALE))


def px(v) -> int:
    return int(round(v * SCALE))


def fs(pt, bold: bool = False):
    """按 DPI 换算成像素字号（负值 = 像素），保证不同缩放比例下版式一致。"""
    size = -max(7, int(round(pt * 4 / 3.0 * SCALE)))
    return (FONT, size, "bold") if bold else (FONT, size)


# ---------------- 布局（逻辑像素，固定不可缩放） ----------------
WIN_W, WIN_H = px(540), px(340)
TITLE_H = px(36)

PREVIEW_X, PREVIEW_Y, PREVIEW_W, PREVIEW_H = px(16), px(44), px(256), px(256)

# 右列：左右边距收窄到 20，宽度吃满预览框右侧的剩余空间
COL_X = PREVIEW_X + PREVIEW_W + px(20)
COL_W = WIN_W - COL_X - px(20)

CHIP_COLS = 4
CHIP_GAP, CHIP_R = px(8), px(7)
CHIP_W = (COL_W - (CHIP_COLS - 1) * CHIP_GAP) // CHIP_COLS
CHIP_H = px(28)

BTN_H, BTN_R, BTN_GAP = px(34), px(9), px(6)
HALF_W = (COL_W - BTN_GAP) // 2

# 生成二维码内嵌模式：主窗口向右扩展，右列下半区由 ico 档位切换为文本输入
EXT_W = px(320)
QR_W = WIN_W + EXT_W
EX_X = WIN_W
EX_PAD = px(16)
EX_CW = EXT_W - 2 * EX_PAD
QR_FOLD_W, QR_FOLD_GAP = px(72), px(8)

# 右列整体高度，按预览框中线垂直居中
SLIDER_H = px(24)
BLOCK_H = BTN_H * 2 + px(8) + px(14) + CHIP_H * 2 + px(8) + px(12) + px(16) + SLIDER_H
BLOCK_TOP = PREVIEW_Y + (PREVIEW_H - BLOCK_H) // 2

QR_Y = BLOCK_TOP
ACT_Y = QR_Y + BTN_H + px(8)
CHIP_ROW1_Y = ACT_Y + BTN_H + px(14)
CHIP_ROW2_Y = CHIP_ROW1_Y + CHIP_H + px(8)
SLIDER_LABEL_Y = CHIP_ROW2_Y + CHIP_H + px(12)
SLIDER_Y = SLIDER_LABEL_Y + px(16)

# 右侧二维码配置行：与中间配置区（二维码按钮行 → 滑条底边）等高并垂直居中
QR_ROW_Y = tuple(
    QR_Y + int(round((SLIDER_Y + SLIDER_H - QR_Y - BTN_H) * i / 4))
    for i in range(5))

# 底部一行：状态 / 导出尺寸（支持格式清单移入预览框左下角）
STATUS_Y = px(310)

# 标题栏图标按钮
IBTN_W, IBTN_H, IBTN_STEP = px(28), px(26), px(32)
IBTN_RIGHT = px(14)

# ---------------- 配色 ----------------
BG = "#f3f3f3"
LINE = "#d9d9d9"
CARD = "#ffffff"
CARD_HOVER = "#eef4ff"
CARD_LINE_HOVER = "#bcd2ff"
TEXT = "#2a2c30"
MUTED = "#6b7280"
STATUS_FG = "#555b64"
HINT_MAIN = "#5c636d"         # 预览框主提示
HINT_SUB = "#7d848e"          # 预览框次提示
HINT_LIST = "#6b7280"         # 预览框左下角支持格式清单
ACCENT = "#2b6cf0"
ERR = "#d13c30"
ICON_FG = "#000000"

FONT = "Microsoft YaHei UI"
ICON_FONT = "Segoe Fluent Icons"     # 运行时按系统可用字体挑选

# 系统线性图标字形（PUA 码位，MDL2 / Fluent 渲染一致）
G_PIN = "\ue840"        # 置顶（空心图钉，线性）
G_HELP = "\ue9ce"       # 圆圈问号
G_MIN = "\ue921"        # 最小化
G_CLOSE = "\ue8bb"      # 关闭

SIZES = ["原始", "512", "256", "192", "128", "96", "64", "48"]
CHIP_ROWS = (SIZES[:4], SIZES[4:])

IMG_PATTERN = "*.png *.jpg *.jpeg *.webp *.bmp *.tif *.tiff *.jfif *.svg *.svgz"

FILETYPES = [
    ("所有支持的类型",
     f"*.apk *.apks *.xapk *.apkm *.ipa *.exe *.dll *.msi *.ico {IMG_PATTERN}"),
    ("图片 / 矢量图", IMG_PATTERN),
    ("SVG 矢量图", "*.svg *.svgz"),
    ("安卓应用包", "*.apk *.apks *.xapk *.apkm"),
    ("iOS 应用包", "*.ipa"),
    ("Windows 程序 / 库 / 安装包", "*.exe *.dll *.msi"),
    ("图标文件", "*.ico"),
    ("全部文件", "*.*"),
]

URL_RE = re.compile(r"^(https?://|www\.)\S+$", re.I)
CF_UNICODETEXT = 13
NET_MAX_BYTES = 24 * 1024 * 1024
USER_AGENT = ("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 "
              "(KHTML, like Gecko) Chrome/124.0 Safari/537.36 IconExtractor/5")


def resource_path(rel: str) -> str:
    base = getattr(sys, "_MEIPASS", os.path.dirname(os.path.abspath(__file__)))
    p = os.path.join(base, rel)
    if os.path.exists(p):
        return p
    # 源码运行时资源在 assets/；打包后 spec 把文件放到包根目录
    alt = os.path.join(base, "assets", rel)
    if os.path.exists(alt):
        return alt
    # docs/ 位于仓库根目录（py-build 的上一级）
    parent = os.path.join(os.path.dirname(base), rel)
    return parent if os.path.exists(parent) else p


def win_build() -> int:
    try:
        return int(sys.getwindowsversion().build)
    except Exception:
        return 0


# --------------------------------------------------------------------------- #
# 按需加载的重型依赖
# --------------------------------------------------------------------------- #
_qrcode_mod = None
_qrcode_tried = False


def ensure_qr_make():
    global _qrcode_mod, _qrcode_tried, HAS_QR_MAKE
    if not _qrcode_tried:
        _qrcode_tried = True
        try:
            import qrcode

            _qrcode_mod = qrcode
            HAS_QR_MAKE = True
        except Exception:
            _qrcode_mod = None
            HAS_QR_MAKE = False
    return _qrcode_mod


_zxing_mod = None
_zxing_tried = False


def ensure_qr_scan():
    global _zxing_mod, _zxing_tried, HAS_QR_SCAN
    if not _zxing_tried:
        _zxing_tried = True
        try:
            import zxingcpp

            _zxing_mod = zxingcpp
            HAS_QR_SCAN = True
        except Exception:
            _zxing_mod = None
            HAS_QR_SCAN = False
    return _zxing_mod


# --------------------------------------------------------------------------- #
# 单实例控制
# --------------------------------------------------------------------------- #
_MUTEX_HANDLE = None


def acquire_single_instance() -> bool:
    global _MUTEX_HANDLE
    if sys.platform != "win32":
        return True
    try:
        kernel32 = ctypes.windll.kernel32
        kernel32.CreateMutexW.restype = ctypes.c_void_p
        kernel32.CreateMutexW.argtypes = [ctypes.c_void_p, ctypes.c_int,
                                          ctypes.c_wchar_p]
        _MUTEX_HANDLE = kernel32.CreateMutexW(None, 0, MUTEX_NAME)
        return kernel32.GetLastError() != 183          # ERROR_ALREADY_EXISTS
    except Exception:
        return True


def activate_existing_window() -> bool:
    if sys.platform != "win32":
        return False
    try:
        user32 = ctypes.windll.user32
        found = []

        @ctypes.WINFUNCTYPE(ctypes.c_bool, ctypes.c_void_p, ctypes.c_void_p)
        def _cb(hwnd, _lparam):
            n = user32.GetWindowTextLengthW(hwnd)
            if n:
                buf = ctypes.create_unicode_buffer(n + 1)
                user32.GetWindowTextW(hwnd, buf, n + 1)
                if (buf.value.startswith("APK / IPA") or APP_NAME in buf.value
                        or "图标提取" in buf.value):
                    found.append(hwnd)
            return True

        user32.EnumWindows(_cb, None)
        if not found:
            return False
        hwnd = found[0]
        if user32.IsIconic(hwnd):
            user32.ShowWindow(hwnd, 9)      # SW_RESTORE
        else:
            user32.ShowWindow(hwnd, 5)      # SW_SHOW
        user32.SetForegroundWindow(hwnd)
        return True
    except Exception:
        return False


# --------------------------------------------------------------------------- #
# 历史记录 / 临时文件清理（关闭即清空，不跨会话保留任何状态）
# --------------------------------------------------------------------------- #
TOMB_PREFIX = "_MEI_del_"


def _legacy_cfg_path() -> str:
    base = os.environ.get("APPDATA") or os.path.expanduser("~")
    return os.path.join(base, "IconExtract", "config.json")


def _purge_history_files() -> None:
    """删除旧版位置/目录等记忆配置与错误日志。"""
    for path in (_legacy_cfg_path(), LOG_PATH):
        try:
            if os.path.exists(path):
                os.remove(path)
        except Exception:
            pass


def _is_our_mei_dir(path: str) -> bool:
    if os.path.exists(os.path.join(path, "mei.tag")):
        return True
    # 旧版本解包目录无标记文件，按本程序独有的资源组合识别
    return (os.path.exists(os.path.join(path, "app.ico"))
            and (os.path.isdir(os.path.join(path, "tkinterdnd2"))
                 or os.path.exists(os.path.join(path, "app.png"))))


def _clean_stale_temp() -> None:
    """清理异常退出遗留的单文件解包目录（仅删本程序的，跳过当前正在用的）。

    先原子改名成墓碑再删：目录若有文件被占用，改名会失败并原样保留，
    避免删一半把识别标记弄丢后永远清不掉；墓碑下次启动继续删。
    """
    if not getattr(sys, "frozen", False):
        return
    cur = os.path.normcase(getattr(sys, "_MEIPASS", "") or "")
    base = tempfile.gettempdir()
    try:
        names = os.listdir(base)
    except Exception:
        return
    for name in names:
        path = os.path.join(base, name)
        if name.startswith(TOMB_PREFIX):
            shutil.rmtree(path, ignore_errors=True)
            continue
        if not name.startswith("_MEI"):
            continue
        if os.path.normcase(path) == cur or not os.path.isdir(path):
            continue
        if not _is_our_mei_dir(path):
            continue
        tomb = os.path.join(base, TOMB_PREFIX + name[4:])
        try:
            os.rename(path, tomb)
        except OSError:
            continue                     # 仍被占用，下次启动再试
        shutil.rmtree(tomb, ignore_errors=True)


# --------------------------------------------------------------------------- #
# 图片处理
# --------------------------------------------------------------------------- #
def pad_square(img: Image.Image) -> Image.Image:
    w, h = img.size
    if w == h:
        return img
    side = max(w, h)
    canvas = Image.new("RGBA", (side, side), (0, 0, 0, 0))
    canvas.paste(img, ((side - w) // 2, (side - h) // 2))
    return canvas


def fit_within(img: Image.Image, side: int) -> Image.Image:
    w, h = img.size
    if w >= h:
        nw, nh = side, max(1, round(h * side / w))
    else:
        nh, nw = side, max(1, round(w * side / h))
    if (nw, nh) == (w, h):
        return img
    return img.resize((nw, nh), Image.LANCZOS)


def round_corners(img: Image.Image, percent: float) -> Image.Image:
    """圆角：percent 0~50，相对短边的百分比；4 倍超采样保证边缘平滑。"""
    if percent <= 0:
        return img
    w, h = img.size
    r = min(w, h) * float(percent) / 100.0
    if r < 0.5:
        return img
    ss = 4
    mask = Image.new("L", (w * ss, h * ss), 0)
    draw = ImageDraw.Draw(mask)
    draw.rounded_rectangle([0, 0, w * ss - 1, h * ss - 1], radius=r * ss, fill=255)
    mask = mask.resize((w, h), Image.LANCZOS)
    out = img.copy()
    out.putalpha(ImageChops.multiply(img.getchannel("A"), mask))
    return out


# --------------------------------------------------------------------------- #
# 剪贴板（PNG + DIBV5，保留透明通道）
# --------------------------------------------------------------------------- #
def _clip_api():
    user32 = ctypes.windll.user32
    kernel32 = ctypes.windll.kernel32
    kernel32.GlobalAlloc.restype = ctypes.c_void_p
    kernel32.GlobalAlloc.argtypes = [ctypes.c_uint, ctypes.c_size_t]
    kernel32.GlobalLock.restype = ctypes.c_void_p
    kernel32.GlobalLock.argtypes = [ctypes.c_void_p]
    kernel32.GlobalUnlock.argtypes = [ctypes.c_void_p]
    kernel32.GlobalFree.argtypes = [ctypes.c_void_p]
    user32.SetClipboardData.restype = ctypes.c_void_p
    user32.SetClipboardData.argtypes = [ctypes.c_uint, ctypes.c_void_p]
    user32.GetClipboardData.restype = ctypes.c_void_p
    user32.GetClipboardData.argtypes = [ctypes.c_uint]
    return user32, kernel32


def _open_clipboard(user32, kernel32):
    for _ in range(6):
        if user32.OpenClipboard(None):
            return
        kernel32.Sleep(30)
    raise ExtractError("剪贴板被其他程序占用，请稍后再试")


def _png_format(user32) -> int:
    try:
        user32.RegisterClipboardFormatW.restype = ctypes.c_uint
        user32.RegisterClipboardFormatW.argtypes = [ctypes.c_wchar_p]
        return int(user32.RegisterClipboardFormatW("PNG"))
    except Exception:
        return 0


def copy_image_to_clipboard(img: Image.Image) -> bool:
    """同时写入 PNG 与 DIBV5 / DIB：支持 PNG 的程序拿到带 alpha 的 PNG，
    只认位图的程序（Word、微信、画图）拿到 32 位带 alpha 的 DIBV5。"""
    if sys.platform != "win32":
        raise ExtractError("复制到剪贴板仅支持 Windows")
    img = img.convert("RGBA")
    w, h = img.size

    buf = io.BytesIO()
    img.save(buf, format="PNG", optimize=False)
    png = buf.getvalue()

    pixels = img.transpose(Image.FLIP_TOP_BOTTOM).tobytes("raw", "BGRA")
    dibv5 = struct.pack("<IiiHHIIiiII", 124, w, h, 1, 32, 3, w * h * 4, 0, 0, 0, 0)
    dibv5 += struct.pack("<IIII", 0x00FF0000, 0x0000FF00, 0x000000FF, 0xFF000000)
    dibv5 += struct.pack("<I", 0x73524742)          # sRGB
    dibv5 += b"\x00" * 48
    dibv5 += pixels

    dib = struct.pack("<IiiHHIIiiII", 40, w, h, 1, 32, 0, w * h * 4, 0, 0, 0, 0) + pixels

    user32, kernel32 = _clip_api()
    GMEM_MOVEABLE = 0x0002
    CF_DIB, CF_DIBV5, CF_PNG = 8, 17, _png_format(user32)

    items = []
    if CF_PNG:
        items.append((CF_PNG, png))
    items.append((CF_DIBV5, dibv5))
    items.append((CF_DIB, dib))

    _open_clipboard(user32, kernel32)
    try:
        user32.EmptyClipboard()
        for fmt, payload in items:
            handle = kernel32.GlobalAlloc(GMEM_MOVEABLE, len(payload))
            if not handle:
                continue
            ptr = kernel32.GlobalLock(handle)
            ctypes.memmove(ptr, payload, len(payload))
            kernel32.GlobalUnlock(handle)
            if not user32.SetClipboardData(fmt, handle):
                kernel32.GlobalFree(handle)
    finally:
        user32.CloseClipboard()
    return True


def copy_text_to_clipboard(text: str) -> bool:
    if sys.platform != "win32":
        return False
    user32, kernel32 = _clip_api()
    payload = text.encode("utf-16-le") + b"\x00\x00"
    GMEM_MOVEABLE = 0x0002
    _open_clipboard(user32, kernel32)
    try:
        user32.EmptyClipboard()
        handle = kernel32.GlobalAlloc(GMEM_MOVEABLE, len(payload))
        if not handle:
            return False
        ptr = kernel32.GlobalLock(handle)
        ctypes.memmove(ptr, payload, len(payload))
        kernel32.GlobalUnlock(handle)
        if not user32.SetClipboardData(CF_UNICODETEXT, handle):
            kernel32.GlobalFree(handle)
            return False
    finally:
        user32.CloseClipboard()
    return True


def read_clipboard_text() -> str:
    """Win32 直读，避免 tk clipboard_get 等待属主卡住界面。"""
    if sys.platform != "win32":
        return ""
    try:
        user32, kernel32 = _clip_api()
        if not user32.IsClipboardFormatAvailable(CF_UNICODETEXT):
            return ""
        _open_clipboard(user32, kernel32)
        try:
            handle = user32.GetClipboardData(CF_UNICODETEXT)
            if not handle:
                return ""
            ptr = kernel32.GlobalLock(handle)
            if not ptr:
                return ""
            try:
                return ctypes.wstring_at(ptr)
            finally:
                kernel32.GlobalUnlock(handle)
        finally:
            user32.CloseClipboard()
    except Exception:
        return ""


# --------------------------------------------------------------------------- #
# 二维码
# --------------------------------------------------------------------------- #
QR_ECC_KEYS = ("L", "M", "Q", "H")
QR_ECC_LABELS = (("L", "L (7%)"), ("M", "M (15%)"),
                 ("Q", "Q (25%)"), ("H", "H (30%)"))
QR_SIZE_MIN, QR_SIZE_MAX = 50, 500
QR_BORDER_MIN, QR_BORDER_MAX = 0, 20
QR_BORDER_DEFAULT = 0           # 静区留白，单位：像素

# zxingcpp 的码制枚举名归一化，便于状态栏展示
_FMT_NAMES = {
    "QRCODE": "QR Code", "QR_CODE": "QR Code", "EAN13": "EAN-13",
    "EAN_13": "EAN-13", "CODE128": "Code128", "CODE_128": "Code128",
    "DATAMATRIX": "DataMatrix", "DATA_MATRIX": "DataMatrix",
    "PDF417": "PDF417", "PDF_417": "PDF417", "AZTEC": "Aztec",
    "CODE39": "Code 39", "CODE93": "Code 93", "ITF": "ITF",
    "CODABAR": "Codabar", "UPCA": "UPC-A", "UPCE": "UPC-E",
    "MAXICODE": "MaxiCode", "RSS14": "RSS-14",
}


def _qr_matrix(text: str, ecc: str = "M", border: int = 0):
    qrcode = ensure_qr_make()
    if qrcode is None:
        raise ExtractError("二维码生成组件未加载")
    const = {"L": qrcode.constants.ERROR_CORRECT_L,
             "M": qrcode.constants.ERROR_CORRECT_M,
             "Q": qrcode.constants.ERROR_CORRECT_Q,
             "H": qrcode.constants.ERROR_CORRECT_H}.get(
                 str(ecc).upper(), qrcode.constants.ERROR_CORRECT_M)
    qr = qrcode.QRCode(error_correction=const, box_size=1, border=border)
    qr.add_data(text)
    qr.make(fit=True)
    return qr.get_matrix(), border


def _qr_bg(bg: str, transparent: bool):
    bg = (bg or "#ffffff").strip()
    if not re.fullmatch(r"#[0-9a-fA-F]{6}", bg):
        bg = "#ffffff"
    r, g, b = int(bg[1:3], 16), int(bg[3:5], 16), int(bg[5:7], 16)
    return bg, (r, g, b, 0 if transparent else 255)


def _apply_qr_logo(im: Image.Image, logo: Image.Image) -> Image.Image:
    """中心 logo：白底圆角垫 + 等比缩放，并在 logo 与二维码模块间留出空白。"""
    side = im.width
    ls = max(16, int(side * 0.18))          # 主体略缩小，为留白腾空间
    lg = logo.convert("RGBA")
    lg.thumbnail((ls, ls), Image.LANCZOS)
    pad = max(6, int(side * 0.045))         # 白色空白间距（logo ↔ 二维码主体）
    cx, cy = side // 2, side // 2
    x0, y0 = cx - lg.width // 2, cy - lg.height // 2
    overlay = Image.new("RGBA", im.size, (0, 0, 0, 0))
    ImageDraw.Draw(overlay).rounded_rectangle(
        [x0 - pad, y0 - pad, x0 + lg.width + pad, y0 + lg.height + pad],
        radius=max(4, pad), fill=(255, 255, 255, 255))
    im.alpha_composite(overlay)
    im.alpha_composite(lg, dest=(x0, y0))
    return im


def _qr_geometry(n: int, target: int, border: int):
    """像素边距 → 模块网格：边距始终从导出尺寸内部精确扣除，内容矩阵不受影响。"""
    target = max(QR_SIZE_MIN, min(QR_SIZE_MAX, int(target)))
    border = max(0, min(int(border), (target - 1) // 2))
    step = (target - border * 2) / float(n)
    return target, border, step, border


def make_qr_image(text: str, target: int = 500, border: int = QR_BORDER_DEFAULT,
                  ecc: str = "M", transparent: bool = False,
                  bg: str = "#ffffff", logo: Image.Image = None) -> Image.Image:
    """生成 RGBA 二维码；尺寸 / 边距均为像素，支持纠错等级、透明、背景色、中心 logo。"""
    matrix, _ = _qr_matrix(text, ecc, 0)
    n = len(matrix)
    target, _border, step, off = _qr_geometry(n, target, border)
    _bg_hex, bgc = _qr_bg(bg, transparent)
    # 模块不足 1 px（小尺寸 + 大留白）时超采样后缩小，避免模块塌缩丢失内容
    ss = 1 if step >= 1.0 else max(1, min(8, int(1.0 / step) + 1))
    side = target * ss
    im = Image.new("RGBA", (side, side), bgc)
    draw = ImageDraw.Draw(im)
    fgc = (0, 0, 0, 255)
    off_s, step_s = off * ss, step * ss

    def edge(i):
        return off_s + int(round(i * step_s))

    for y, row in enumerate(matrix):
        y0p, y1p = edge(y), edge(y + 1)
        x = 0
        while x < n:
            if row[x]:
                x2 = x
                while x2 < n and row[x2]:
                    x2 += 1
                draw.rectangle([edge(x), y0p,
                                max(edge(x), edge(x2) - 1), max(y0p, y1p - 1)],
                               fill=fgc)
                x = x2
            else:
                x += 1
    if ss > 1:
        im = im.resize((target, target), Image.LANCZOS)
    if logo is not None:
        im = _apply_qr_logo(im, logo)
    return im


def make_qr_svg(text: str, target: int = 500, border: int = QR_BORDER_DEFAULT,
                ecc: str = "M", transparent: bool = False, bg: str = "#ffffff",
                logo_png: bytes = None) -> str:
    """同参数的矢量导出；viewBox 使用像素坐标，边距 / logo 比例与位图一致。"""
    matrix, _ = _qr_matrix(text, ecc, 0)
    n = len(matrix)
    target, _border, step, off = _qr_geometry(n, target, border)
    bg_hex, _bgc = _qr_bg(bg, transparent)
    parts = [f'<svg xmlns="http://www.w3.org/2000/svg" '
             f'xmlns:xlink="http://www.w3.org/1999/xlink" '
             f'width="{target}" height="{target}" viewBox="0 0 {target} {target}" '
             f'shape-rendering="crispEdges">']
    if not transparent:
        parts.append(f'<rect width="{target}" height="{target}" fill="{bg_hex}"/>')
    for y, row in enumerate(matrix):
        x = 0
        while x < n:
            if row[x]:
                x2 = x
                while x2 < n and row[x2]:
                    x2 += 1
                parts.append(f'<rect x="{off + x * step:.3f}" '
                             f'y="{off + y * step:.3f}" '
                             f'width="{(x2 - x) * step:.3f}" '
                             f'height="{step:.3f}" fill="#000000"/>')
                x = x2
            else:
                x += 1
    if logo_png:
        import base64

        b64 = base64.b64encode(logo_png).decode("ascii")
        ls, pad, c = target * 0.18, target * 0.045, target / 2.0
        parts.append(f'<rect x="{c - ls / 2 - pad:.3f}" y="{c - ls / 2 - pad:.3f}" '
                     f'width="{ls + pad * 2:.3f}" height="{ls + pad * 2:.3f}" '
                     f'rx="{pad:.3f}" fill="#ffffff"/>')
        parts.append(f'<image x="{c - ls / 2:.3f}" y="{c - ls / 2:.3f}" '
                     f'width="{ls:.3f}" height="{ls:.3f}" '
                     f'xlink:href="data:image/png;base64,{b64}"/>')
    parts.append("</svg>")
    return "".join(parts)


def _norm_fmt(raw) -> str:
    s = str(raw or "码").upper().replace("BARCODEFORMAT.", "")
    key = s.replace("-", "").replace("_", "").replace(" ", "")
    for k, v in _FMT_NAMES.items():
        if k.replace("-", "").replace("_", "") == key:
            return v
    return str(raw or "码")


def decode_barcodes(img: Image.Image):
    """识别图片中的码并返回 [(text, format)]。

    zxingcpp.read_barcodes 会返回全部 1D+2D 格式；应用层再过滤为二维码。
    """
    zxingcpp = ensure_qr_scan()
    if zxingcpp is None:
        raise ExtractError("二维码识别组件未加载")
    out = []
    for res in zxingcpp.read_barcodes(img.convert("RGB")) or ():
        text = getattr(res, "text", None)
        if not text:
            continue
        fmt = getattr(res, "format", None)
        name = getattr(fmt, "name", None) or str(fmt or "码")
        out.append((text, _norm_fmt(name)))
    return out


def decode_qr_text(img: Image.Image):
    """兼容旧调用：返回第一个识别结果文本。"""
    for text, _fmt in decode_barcodes(img):
        return text
    return None


# --------------------------------------------------------------------------- #
# 网络图片
# --------------------------------------------------------------------------- #
def fetch_image_bytes(url: str, timeout: int = 15) -> bytes:
    """系统 WinHTTP 下载图片：走 schannel，无需随包携带 OpenSSL，减小体积。"""
    from urllib.parse import urlsplit

    if "://" not in url:
        url = "http://" + url
    try:
        parts = urlsplit(url)
        scheme = (parts.scheme or "http").lower()
        host = parts.hostname or ""
        port = parts.port or (443 if scheme == "https" else 80)
        target = (parts.path or "/") + (("?" + parts.query) if parts.query else "")
    except Exception as exc:
        raise ExtractError(f"下载失败：{exc}") from exc
    if scheme not in ("http", "https") or not host:
        raise ExtractError("下载失败：仅支持 http / https 图片地址")

    winhttp = ctypes.WinDLL("winhttp", use_last_error=True)
    H = ctypes.c_void_p
    winhttp.WinHttpOpen.argtypes = [wintypes.LPCWSTR, wintypes.DWORD,
                                    wintypes.LPCWSTR, wintypes.LPCWSTR,
                                    wintypes.DWORD]
    winhttp.WinHttpOpen.restype = H
    winhttp.WinHttpConnect.argtypes = [H, wintypes.LPCWSTR, wintypes.WORD,
                                       wintypes.DWORD]
    winhttp.WinHttpConnect.restype = H
    winhttp.WinHttpOpenRequest.argtypes = [H, wintypes.LPCWSTR, wintypes.LPCWSTR,
                                           wintypes.LPCWSTR, wintypes.LPCWSTR,
                                           ctypes.c_void_p, wintypes.DWORD]
    winhttp.WinHttpOpenRequest.restype = H
    winhttp.WinHttpSetTimeouts.argtypes = [H, ctypes.c_int, ctypes.c_int,
                                           ctypes.c_int, ctypes.c_int]
    winhttp.WinHttpSetTimeouts.restype = wintypes.BOOL
    winhttp.WinHttpSetOption.argtypes = [H, wintypes.DWORD, ctypes.c_void_p,
                                         wintypes.DWORD]
    winhttp.WinHttpSetOption.restype = wintypes.BOOL
    winhttp.WinHttpAddRequestHeaders.argtypes = [H, wintypes.LPCWSTR,
                                                 wintypes.DWORD, wintypes.DWORD]
    winhttp.WinHttpAddRequestHeaders.restype = wintypes.BOOL
    winhttp.WinHttpSendRequest.argtypes = [H, wintypes.LPCWSTR, wintypes.DWORD,
                                           ctypes.c_void_p, wintypes.DWORD,
                                           wintypes.DWORD, ctypes.c_void_p]
    winhttp.WinHttpSendRequest.restype = wintypes.BOOL
    winhttp.WinHttpReceiveResponse.argtypes = [H, ctypes.c_void_p]
    winhttp.WinHttpReceiveResponse.restype = wintypes.BOOL
    winhttp.WinHttpQueryHeaders.argtypes = [H, wintypes.DWORD, wintypes.LPCWSTR,
                                            ctypes.c_void_p,
                                            ctypes.POINTER(wintypes.DWORD),
                                            ctypes.c_void_p]
    winhttp.WinHttpQueryHeaders.restype = wintypes.BOOL
    winhttp.WinHttpQueryDataAvailable.argtypes = [H,
                                                  ctypes.POINTER(wintypes.DWORD)]
    winhttp.WinHttpQueryDataAvailable.restype = wintypes.BOOL
    winhttp.WinHttpReadData.argtypes = [H, ctypes.c_void_p, wintypes.DWORD,
                                        ctypes.POINTER(wintypes.DWORD)]
    winhttp.WinHttpReadData.restype = wintypes.BOOL
    winhttp.WinHttpCloseHandle.argtypes = [H]
    winhttp.WinHttpCloseHandle.restype = wintypes.BOOL

    errors = {12002: "请求超时", 12006: "网络不可用", 12007: "域名无法解析",
              12029: "无法连接服务器", 12175: "证书校验或 SSL 失败"}

    def _net_error():
        err = ctypes.get_last_error()
        raise ExtractError("下载失败：" + errors.get(err, f"网络错误 {err}"))

    ms = max(1, int(timeout)) * 1000
    session = winhttp.WinHttpOpen(USER_AGENT, 4, None, None, 0)   # 自动代理（Win8.1+）
    if not session:
        session = winhttp.WinHttpOpen(USER_AGENT, 0, None, None, 0)
    if not session:
        _net_error()
    conn = req = None
    try:
        winhttp.WinHttpSetTimeouts(session, ms, ms, ms, ms)
        conn = winhttp.WinHttpConnect(session, host, port, 0)
        if not conn:
            _net_error()
        flags = 0x00800000 if scheme == "https" else 0    # WINHTTP_FLAG_SECURE
        req = winhttp.WinHttpOpenRequest(conn, "GET", target, None, None, None, flags)
        if not req:
            _net_error()
        policy = wintypes.DWORD(2)      # WINHTTP_OPTION_REDIRECT_POLICY_ALWAYS
        winhttp.WinHttpSetOption(req, 110, ctypes.byref(policy),
                                 ctypes.sizeof(policy))
        winhttp.WinHttpAddRequestHeaders(
            req, "Accept: image/*,*/*;q=0.8\r\n", -1, 0x20000000)   # ADD
        if not winhttp.WinHttpSendRequest(req, None, 0, None, 0, 0, None):
            _net_error()
        if not winhttp.WinHttpReceiveResponse(req, None):
            _net_error()
        status = wintypes.DWORD()
        size = wintypes.DWORD(ctypes.sizeof(status))
        if not winhttp.WinHttpQueryHeaders(
                req, 19 | 0x20000000, None, ctypes.byref(status),
                ctypes.byref(size), None):          # STATUS_CODE | FLAG_NUMBER
            _net_error()
        if status.value != 200:
            raise ExtractError(f"下载失败：HTTP {status.value}")
        chunks = []
        total = 0
        while True:
            avail = wintypes.DWORD()
            if not winhttp.WinHttpQueryDataAvailable(req, ctypes.byref(avail)):
                _net_error()
            if not avail.value:
                break
            want = min(avail.value, 1 << 20)
            buf = ctypes.create_string_buffer(want)
            got = wintypes.DWORD()
            if not winhttp.WinHttpReadData(req, buf, want, ctypes.byref(got)):
                _net_error()
            if not got.value:
                break
            total += got.value
            if total > NET_MAX_BYTES:
                raise ExtractError("网络图片超过 24 MB")
            chunks.append(buf.raw[:got.value])
        return b"".join(chunks)
    finally:
        for handle in (req, conn, session):
            if handle:
                try:
                    winhttp.WinHttpCloseHandle(handle)
                except Exception:
                    pass


def url_stem(url: str) -> str:
    try:
        tail = url.split("?")[0].split("#")[0].rstrip("/").rsplit("/", 1)[-1]
        name = os.path.splitext(tail)[0]
        return name or "image"
    except Exception:
        return "image"


# --------------------------------------------------------------------------- #
# 圆角图形 / 图标绘制
# --------------------------------------------------------------------------- #
def round_pts(x1, y1, x2, y2, r):
    return [x1 + r, y1, x2 - r, y1, x2, y1, x2, y1 + r,
            x2, y2 - r, x2, y2, x2 - r, y2, x1 + r, y2,
            x1, y2, x1, y2 - r, x1, y1 + r, x1, y1]


def paint_pin(c, cx, cy, color, active):
    """细线图钉：置顶时仅在针体内部填一小块实心，保持与最小化/关闭同一线宽。"""
    top = cy - px(6)
    bot = cy + px(1.2)
    c.create_line(cx - px(4.6), top, cx + px(4.6), top, fill=color,
                  width=max(2, px(1.8)), capstyle="round")
    body = [cx - px(3.4), top + px(1), cx + px(3.4), top + px(1),
            cx + px(1.8), bot, cx - px(1.8), bot]
    c.create_polygon(body, fill=color if active else "", outline=color,
                     width=max(1, px(1.2)))
    c.create_line(cx, bot, cx, cy + px(6), fill=color,
                  width=max(1, px(1.3)), capstyle="round")


def paint_min(c, cx, cy, color, active=False):
    c.create_line(cx - px(5), cy, cx + px(5), cy, fill=color,
                  width=max(2, px(1.6)), capstyle="round")


def paint_close(c, cx, cy, color, active=False):
    d = px(4.6)
    w = max(2, px(1.6))
    c.create_line(cx - d, cy - d, cx + d, cy + d, fill=color, width=w, capstyle="round")
    c.create_line(cx - d, cy + d, cx + d, cy - d, fill=color, width=w, capstyle="round")


def paint_help(c, cx, cy, color, active=False):
    r = px(6)
    c.create_oval(cx - r, cy - r, cx + r, cy + r, outline=color, width=max(1, px(1.3)))
    c.create_text(cx, cy, text="?", fill=color, font=(FONT, -max(8, px(9))))


class RoundButton(tk.Canvas):
    """圆角按钮：白底细边，悬停浅蓝；chip 模式带选中态与蓝色字体标识。"""

    def __init__(self, master, text, command, w, h, radius=9,
                 font_size=9, bg=BG, chip=False, primary=False,
                 ellipsis=False):
        super().__init__(master, width=w, height=h, bg=bg,
                         highlightthickness=0, bd=0, cursor="hand2", takefocus=0)
        self._bw, self._bh = w, h
        self._r = radius
        self._text = text
        self._cmd = command
        self._font = fs(font_size)
        self._chip = chip
        self._primary = primary
        self._ellipsis = ellipsis
        self._enabled = True
        self._selected = False
        self._hover = False
        self._pressed = False
        self._accent = False
        self.bind("<Enter>", self._on_enter)
        self.bind("<Leave>", self._on_leave)
        self.bind("<Button-1>", self._on_press)
        self.bind("<ButtonRelease-1>", self._on_release)
        self._render()

    def set_primary(self, flag: bool):
        """激活态（蓝底白字）：生成二维码面板展开 / 截屏识别进行中。"""
        flag = bool(flag)
        if flag == self._primary:
            return
        self._primary = flag
        self._render()

    def set_enabled(self, flag: bool):
        if self._enabled == bool(flag):
            return
        self._enabled = bool(flag)
        self.configure(cursor="hand2" if flag else "arrow")
        self._render()

    def set_selected(self, flag: bool):
        if self._selected == bool(flag):
            return
        self._selected = bool(flag)
        self._render()

    def set_accent(self, flag: bool):
        """chip 用：包内存在该尺寸的原生位图时文字转蓝。"""
        if self._accent == bool(flag):
            return
        self._accent = bool(flag)
        self._render()

    def set_text(self, text: str):
        if self._text == text:
            return
        self._text = text
        self._render()

    def set_width(self, w: int):
        if self._bw == int(w):
            return
        self._bw = int(w)
        self.configure(width=self._bw)
        self._render()

    def _display_text(self) -> str:
        """ellipsis 模式下按可用宽度截断，文件名过长也不出框。"""
        text = self._text
        if not self._ellipsis:
            return text
        f = tkfont.Font(font=self._font)
        limit = max(px(24), self._bw - px(18))
        if f.measure(text) <= limit:
            return text
        tail = "…"
        lo, hi = 0, len(text)
        while lo < hi:
            mid = (lo + hi + 1) // 2
            if f.measure(text[:mid].rstrip() + tail) <= limit:
                lo = mid
            else:
                hi = mid - 1
        return text[:lo].rstrip() + tail

    @property
    def selected(self) -> bool:
        return self._selected

    def _on_enter(self, _e):
        if not self._enabled:
            return
        self._hover = True
        self._render()

    def _on_leave(self, _e):
        self._hover = False
        self._pressed = False
        self._render()

    def _on_press(self, _e):
        if not self._enabled:
            return
        self._pressed = True
        self._render()

    def _on_release(self, e):
        if not self._enabled:
            return
        self._pressed = False
        self._render()
        if 0 <= e.x <= self._bw and 0 <= e.y <= self._bh and self._cmd:
            self._cmd()

    def _render(self):
        self.delete("all")
        if not self._enabled:
            fill, outline, fg = "#f4f4f4", "#e6e6e6", "#b9bec6"
        elif self._primary:
            if self._pressed:
                fill = outline = "#1f57c9"
            elif self._hover:
                fill = outline = "#1c5fe0"
            else:
                fill = outline = ACCENT
            fg = "#ffffff"
        elif self._chip and self._selected:
            fill, outline, fg = ACCENT, ACCENT, "#ffffff"
        elif self._pressed:
            fill, outline, fg = "#e6eeff", ACCENT, ACCENT
        elif self._hover:
            fill, outline = CARD_HOVER, CARD_LINE_HOVER
            fg = ACCENT if (self._chip or self._accent) else TEXT
        else:
            fill, outline = CARD, LINE
            fg = ACCENT if self._accent else TEXT
        self.create_polygon(round_pts(1, 1, self._bw - 1, self._bh - 1, self._r),
                            smooth=True, splinesteps=30,
                            fill=fill, outline=outline, width=1)
        dy = 1 if self._pressed else 0
        self.create_text(self._bw / 2, self._bh / 2 + dy,
                         text=self._display_text(),
                         fill=fg, font=self._font)


# --------------------------------------------------------------------------- #
# 弹窗通用控件：与主界面右侧操作区同款圆角矩形边框（白底细边、BTN_R 圆角）
# --------------------------------------------------------------------------- #
class RoundBox(tk.Frame):
    """圆角矩形边框容器。背景 Canvas 先创建，子控件后创建即位于绘制层之上。"""

    def __init__(self, master, radius=BTN_R, fill=CARD, outline=LINE, bg=BG):
        super().__init__(master, bg=bg, bd=0, highlightthickness=0)
        self._r, self._fill, self._outline = radius, fill, outline
        self._enabled = True
        self._cv = tk.Canvas(self, bg=bg, bd=0, highlightthickness=0,
                             takefocus=0)
        self._cv.place(x=0, y=0, relwidth=1, relheight=1)
        self.bind("<Configure>", lambda e: self._paint())
        self._paint_retries = 0
        # Configure 可能在几何生效前触发，补一次 idle 绘制确保圆角框不丢失
        self.after_idle(self._paint)

    def _paint(self):
        w, h = self.winfo_width(), self.winfo_height()
        if w < 4 or h < 4:
            if self._paint_retries < 20:
                self._paint_retries += 1
                try:
                    self.after(40, self._paint)
                except Exception:
                    pass
            return
        self._paint_retries = 0
        c = self._cv
        c.delete("all")
        c.create_polygon(round_pts(1, 1, w - 1, h - 1, self._r),
                         smooth=True, splinesteps=30,
                         fill=self._fill, outline=self._outline, width=1)

    def set_enabled(self, flag: bool):
        flag = bool(flag)
        if flag == self._enabled:
            return
        self._enabled = flag
        self._fill = CARD if flag else "#f4f4f4"
        self._outline = LINE if flag else "#e6e6e6"
        self._paint()

    def set_outline(self, color):
        self._outline = color
        self._paint()


class RoundToggle(tk.Canvas):
    """药丸形开关：轨道 + 圆形滑块，点击即切换（替代勾选框）。"""

    def __init__(self, master, variable=None, command=None,
                 w=px(46), h=px(24), bg=CARD):
        super().__init__(master, width=w, height=h, bg=bg, bd=0,
                         highlightthickness=0, cursor="hand2", takefocus=0)
        self._tw, self._th = w, h
        self._var = variable or tk.BooleanVar(value=False)
        self._cmd = command
        self._enabled = True
        self.bind("<Button-1>", self._toggle)
        self._render()

    def get(self):
        return bool(self._var.get())

    def set(self, value):
        self._var.set(bool(value))
        self._render()

    def set_enabled(self, flag: bool):
        self._enabled = bool(flag)
        self.configure(cursor="hand2" if flag else "arrow")
        self._render()

    def _toggle(self, _e=None):
        if not self._enabled:
            return "break"
        self._var.set(not bool(self._var.get()))
        self._render()
        if callable(self._cmd):
            self._cmd()
        return "break"

    def _render(self):
        self.delete("all")
        w, h = self._tw, self._th
        on = bool(self._var.get())
        track = ((ACCENT if on else "#d5d7db")
                 if self._enabled else "#e6e6e6")
        self.create_polygon(round_pts(1, 1, w - 1, h - 1, (h - 2) // 2),
                            smooth=True, splinesteps=24, fill=track, outline="")
        r = h - px(8)
        cx = (w - px(4) - r // 2) if on else (px(4) + r // 2)
        cy = h // 2
        self.create_oval(cx - r // 2, cy - r // 2, cx + r // 2, cy + r // 2,
                         fill="#ffffff", outline="")


# ---- 圆角滑块：主界面与生成弹窗共用同一套 ttk 元素与图片引用 --------------- #
_SLIDER_STYLE = "Round.Horizontal.TScale"
_SLIDER_IMGS = {}
_SLIDER_READY = False


def ensure_round_slider_style():
    global _SLIDER_READY
    style = ttk.Style()
    try:
        style.theme_use("vista")
    except Exception:
        pass
    if _SLIDER_READY:
        return
    tw, th = px(40), px(8)
    # Pillow 9.5 的 rounded_rectangle 在近半高圆角时会算出倒置矩形，
    # 4 倍超采样后缩小，既避开该问题也让 8px 高的凹槽边缘更平滑
    ss = 4
    trough = Image.new("RGBA", (tw * ss, th * ss), (0, 0, 0, 0))
    ImageDraw.Draw(trough).rounded_rectangle(
        [0, ss, tw * ss - 1, th * ss - 1 - ss],
        radius=max(1, (th - 3) // 2) * ss, fill="#d5d7db")
    trough = trough.resize((tw, th), Image.LANCZOS)

    def thumb(fill):
        d = px(16)
        im = Image.new("RGBA", (d, d), (0, 0, 0, 0))
        dr = ImageDraw.Draw(im)
        ring = max(2, px(2))
        dr.ellipse([0, 0, d - 1, d - 1], fill=BG)
        dr.ellipse([ring, ring, d - 1 - ring, d - 1 - ring], fill=fill)
        return im

    _SLIDER_IMGS.update({
        "trough": ImageTk.PhotoImage(trough),
        "thumb": ImageTk.PhotoImage(thumb(ACCENT)),
        "thumb_act": ImageTk.PhotoImage(thumb("#1f57c9")),
        "dis": ImageTk.PhotoImage(thumb("#c8ccd2")),
    })
    try:
        style.element_create("RoundTrough.trough", "image",
                             _SLIDER_IMGS["trough"],
                             border=(px(4), px(4)), sticky="ew")
        style.element_create("RoundThumb.slider", "image",
                             _SLIDER_IMGS["thumb"],
                             ("active", _SLIDER_IMGS["thumb_act"]),
                             ("pressed", _SLIDER_IMGS["thumb_act"]),
                             ("disabled", _SLIDER_IMGS["dis"]), sticky="")
        style.layout(_SLIDER_STYLE, [
            ("RoundTrough.trough", {"sticky": "ew", "children": [
                ("RoundThumb.slider", {"side": "left", "sticky": ""})]})])
        style.configure(_SLIDER_STYLE, background=BG)
    except Exception:
        _write_log(traceback.format_exc())
    _SLIDER_READY = True


def make_round_slider(master, lo, hi, variable, command, length):
    ensure_round_slider_style()
    return ttk.Scale(master, from_=lo, to=hi, orient="horizontal",
                     variable=variable, command=command,
                     style=_SLIDER_STYLE, length=length)


class IconButton(tk.Canvas):
    """标题栏图标按钮：26×26，统一使用系统线性图标字体，悬停浅灰底（关闭为浅红底）。"""

    GLYPH_PX = 19          # 字形像素尺寸，视觉尺寸约 13~14px，与系统标题栏接近

    def __init__(self, master, command=None, glyph=None, painter=None,
                 w=IBTN_W, h=IBTN_H, danger=False, glyph_px=None, dy=0,
                 active_fg=None):
        super().__init__(master, width=w, height=h, bg=BG,
                         highlightthickness=0, bd=0, cursor="hand2", takefocus=0)
        self._bw, self._bh = w, h
        self._cmd = command
        self._glyph = glyph
        self._painter = painter          # 仅在系统没有图标字体时兜底
        self._danger = danger
        self._active_fg = active_fg      # 开启态颜色（置顶按钮用强调色）
        self._dy = dy
        size = int(round((glyph_px or self.GLYPH_PX) * SCALE))
        self._font = (ICON_FONT, -max(9, size))
        self._hover = False
        self._active = False
        self.bind("<Enter>", self._on_enter)
        self.bind("<Leave>", self._on_leave)
        self.bind("<Button-1>", self._on_click)
        self._render()

    def _on_enter(self, _e):
        self._hover = True
        self._render()

    def _on_leave(self, _e):
        self._hover = False
        self._render()

    def _on_click(self, _e):
        if self._cmd:
            self._cmd()

    def set_active(self, flag: bool):
        if self._active == bool(flag):
            return
        self._active = bool(flag)
        self._render()

    def set_glyph(self, glyph: str):
        if self._glyph == glyph:
            return
        self._glyph = glyph
        self._render()

    def _render(self):
        self.delete("all")
        fg = ICON_FG
        if self._active and self._active_fg:
            fg = self._active_fg
        if self._hover:
            bg = "#f4d3d0" if self._danger else "#e6e6e6"
            if self._danger:
                fg = "#c0392b"
            r = px(4)
            self.create_polygon(round_pts(0, 0, self._bw - 1, self._bh - 1, r),
                                smooth=True, splinesteps=20, fill=bg, outline=bg)
        cx, cy = self._bw / 2.0, self._bh / 2.0 + self._dy
        if self._glyph:
            self.create_text(cx, cy, text=self._glyph, fill=fg, font=self._font)
        elif self._painter is not None:
            self._painter(self, self._bw / 2.0, self._bh / 2.0, fg, self._active)


# --------------------------------------------------------------------------- #
# 通知卡（5 秒后淡出）
# --------------------------------------------------------------------------- #
class Toast:
    _live = None
    LIFETIME = 5000

    def __init__(self, master, title, body, warn=False):
        try:
            if Toast._live is not None:
                Toast._live.close()
        except Exception:
            pass
        Toast._live = self

        self.master = master
        self._jobs = []
        self._conf_id = None
        self.win = tk.Toplevel(master)
        self.win.overrideredirect(True)
        self.win.configure(bg="#c8ccd3")
        try:
            self.win.attributes("-topmost", True)
        except Exception:
            pass

        inner = tk.Frame(self.win, bg=CARD)
        inner.place(x=1, y=1, relwidth=1, relheight=1, width=-2, height=-2)

        head = tk.Label(inner, text=title, bg=CARD, fg=ERR if warn else ACCENT,
                        font=fs(9, bold=True), anchor="w", justify="left")
        head.pack(fill="x", padx=px(12), pady=(px(9), px(2)))

        shown = body if len(body) <= 300 else body[:297] + "…"
        text = tk.Label(inner, text=shown, bg=CARD, fg=TEXT, font=fs(9),
                        anchor="w", justify="left", wraplength=px(262))
        text.pack(fill="x", padx=px(12), pady=(0, px(9)))

        for widget in (inner, head, text):
            widget.bind("<Button-1>", lambda e: self.close())

        self.win.update_idletasks()
        h = max(inner.winfo_reqheight(), px(54))
        w = px(300)
        self._w, self._h = w, h
        mx, my = master.winfo_rootx(), master.winfo_rooty()
        mw, mh = master.winfo_width(), master.winfo_height()
        x = max(0, mx + mw - w - px(10))
        y = max(0, my + mh - h - px(10))
        self.win.geometry(f"{w}x{h}+{x}+{y}")
        round_window(self.win)
        # 窗口展开 / 收起 / 拖动时保持在右下角
        self._conf_id = master.bind("<Configure>", self._on_conf, add="+")
        self._jobs.append(master.after(self.LIFETIME, self._fade))

    def _on_conf(self, e):
        if e.widget is self.master:
            self._reposition()

    def _reposition(self):
        try:
            mx, my = self.master.winfo_rootx(), self.master.winfo_rooty()
            mw, mh = self.master.winfo_width(), self.master.winfo_height()
            x = max(0, mx + mw - self._w - px(10))
            y = max(0, my + mh - self._h - px(10))
            self.win.geometry(f"+{x}+{y}")
        except Exception:
            pass

    def _fade(self, alpha: float = 1.0):
        alpha -= 0.09
        if alpha <= 0.05:
            self.close()
            return
        try:
            self.win.attributes("-alpha", alpha)
        except Exception:
            self.close()
            return
        self._jobs.append(self.master.after(18, lambda: self._fade(alpha)))

    def close(self):
        for job in self._jobs:
            try:
                self.master.after_cancel(job)
            except Exception:
                pass
        self._jobs.clear()
        if self._conf_id is not None:
            try:
                self.master.unbind("<Configure>", self._conf_id)
            except Exception:
                pass
            self._conf_id = None
        try:
            self.win.destroy()
        except Exception:
            pass
        if Toast._live is self:
            Toast._live = None


def show_toast(master, title, body, warn=False):
    try:
        Toast(master, title, body, warn=warn)
    except Exception:
        _write_log(traceback.format_exc())


def round_window(win):
    """Win11 圆角；Win10 及以下静默跳过（DWM 不支持该属性）。"""
    if win_build() < 22000:
        return
    try:
        hwnd = ctypes.windll.user32.GetParent(win.winfo_id()) or win.winfo_id()
        pref = ctypes.c_int(2)      # DWMWCP_ROUND
        ctypes.windll.dwmapi.DwmSetWindowAttribute(hwnd, 33, ctypes.byref(pref), 4)
    except Exception:
        pass


# --------------------------------------------------------------------------- #
# 无边框弹窗基类
# --------------------------------------------------------------------------- #
class PopupBase:
    W = px(366)
    H = px(226)

    def __init__(self, master, title_text, width=None, height=None, on_closed=None):
        self.master = master
        self.W = width or self.W
        self.H = height or self.H
        self.on_closed = on_closed
        self._closed = False
        self.win = tk.Toplevel(master)
        self.win.overrideredirect(True)
        self.win.configure(bg="#c8ccd3")
        try:
            self.win.attributes("-topmost", True)
        except Exception:
            pass

        self.body = tk.Frame(self.win, bg=BG)
        self.body.place(x=1, y=1, relwidth=1, relheight=1, width=-2, height=-2)

        self.title = tk.Label(self.body, text=title_text, bg=BG, fg=TEXT,
                              font=fs(10), anchor="w")
        self.title.place(x=px(14), y=0, height=px(34))
        self.btn_close = IconButton(self.body, self.close, glyph=G_CLOSE,
                                    w=px(28), h=px(26), danger=True)
        self.btn_close.place(x=self.W - px(42), y=px(4))

        mx, my = master.winfo_rootx(), master.winfo_rooty()
        mw, mh = master.winfo_width(), master.winfo_height()
        x = mx + (mw - self.W) // 2
        y = my + (mh - self.H) // 2
        self.win.geometry(f"{self.W}x{self.H}+{x}+{y}")

        for widget in (self.body, self.title):
            widget.bind("<Button-1>", self._drag_start)
            widget.bind("<B1-Motion>", self._drag_move)
        self.win.bind("<Escape>", lambda e: self.close())
        self._drag = None

        self.win.update_idletasks()
        round_window(self.win)

    def set_size(self, w=None, h=None):
        """内容自适应后重新定尺寸，并在父窗口内重新居中。"""
        self.W = int(w or self.W)
        self.H = int(h or self.H)
        try:
            self.btn_close.place(x=self.W - px(42), y=px(4))
            mx, my = self.master.winfo_rootx(), self.master.winfo_rooty()
            mw, mh = self.master.winfo_width(), self.master.winfo_height()
            x = mx + (mw - self.W) // 2
            y = my + (mh - self.H) // 2
            self.win.geometry(f"{self.W}x{self.H}+{x}+{y}")
        except Exception:
            pass

    def _drag_start(self, e):
        self._drag = (e.x_root - self.win.winfo_x(), e.y_root - self.win.winfo_y())

    def _drag_move(self, e):
        if self._drag:
            self.win.geometry(f"+{e.x_root - self._drag[0]}+{e.y_root - self._drag[1]}")

    def exists(self) -> bool:
        try:
            return bool(self.win.winfo_exists())
        except Exception:
            return False

    def lift(self):
        try:
            self.win.deiconify()
            self.win.lift()
            self.win.focus_force()
        except Exception:
            pass

    def close(self):
        if self._closed:
            return
        self._closed = True
        try:
            self.win.destroy()
        except Exception:
            pass
        cb = self.on_closed
        self.on_closed = None
        if callable(cb):
            try:
                cb()
            except Exception:
                pass


# --------------------------------------------------------------------------- #
# 生成二维码弹窗（非模态、回调式）
# --------------------------------------------------------------------------- #
QR_PLACEHOLDER = "填写文本和超链接"
QR_PLACEHOLDER_FG = "#9aa0a8"


class QRPanel:
    """内嵌式二维码配置面板（不再弹窗）。

    text_host : 覆盖主窗口右列「尺寸档位 / 圆角滑块」区域的容器，放文本输入；
    ext_host  : 主窗口右侧扩展区容器，放纠错 / 尺寸 / 边缘空白 / 背景 / Logo，
                以及 Logo 右侧的收起按钮。任一参数变化经 on_live 即时刷新
                父窗口预览（无「生成」按钮）；「收起」由 app 处理；state()
                用于会话内记住配置，重启应用恢复默认。
    """

    ROW_H = BTN_H

    def __init__(self, app, text_host, ext_host, state=None):
        self.app = app
        self.text_host = text_host
        self.ext_host = ext_host
        self._bg = "#ffffff"
        self._logo_img = None
        self._logo_png = None
        self._logo_name = None
        self._live_job = None
        self._closed = False
        self._ready = False
        self._sliders = {}
        s = state or {}

        self.size_var = tk.IntVar(value=self._clamp(
            s.get("size", 500), QR_SIZE_MIN, QR_SIZE_MAX))
        self.ecc_var = tk.StringVar(
            value=s.get("ecc") if s.get("ecc") in QR_ECC_KEYS else "M")
        self.border_var = tk.IntVar(value=self._clamp(
            s.get("border", QR_BORDER_DEFAULT), QR_BORDER_MIN, QR_BORDER_MAX))
        self.trans_var = tk.BooleanVar(value=bool(s.get("transparent", False)))
        self._bg = s.get("bg") or "#ffffff"
        self._logo_img = s.get("logo")
        self._logo_png = s.get("logo_png")
        self._logo_name = s.get("logo_name")
        initial = s.get("text") or app._qr_clipboard_prefill()

        self._build_text(initial)
        self._build_ext()
        self._sync_bg()
        self._sync_placeholder()
        self._ready = True
        self.text.focus_force()
        if initial.strip():
            self._schedule_live()

    # ---------------- 文本输入（占用原 ico 尺寸 / 圆角区域） ----------------
    def _build_text(self, initial):
        box = RoundBox(self.text_host)
        box.place(x=0, y=0, relwidth=1, relheight=1)
        self.text = tk.Text(box, bd=0, highlightthickness=0, bg=CARD, fg=TEXT,
                            insertbackground=TEXT, font=fs(10), wrap="word",
                            padx=px(10), pady=px(8), undo=True)
        self.text.place(x=px(8), y=px(6), relwidth=1, width=-px(16),
                        relheight=1, height=-px(12))
        if initial:
            self.text.insert("1.0", initial)
        self.text.mark_set("insert", "end-1c")
        self._ph_clicked = False
        self._ph = tk.Label(box, text=QR_PLACEHOLDER, bg=CARD,
                            fg=QR_PLACEHOLDER_FG, font=fs(10), anchor="nw",
                            takefocus=0)
        self._ph.place(x=px(18), y=px(14), anchor="nw")
        self.text.bind("<Button-1>", self._hide_placeholder)
        self.text.bind("<KeyPress>", self._on_key)
        self.text.bind("<<Modified>>", self._sync_placeholder)
        self.text.bind("<FocusOut>", self._on_focus_out)
        self._ph.bind("<Button-1>", self._on_placeholder_click)

    # ---------------- 右侧扩展区 ----------------
    def _build_ext(self):
        E, P, W = self.ext_host, EX_PAD, EX_CW

        # 行 1：纠错能力（左侧文字，右侧四个压缩按钮）
        gap4 = px(6)
        ecc_lw = px(62)
        bx = P + ecc_lw + gap4
        bw = (W - ecc_lw - gap4 - 3 * gap4) // 4
        tk.Label(E, text="纠错能力", bg=BG, fg=STATUS_FG, font=fs(9),
                 anchor="w").place(x=P, y=QR_ROW_Y[0], width=ecc_lw,
                                   height=self.ROW_H)
        self.ecc_btns = {}
        for i, (key, label) in enumerate(QR_ECC_LABELS):
            b = RoundButton(E, label, lambda k=key: self._pick_ecc(k),
                            bw, self.ROW_H, radius=BTN_R,
                            font_size=8, chip=True)
            b.place(x=bx + i * (bw + gap4), y=QR_ROW_Y[0])
            self.ecc_btns[key] = b
        self._sync_ecc()

        # 行 2 / 3：导出尺寸 50~500（10 px 吸附）、边缘空白 0~20（像素），均用滑块
        self._slider_row(E, P, QR_ROW_Y[1], W, "导出尺寸", self.size_var,
                         QR_SIZE_MIN, QR_SIZE_MAX, "size", unit=" px")
        self._slider_row(E, P, QR_ROW_Y[2], W, "边缘空白", self.border_var,
                         QR_BORDER_MIN, QR_BORDER_MAX, "border", unit=" px")

        # 行 4：背景颜色 + 透明背景开关（标签直接放在面板上，不再垫按钮框）
        y = QR_ROW_Y[3]
        tk.Label(E, text="背景颜色", bg=BG, fg=STATUS_FG, font=fs(9),
                 anchor="w").place(x=P, y=y, width=px(60), height=self.ROW_H)
        self.bg_btn = tk.Button(E, text="", bg=CARD, fg=TEXT, font=fs(9),
                                relief="flat", bd=0, cursor="hand2",
                                highlightthickness=1,
                                highlightbackground=LINE,
                                activebackground=CARD,
                                disabledforeground=MUTED,
                                command=self._pick_color)
        self.bg_btn.place(x=P + px(64), y=y + px(4), width=px(92),
                          height=self.ROW_H - px(8))
        tk.Label(E, text="透明背景", bg=BG, fg=STATUS_FG, font=fs(9),
                 anchor="e").place(x=P + W - px(46) - px(8) - px(66),
                                   y=y, width=px(66), height=self.ROW_H)
        self.trans_toggle = RoundToggle(E, self.trans_var,
                                        command=self._changed, bg=BG)
        self.trans_toggle.place(x=P + W - px(46),
                                y=y + (self.ROW_H - px(24)) // 2)

        # 行 5：中心 Logo（选中后蓝底白字占 75%，清除 25%），收起在最右侧
        logo_w = W - QR_FOLD_W - QR_FOLD_GAP
        self.logo_btn = RoundButton(E, "选择中心 Logo", self._pick_logo,
                                    logo_w, self.ROW_H, radius=BTN_R,
                                    font_size=9, ellipsis=True)
        self.logo_btn.place(x=P, y=QR_ROW_Y[4])
        self.logo_clear = RoundButton(E, "清除", self._clear_logo,
                                      px(70), self.ROW_H, radius=BTN_R,
                                      font_size=9)
        self.btn_fold = RoundButton(E, "收起", self.app._qr_collapse,
                                    QR_FOLD_W, self.ROW_H, radius=BTN_R,
                                    font_size=9)
        self.btn_fold.place(x=P + W - QR_FOLD_W, y=QR_ROW_Y[4])
        self._sync_logo()

    def _sync_logo(self):
        W = EX_CW - QR_FOLD_W - QR_FOLD_GAP
        gap, y = px(8), QR_ROW_Y[4]
        if self._logo_png is not None:
            wsel = int(round((W - gap) * 0.75))
            wclr = W - gap - wsel
            self.logo_btn.set_width(wsel)
            self.logo_btn.place_configure(x=EX_PAD, y=y, width=wsel)
            self.logo_btn.set_text(self._logo_name or "已选择 Logo")
            self.logo_btn.set_primary(True)
            self.logo_clear.set_width(wclr)
            self.logo_clear.place(x=EX_PAD + wsel + gap, y=y, width=wclr)
        else:
            self.logo_btn.set_width(W)
            self.logo_btn.place_configure(x=EX_PAD, y=y, width=W)
            self.logo_btn.set_text("选择中心 Logo")
            self.logo_btn.set_primary(False)
            self.logo_clear.place_forget()

    def _slider_row(self, E, P, y, W, label, var, lo, hi, tag, unit=""):
        tk.Label(E, text=label, bg=BG, fg=STATUS_FG, font=fs(9),
                 anchor="w").place(x=P, y=y, width=px(64), height=self.ROW_H)
        val = tk.Label(E, text="", bg=BG, fg=TEXT, font=fs(9), anchor="e")
        val.place(x=P + W - px(72), y=y, width=px(72), height=self.ROW_H)
        sw = W - px(68) - px(72) - px(12)
        sl = make_round_slider(E, lo, hi, var, self._on_slide, length=sw)
        sl.place(x=P + px(68), y=y, width=sw, height=self.ROW_H)
        self._sliders[tag] = (sl, val, unit, var)
        self._sync_slider(tag)

    # ---------------- 小工具 ----------------
    @staticmethod
    def _clamp(v, lo, hi):
        try:
            return max(lo, min(hi, int(float(v))))
        except Exception:
            return lo

    def _bg_fg(self):
        try:
            r, g, b = (int(self._bg[i:i + 2], 16) for i in (1, 3, 5))
            return "#ffffff" if (r * 299 + g * 587 + b * 114) < 128000 else TEXT
        except Exception:
            return TEXT

    def _sync_slider(self, tag=None):
        for key, (_sl, val, unit, var) in self._sliders.items():
            if tag and key != tag:
                continue
            val.configure(text=f"{int(round(float(var.get())))}{unit}")

    def _snap_size(self):
        """导出尺寸滑块吸附到整 10（50、60 … 500）。"""
        entry = self._sliders.get("size")
        if entry is None:
            return
        raw = int(round(float(entry[3].get())))
        snapped = max(QR_SIZE_MIN, min(QR_SIZE_MAX,
                                       int(round(raw / 10.0)) * 10))
        if snapped != raw:
            entry[3].set(snapped)

    def _on_slide(self, _v=None):
        self._snap_size()
        self._sync_slider()
        self._changed()

    def _pick_ecc(self, key):
        self.ecc_var.set(key)
        self._sync_ecc()
        self._changed()

    def _sync_ecc(self):
        cur = self.ecc_var.get()
        for key, b in self.ecc_btns.items():
            b.set_selected(key == cur)

    def _pick_color(self):
        picked = colorchooser.askcolor(color=self._bg, parent=self.app.root,
                                       title="选择二维码背景色")
        if not picked or not picked[1]:
            return
        self._bg = picked[1]
        self._changed()

    def _sync_bg(self):
        on = bool(self.trans_var.get())
        self.bg_btn.configure(state="disabled" if on else "normal",
                              bg=CARD if on else self._bg,
                              fg=TEXT if on else self._bg_fg(),
                              text="透明" if on else self._bg.upper())

    def _pick_logo(self):
        p = filedialog.askopenfilename(
            parent=self.app.root, title="选择中心 Logo",
            filetypes=[("图片", "*.png *.jpg *.jpeg *.webp *.bmp"),
                       ("全部文件", "*.*")])
        if not p:
            return
        try:
            with Image.open(p) as im:
                self._logo_img = im.convert("RGBA")
            buf = io.BytesIO()
            self._logo_img.save(buf, "PNG")
            self._logo_png = buf.getvalue()
        except Exception as exc:
            show_toast(self.app.root, "Logo 读取失败", str(exc), warn=True)
            return
        self._logo_name = os.path.basename(p)
        # Logo 覆盖中心数据区，L/M/Q 下多数扫码器读不出 → 统一提升到 H
        if self.ecc_var.get() != "H":
            self.ecc_var.set("H")
            self._sync_ecc()
        self._sync_logo()
        self._changed()

    def _clear_logo(self):
        self._logo_img = None
        self._logo_png = None
        self._logo_name = None
        self._sync_logo()
        self._changed()

    # ---------------- placeholder ----------------
    def _hide_placeholder(self, _e=None):
        self._ph_clicked = True
        self._ph.place_forget()

    def _on_placeholder_click(self, _e=None):
        self._hide_placeholder()
        self.text.focus_force()
        return "break"

    def _on_focus_out(self, _e=None):
        self._ph_clicked = False
        self._sync_placeholder()

    def _on_key(self, _e=None):
        self._hide_placeholder()
        self._changed()

    def _sync_placeholder(self, _e=None):
        value = self.text.get("1.0", "end").strip()
        if value or self._ph_clicked:
            self._ph.place_forget()
        else:
            self._ph.place(x=px(18), y=px(14), anchor="nw")
        try:
            self.text.edit_modified(False)
        except Exception:
            pass

    # ---------------- 参数 / 状态 / 即时预览 ----------------
    def params(self):
        return {
            "size": self._clamp(self.size_var.get(), QR_SIZE_MIN, QR_SIZE_MAX),
            "ecc": (self.ecc_var.get() if self.ecc_var.get() in QR_ECC_KEYS
                    else "M"),
            "border": self._clamp(self.border_var.get(),
                                  QR_BORDER_MIN, QR_BORDER_MAX),
            "transparent": bool(self.trans_var.get()),
            "bg": self._bg,
            "logo": self._logo_img,
            "logo_png": self._logo_png,
            "logo_name": self._logo_name,
        }

    def state(self):
        d = self.params()
        d["text"] = self.text.get("1.0", "end").strip()
        return d

    def text_value(self):
        return self.text.get("1.0", "end").strip()

    def _changed(self, *_a):
        self._sync_bg()
        if not self._ready:
            return
        self._schedule_live()

    def _schedule_live(self):
        if self._live_job:
            try:
                self.app.root.after_cancel(self._live_job)
            except Exception:
                pass
        self._live_job = self.app.root.after(140, self._live)

    def _live(self):
        self._live_job = None
        if self._closed:
            return
        value = self.text_value()
        if value:
            self.app._qr_live(value, self.params())

    def _ok(self):
        value = self.text_value()
        if not value:
            self.text.focus_force()
            return
        self.app._qr_done(value, self.params())

    def close(self):
        if self._closed:
            return
        self._closed = True
        if self._live_job:
            try:
                self.app.root.after_cancel(self._live_job)
            except Exception:
                pass
            self._live_job = None
        for host in (self.text_host, self.ext_host):
            try:
                host.place_forget()
            except Exception:
                pass


# --------------------------------------------------------------------------- #
# 1:1 截屏选区（识别二维码兜底）
# --------------------------------------------------------------------------- #
class ScreenCaptureQR:
    """全屏半透明遮罩 + 固定 1:1 方形选区。

    左键拖拽选择，右键 / Esc 取消；确认后销毁遮罩、等屏幕重绘，再用
    PIL.ImageGrab 抓取屏幕区域（不新增依赖），通过 on_done(PIL.Image) 回调。
    """

    HINT = "拖拽框选 1:1 区域   ·   右键 / Esc 取消"
    MASK_KEY = "#0f1113"          # 抓图失败时的降级色键
    OVERLAY_ALPHA = 0.78          # 遮罩加深；整窗 -alpha，鼠标事件全部被本窗口捕获
    MASK_FILL = "#000000"         # 纯色遮罩，不用 stipple（消除颗粒感）
    FRAME_W = 1                   # 选区框线更细

    def __init__(self, master, on_done, on_cancel=None):
        self._master = master
        self._on_done = on_done
        self._on_cancel = on_cancel
        self._closed = False
        self._anchor = None
        self._rect = None

        u = ctypes.windll.user32
        try:
            vx, vy = u.GetSystemMetrics(76), u.GetSystemMetrics(77)
            vw, vh = u.GetSystemMetrics(78), u.GetSystemMetrics(79)
        except Exception:
            vx = vy = 0
            vw, vh = master.winfo_screenwidth(), master.winfo_screenheight()
        if vw <= 0 or vh <= 0:
            vx = vy = 0
            vw, vh = master.winfo_screenwidth(), master.winfo_screenheight()
        self._vx, self._vy, self._vw, self._vh = vx, vy, vw, vh

        # 先抓一张静态屏幕快照作为「原来的背景」：选区内部显示静态画面，
        # 底层 hover / 文本选中不再干扰；同时整窗用 -alpha 而非色键透明，
        # 鼠标事件全部由本窗口捕获，原屏幕收不到 hover / select。
        self._snapshot = None
        try:
            from PIL import ImageGrab
            try:
                self._snapshot = ImageGrab.grab(
                    bbox=(vx, vy, vx + vw, vy + vh),
                    all_screens=True).convert("RGB")
            except TypeError:
                self._snapshot = ImageGrab.grab().convert("RGB")
        except Exception:
            self._snapshot = None

        self.win = tk.Toplevel(master, bg="#000000")
        self.win.overrideredirect(True)
        self.win.attributes("-topmost", True)
        self.win.geometry(f"{vw}x{vh}+{vx}+{vy}")
        self.canvas = tk.Canvas(
            self.win, bg="#000000", highlightthickness=0, bd=0,
            cursor="crosshair", width=vw, height=vh)
        self.canvas.pack(fill="both", expand=True)
        self._photo = None
        self._has_bg = False
        if self._snapshot is not None:
            try:
                self._photo = ImageTk.PhotoImage(self._snapshot)
                self._has_bg = True
                self.win.attributes("-alpha", self.OVERLAY_ALPHA)
            except Exception:
                self._has_bg = False
        if not self._has_bg:
            # 抓图失败降级：色键透明 + 纯色遮罩（仍无颗粒感）
            self.canvas.configure(bg=self.MASK_KEY)
            self.win.configure(bg=self.MASK_KEY)
            try:
                self.win.attributes("-transparentcolor", self.MASK_KEY)
                self.win.attributes("-alpha", self.OVERLAY_ALPHA)
            except Exception:
                self.win.attributes("-alpha", 0.62)
        self._draw()

        # 提示条独立窗口：不受遮罩 alpha 影响，白字始终清晰；
        # 其上的鼠标事件转发给同一组处理器（处理器只用 x_root/y_root）。
        hint_font = fs(11, bold=True)
        self.hint_win = tk.Toplevel(master, bg="#141821")
        self.hint_win.overrideredirect(True)
        self.hint_win.attributes("-topmost", True)
        hint_lbl = tk.Label(self.hint_win, text=self.HINT, bg="#141821",
                             fg="#ffffff", font=hint_font,
                             padx=px(14), pady=px(8))
        hint_lbl.pack()
        self.hint_win.update_idletasks()
        hw, hh = hint_lbl.winfo_reqwidth(), hint_lbl.winfo_reqheight()
        cx, hy = vw / 2, max(64, px(64))
        hx, hyy = int(vx + cx - hw / 2), int(vy + hy - hh / 2)
        hint_geom = f"{hw}x{hh}+{hx}+{hyy}"
        self.hint_win.geometry(hint_geom)

        events = (("<ButtonPress-1>", self._start),
                  ("<B1-Motion>", self._move),
                  ("<ButtonRelease-1>", self._release),
                  ("<Button-3>", self._cancel))
        for target in (self.canvas, self.hint_win, hint_lbl):
            for ev, fn in events:
                target.bind(ev, fn)
        for target in (self.win, self.hint_win, hint_lbl):
            target.bind("<Escape>", lambda e: self._cancel())
        self.hint_win.lift()
        self.win.lift()
        self.hint_win.lift()
        self.win.focus_force()
        # overrideredirect 窗口首次映射会回到 +0+0，映射后再定位一次
        self.hint_win.geometry(hint_geom)

    def _start(self, e):
        self._anchor = (e.x_root, e.y_root)
        self._rect = None
        self._draw()

    def _move(self, e):
        if self._anchor is None or self._closed:
            return
        x0, y0 = self._anchor
        dx, dy = e.x_root - x0, e.y_root - y0
        sx = 1 if dx >= 0 else -1
        sy = 1 if dy >= 0 else -1
        side = max(abs(dx), abs(dy))
        max_x = (self._vx + self._vw - x0) if sx > 0 else (x0 - self._vx)
        max_y = (self._vy + self._vh - y0) if sy > 0 else (y0 - self._vy)
        side = max(0, min(side, max_x, max_y))
        x1 = int(x0 if sx > 0 else x0 - side)
        y1 = int(y0 if sy > 0 else y0 - side)
        self._rect = (x1, y1, int(x1 + side), int(y1 + side))
        self._draw()

    def _draw(self):
        """遮罩只铺在选区之外：纯色加深无颗粒；选区内保持原屏幕背景。"""
        c = self.canvas
        c.delete("all")
        if self._has_bg:
            c.create_image(0, 0, image=self._photo, anchor="nw", tags="bg")
        if not self._rect:
            c.create_rectangle(0, 0, self._vw, self._vh,
                               fill=self.MASK_FILL, outline="")
            return
        x1, y1, x2, y2 = self._rect
        lx, ly = x1 - self._vx, y1 - self._vy
        rx, ry = x2 - self._vx, y2 - self._vy
        vw, vh = self._vw, self._vh
        # 上 / 下 / 左 / 右四块，选区矩形内不绘制任何东西 -> 无遮罩
        for box in ((0, 0, vw, ly), (0, ry, vw, vh),
                    (0, ly, lx, ry), (rx, ly, vw, ry)):
            if box[2] > box[0] and box[3] > box[1]:
                c.create_rectangle(*box, fill=self.MASK_FILL, outline="")
        self._draw_frame()

    def _draw_frame(self):
        c = self.canvas
        x1, y1, x2, y2 = self._rect
        lx, ly = x1 - self._vx, y1 - self._vy
        rx, ry = x2 - self._vx, y2 - self._vy
        c.create_rectangle(lx, ly, rx, ry, outline="#000000",
                           width=self.FRAME_W, tags="sel")
        side = x2 - x1
        txt = f"{side} × {side}"
        tw = tkfont.Font(font=fs(9)).measure(txt) + px(12)
        ty = ly - px(24) if ly >= px(28) else ly + px(4)
        c.create_rectangle(lx, ty, lx + tw, ty + px(18),
                           fill="#000000", outline="", tags="sel")
        c.create_text(lx + px(6), ty + px(9), text=txt, fill="#ffffff",
                      font=fs(9), anchor="w", tags="sel")

    def _release(self, e):
        if self._closed or self._anchor is None:
            return
        self._move(e)
        rect = self._rect
        if (not rect or rect[2] - rect[0] < px(8)
                or rect[3] - rect[1] < px(8)):
            self._cancel()
            return
        self._closed = True
        self._destroy_windows()
        # 等屏幕重绘后再抓取，避免把遮罩自身截进去
        self._master.after(90, lambda r=rect: self._grab(r))

    def _destroy_windows(self):
        for w in (getattr(self, "hint_win", None), getattr(self, "win", None)):
            try:
                w.destroy()
            except Exception:
                pass

    def _grab(self, rect):
        try:
            from PIL import ImageGrab
            try:
                img = ImageGrab.grab(bbox=rect, all_screens=True)
            except TypeError:
                img = ImageGrab.grab(bbox=rect)
        except Exception as exc:
            show_toast(self._master, "截屏失败", str(exc), warn=True)
            if self._on_cancel:
                self._on_cancel()
            return
        if self._on_done:
            self._on_done(img)

    def _cancel(self, _e=None):
        if self._closed:
            return "break"
        self._closed = True
        self._destroy_windows()
        if self._on_cancel:
            self._on_cancel()
        return "break"


# --------------------------------------------------------------------------- #
# 使用说明弹窗
# --------------------------------------------------------------------------- #
HELP_FEATURES = [
    "提取图标：支持提取 apk / ipa / exe / dll / msi 应用格式的图标",
    "转换图标：支持转换 png / jpg / bmp / webp / tif 等图片格式为图标",
    "应用信息：导入应用包后在窗口底部吸附显示包名 / 版本 / SDK / 签名等",
    "生成二维码：支持高度自定义生成二维码且支持导出 SVG 格式",
    "识别二维码：支持导入图片、截屏识别二维码，内容自动复制，链接自动跳转",
]

HELP_KEYS = [
    ("Ctrl+O", "打开图片或应用"),
    ("Ctrl+C", "复制图片"),
    ("Ctrl+S", "保存图片"),
    ("Esc", "退出程序"),
]

# 中文禁则：这些字符不能出现在行首 / 行尾
_NO_LINE_START = "，。、；：？！）】｝」』”’,.;:?!)]}%"
_NO_LINE_END = "（【｛「『“‘([{"


def _wrap_tokens(text: str):
    """把文本切成「ASCII 词 / 单个非 ASCII 字符 / 空格」三类 token。"""
    out, buf = [], ""
    for ch in text:
        if ch.isascii() and not ch.isspace():
            buf += ch
            continue
        if buf:
            out.append(buf)
            buf = ""
        out.append(ch)
    if buf:
        out.append(buf)
    return out


def wrap_cjk(text: str, font_spec, width: int):
    """按像素宽度折行：ASCII 词不拆，中文标点不落行首、开引号不落行尾。"""
    try:
        f = tkfont.Font(font=font_spec)
        measure = f.measure
    except Exception:  # pragma: no cover
        measure = len

    lines, cur = [], ""

    def flush(extra: str = ""):
        nonlocal cur
        lines.append((cur + extra).rstrip())
        cur = ""

    for tk in _wrap_tokens(text):
        if tk == " ":
            if cur:
                cur += tk
            continue
        if measure(cur + tk) <= width:
            cur += tk
            continue
        if tk in _NO_LINE_START and cur:
            flush(tk)                      # 标点跟着上一行，轻微溢出可接受
            continue
        if cur and cur[-1] in _NO_LINE_END:
            hold = cur[-1]
            cur = cur[:-1]
            flush()
            cur = (hold + tk).lstrip()
            continue
        if cur:
            flush()
        if measure(tk) > width:            # 超长单词按字符切
            for ch in tk:
                if measure(cur + ch) <= width:
                    cur += ch
                else:
                    flush()
                    cur = ch
        else:
            cur = tk
    if cur:
        lines.append(cur.rstrip())
    lines = [ln for ln in lines if ln != ""]
    # 孤字处理：末行只剩一个字时，从上一行末尾挪一个字下来，避免「开」这种单字行
    if len(lines) >= 2 and len(lines[-1]) == 1 and len(lines[-2]) > 2:
        prev = lines[-2]
        lines[-2] = prev[:-1].rstrip()
        lines[-1] = prev[-1] + lines[-1]
    return lines


class HelpDialog(PopupBase):
    PAY_IMAGES = (("docs/收款-微信.png", "微信"),
                  ("docs/收款-支付宝.png", "支付宝"))

    def __init__(self, master, on_closed=None):
        super().__init__(master, "使用说明", px(320), px(240), on_closed=on_closed)
        self.win.withdraw()
        body = tk.Frame(self.body, bg=BG)
        body.place(x=px(16), y=px(42), width=self.W - px(32))
        wrap = self.W - px(32) - px(26)
        head = dict(bg=BG, fg=TEXT, font=fs(9, bold=True), anchor="w")

        # 品牌首行：IcoPick 加大加粗，与版本号整体居中
        brand = tk.Frame(body, bg=BG)
        brand.pack(anchor="center", pady=(0, px(10)))
        tk.Label(brand, text=APP_NAME, bg=BG, fg=TEXT,
                 font=fs(13, bold=True), anchor="center").pack(side="left", anchor="s")
        tk.Label(brand, text=f" v{APP_VERSION}", bg=BG, fg=STATUS_FG,
                 font=fs(9), anchor="center").pack(side="left", anchor="s")

        # 项目地址 / 赞助收款码
        url = "https://github.com/micowisp/IcoPick"
        addr_row = tk.Frame(body, bg=BG)
        addr_row.pack(anchor="w", pady=(0, px(8)))
        tk.Label(addr_row, text="项目地址：", **head).pack(side="left")
        link = tk.Label(addr_row, text=url, bg=BG, fg=ACCENT,
                        font=fs(9), anchor="w", cursor="hand2")
        link.pack(side="left")
        link.bind("<Button-1>", lambda e: webbrowser.open(url))
        tk.Label(body, text="给作者点杯咖啡：", bg=BG, fg=STATUS_FG,
                 font=fs(8), anchor="w").pack(anchor="w", pady=(0, px(6)))
        pay_row = tk.Frame(body, bg=BG)
        pay_row.pack(anchor="w", pady=(0, px(12)))
        pay_w = (self.W - px(32) - px(12)) // 2
        self._pay_photos = []
        for i, (rel, name) in enumerate(self.PAY_IMAGES):
            col = tk.Frame(pay_row, bg=BG)
            col.pack(side="left", padx=(0, px(12)) if i == 0 else 0)
            img = Image.open(resource_path(rel)).convert("RGBA")
            img = img.resize((pay_w, pay_w), Image.LANCZOS)
            canvas = Image.new("RGB", img.size, BG)
            canvas.paste(img, (0, 0), img)
            photo = ImageTk.PhotoImage(canvas)
            self._pay_photos.append(photo)
            tk.Label(col, image=photo, bg=BG, bd=0).pack()
            tk.Label(col, text=name, bg=BG, fg=STATUS_FG, font=fs(8),
                     anchor="center").pack(pady=(px(4), 0))

        tk.Label(body, text="功能介绍", **head).pack(anchor="w", pady=(0, px(6)))
        for idx, item in enumerate(HELP_FEATURES, 1):
            row = tk.Frame(body, bg=BG)
            row.pack(anchor="w", fill="x")
            row.columnconfigure(1, weight=1)
            tk.Label(row, text=f"{idx}.", bg=BG, fg=STATUS_FG, font=fs(9),
                     anchor="nw", bd=0, pady=0).grid(row=0, column=0, sticky="nw",
                                                     padx=(0, px(6)))
            body_text = "\n".join(wrap_cjk(item, fs(9), wrap))
            tk.Label(row, text=body_text, bg=BG, fg=STATUS_FG, font=fs(9),
                     anchor="nw", justify="left", bd=0, pady=0).grid(
                row=0, column=1, sticky="nw")

        tk.Label(body, text="快捷键", **head).pack(anchor="w",
                                                  pady=(px(14), px(6)))
        key_w = max(self._key_width(k) for k, _ in HELP_KEYS) + px(16)
        indent = self._key_indent()
        for key, desc in HELP_KEYS:
            row = tk.Frame(body, bg=BG)
            row.pack(anchor="w", fill="x")
            cell = tk.Frame(row, bg=BG, width=key_w, height=px(18))
            cell.pack(side="left", anchor="n", padx=(indent, 0))
            cell.pack_propagate(False)
            line = tk.Frame(cell, bg=BG)
            line.pack(side="left", fill="both")
            for text, bold in self._key_parts(key):
                tk.Label(line, text=text, bg=BG, fg=TEXT if bold else STATUS_FG,
                         font=fs(9, bold), anchor="w", bd=0, padx=0,
                         pady=0).pack(side="left")
            tk.Label(row, text=desc, bg=BG, fg=STATUS_FG, font=fs(9),
                     anchor="w", bd=0, padx=0, pady=0).pack(side="left")

        self.body.update_idletasks()
        self.set_size(h=body.winfo_reqheight() + px(42) + px(14))
        self.win.deiconify()

    @staticmethod
    def _key_indent() -> int:
        """快捷键行左缩进：与功能介绍正文左对齐（编号列宽 + 间距，约两个字符）。"""
        try:
            return tkfont.Font(font=fs(9)).measure("1.") + px(6)
        except Exception:  # pragma: no cover
            return px(16)

    @staticmethod
    def _key_parts(key: str):
        """Ctrl+O -> [("Ctrl", True), ("+", False), ("O", True)]，+ 号不加粗。"""
        if "+" not in key:
            return [(key, True)]
        parts = key.split("+")
        out = []
        for i, part in enumerate(parts):
            if i:
                out.append(("+", False))
            out.append((part, True))
        return out

    @staticmethod
    def _key_width(key: str) -> int:
        try:
            normal = tkfont.Font(font=fs(9))
            bold = tkfont.Font(font=fs(9, bold=True))
        except Exception:  # pragma: no cover
            return px(60)
        total = 0
        for text, is_bold in HelpDialog._key_parts(key):
            total += (bold if is_bold else normal).measure(text)
        return total


# --------------------------------------------------------------------------- #
# 应用包信息面板：吸附在主窗口外侧底部，宽度与主窗口一致（540 逻辑像素）
# --------------------------------------------------------------------------- #
class AppInfoBar:
    """导入 APK / IPA / EXE / DLL / MSI 后显示；跟随主窗口移动、最小化时同步收起。"""

    COLS = 3

    def __init__(self, app):
        self.app = app
        self._visible = False
        self._collapsed = False
        self._pos = None
        self._iconic = False
        self._info = None
        self.W = WIN_W
        self.H = px(150)

        self.win = tk.Toplevel(app.root, bg="#c8ccd3")
        self.win.overrideredirect(True)
        try:
            self.win.attributes("-topmost", bool(app._topmost))
        except Exception:
            pass
        self.win.withdraw()

        self.body = tk.Frame(self.win, bg=BG)
        self.body.place(x=1, y=1, relwidth=1, relheight=1, width=-2, height=-2)

        head = tk.Frame(self.body, bg=BG)
        head.place(x=0, y=0, relwidth=1, height=px(30))
        self.title = tk.Label(head, text="", bg=BG, fg=TEXT,
                              font=fs(9, bold=True), anchor="w")
        self.title.place(x=px(14), y=0, width=WIN_W - px(150), height=px(30))

        def mini(text, x, cmd):
            tk.Button(head, text=text, bg=BG, fg=MUTED, font=fs(8),
                      relief="flat", cursor="hand2", bd=0,
                      activebackground=CARD_HOVER, command=cmd).place(
                          x=x, y=px(2), width=px(54), height=px(26))

        mini("复制信息", WIN_W - px(130), self._copy_all)
        mini("收起", WIN_W - px(70), self.collapse)

        # 收起后面板整个消失，左下角状态行的末尾留一个展开入口
        self.toggle = tk.Label(app.root, text="应用信息 ▸", bg=BG, fg=MUTED,
                               font=fs(8), anchor="w", cursor="hand2")
        self.toggle.bind("<Button-1>", lambda e: self.expand())
        self.toggle.bind("<Enter>", lambda e: self.toggle.configure(fg=ACCENT))
        self.toggle.bind("<Leave>", lambda e: self.toggle.configure(fg=MUTED))

        self.grid = tk.Frame(self.body, bg=BG)
        # 位置变化即时跟随（拖拽零延迟）；定时轮询只兜底最小化状态
        self.app.root.bind("<Configure>", self._on_root_configure, add="+")
        self._follow()

    def _on_root_configure(self, e):
        if e.widget is self.app.root and self._visible and not self._iconic:
            self._follow_pos()

    @staticmethod
    def _ellipsis(text, max_w):
        text = str(text)
        f = tkfont.Font(font=fs(9))
        if f.measure(text) <= max_w:
            return text
        out = ""
        for ch in text:
            if f.measure(out + ch + "…") > max_w:
                break
            out += ch
        return out + "…"

    def show(self, info):
        self._info = info or None
        if not self._info:
            self.hide()
            return
        fields = self._info.get("fields") or []
        rows = max(1, (len(fields) + self.COLS - 1) // self.COLS)
        self.H = px(34) + rows * px(38) + px(10)
        self.title.configure(text=self._ellipsis(
            f"应用信息 · {self._info.get('kind', 'APP')}    "
            f"{self._info.get('name', '')}", WIN_W - px(160)))

        for w in self.grid.winfo_children():
            w.destroy()
        cw = (WIN_W - px(28)) // self.COLS
        for i, (key, raw) in enumerate(fields):
            r, c = divmod(i, self.COLS)
            cell = tk.Frame(self.grid, bg=BG)
            cell.place(x=c * cw, y=r * px(38), width=cw - px(8), height=px(36))
            tk.Label(cell, text=str(key), bg=BG, fg=MUTED, font=fs(8),
                     anchor="w").pack(fill="x")
            val = tk.Label(cell, text=self._ellipsis(raw, cw - px(16)),
                           bg=BG, fg=TEXT, font=fs(9), anchor="w",
                           cursor="hand2")
            val.pack(fill="x")
            val.bind("<Button-1>", lambda e, s=str(raw): self._copy(s))
        self.grid.place(x=px(14), y=px(34), width=WIN_W - px(28),
                        height=rows * px(38))
        self._visible = True
        self._collapsed = False
        self._sync_toggle()
        self._pos = None
        self.win.deiconify()
        self._ensure_fit()
        self._follow_pos()

    # ---------- 收起 / 展开 ----------
    def collapse(self):
        """收起面板，并在主窗口左下角信息末尾露出展开入口。"""
        if not self._info:
            self.hide()
            return
        self.hide()
        self._collapsed = True
        self._sync_toggle()
        self.app._status("应用信息已收起", STATUS_FG)

    def expand(self):
        if not self._info:
            return
        self.show(self._info)
        self.app._status("应用信息已展开", STATUS_FG)

    def _sync_toggle(self):
        """收起态时把展开入口贴在状态行文字末尾；展开态则隐藏它。"""
        try:
            if not (self._collapsed and self._info):
                self.toggle.place_forget()
                self.app.status.place_configure(width=px(258))
                return
            width = px(66)
            text = self.app.status.cget("text") or ""
            try:
                tw = tkfont.Font(font=fs(8)).measure(text)
            except Exception:
                tw = 0
            span = px(258) - width                # 状态行里留给按钮的右端边界
            x = PREVIEW_X + max(0, min(int(tw) + px(6), span))
            self.toggle.place(x=x, y=STATUS_Y, width=width, height=px(16))
            self.toggle.lift()
            # 状态文字截断到按钮左缘，避免长文案压住按钮
            self.app.status.place_configure(width=max(px(48), x - PREVIEW_X))
        except Exception:
            pass

    def _target_pos(self):
        """优先贴在窗口下方；屏幕底部空间不足时翻到上方，始终保证可见。"""
        root = self.app.root
        x = root.winfo_rootx()
        y = root.winfo_rooty() + root.winfo_height()
        try:
            sh = self.app._screen_h()
            if y + self.H > sh and root.winfo_rooty() >= self.H:
                y = root.winfo_rooty() - self.H
        except Exception:
            pass
        return x, y

    def _ensure_fit(self):
        """首次显示时若下方空间不足，把主窗口整体上移，保持「底部吸附」。"""
        try:
            root = self.app.root
            sh = self.app._screen_h()
            y = root.winfo_rooty()
            need = y + root.winfo_height() + self.H
            if need > sh:
                new_y = max(0, int(y - (need - sh) - px(8)))
                root.geometry(f"+{root.winfo_x()}+{new_y}")
                root.update_idletasks()
        except Exception:
            pass

    def _follow_pos(self):
        try:
            x, y = self._target_pos()
            self.win.geometry(f"{self.W}x{self.H}+{x}+{y}")
            self._pos = (x, y)
        except Exception:
            pass

    def _follow(self):
        try:
            if not self.win.winfo_exists():
                return
            try:
                iconic = bool(ctypes.windll.user32.IsIconic(self.app._hwnd()))
            except Exception:
                iconic = False
            if iconic != self._iconic:
                self._iconic = iconic
                if iconic:
                    self.win.withdraw()
                elif self._visible:
                    self.win.deiconify()
            pos = self._target_pos()
            if pos != self._pos:
                self._pos = pos
                self.win.geometry(f"{self.W}x{self.H}+{pos[0]}+{pos[1]}")
        except Exception:
            pass
        try:
            self.app.root.after(180, self._follow)
        except Exception:
            pass

    def sync_topmost(self, on):
        try:
            self.win.attributes("-topmost", bool(on))
        except Exception:
            pass

    def hide(self):
        self._visible = False
        try:
            self.win.withdraw()
        except Exception:
            pass

    def clear(self):
        """换成图片 / 二维码等非应用包内容：面板与左下角入口一起清掉。"""
        self.hide()
        self._info = None
        self._collapsed = False
        self._sync_toggle()

    def _copy(self, value):
        try:
            copy_text_to_clipboard(value)
            self.app._status("已复制应用信息字段", STATUS_FG)
        except Exception:
            pass

    def _copy_all(self):
        if not self._info:
            return
        lines = [f"{self._info.get('kind', 'APP')}  "
                 f"{self._info.get('name', '')}"]
        lines += [f"{k}: {v}" for k, v in self._info.get("fields", [])]
        try:
            copy_text_to_clipboard("\n".join(lines))
            self.app._status("已复制全部应用信息", STATUS_FG)
        except Exception:
            pass


# --------------------------------------------------------------------------- #
# 主窗口
# --------------------------------------------------------------------------- #
class IconExtractorApp:
    def __init__(self, root):
        self.root = root
        self.cfg = {}              # 仅会话内状态；关闭即清空，不落盘
        self.current = None
        self.current_path = ""
        self._save_stem = "icon"
        # 指向「生成二维码」产出的 IconResult；current 被其他操作替换后自动失效
        self._qr_save_token = None
        self._qr_svg = None
        self._photo = None
        self._app_icon = None
        self._busy = False
        self._drag = None
        self._qr_dlg = None
        self._qr_panel = None
        self._qr_expanded = False
        self._qr_state = None      # 会话内记住面板参数；重启应用自动回到默认
        self._help_dlg = None
        # 默认选项固定为「原始」尺寸 + 0% 圆角
        self._size_key = SIZES[0]
        self._round_pct = 0
        self._topmost = True
        self.chips = []
        self._q = queue.Queue()

        self._init_window()
        self._pick_icon_font()
        self._build_ui()
        self._bind_events()
        self._app_info = AppInfoBar(self)
        self._apply_topmost(self._topmost)
        self.root.after(40, self._post_show)
        self.root.after(30, self._poll_queue)

    # ---------- 窗口外壳 ----------
    def _init_window(self):
        self.root.overrideredirect(True)
        self.root.configure(bg=BG)
        # 默认贴屏幕右侧打开（右缘留白 340，展开面板时无需再左移夹紧）
        x = self._screen_w() - WIN_W - px(340)
        y = px(160)
        x = min(max(x, 0), max(0, self._screen_w() - WIN_W))
        y = min(max(y, 0), max(0, self._screen_h() - WIN_H))
        self.root.geometry(f"{WIN_W}x{WIN_H}+{x}+{y}")
        self.root.resizable(False, False)
        self.root.title(APP_TITLE)
        ico = resource_path("app.ico")
        if os.path.exists(ico):
            try:
                self.root.iconbitmap(ico)
            except Exception:
                pass

    @staticmethod
    def _screen_w():
        try:
            return ctypes.windll.user32.GetSystemMetrics(0)
        except Exception:
            return 1920

    @staticmethod
    def _screen_h():
        try:
            return ctypes.windll.user32.GetSystemMetrics(1)
        except Exception:
            return 1080

    def _pick_icon_font(self):
        """按系统可用字体挑图标字形：Win11 Fluent → Win10 MDL2；都没有时退回矢量绘制。"""
        global ICON_FONT, G_PIN, G_HELP, G_MIN, G_CLOSE
        try:
            families = set(tkfont.families(self.root))
        except Exception:
            families = set()
        if "Segoe Fluent Icons" in families:
            ICON_FONT = "Segoe Fluent Icons"
        elif "Segoe MDL2 Assets" in families:
            ICON_FONT = "Segoe MDL2 Assets"
        else:
            # 系统没有图标字体（精简系统）：清空字形，改走矢量兜底，避免出现方块
            ICON_FONT = "Segoe UI"
            G_PIN = G_HELP = G_MIN = G_CLOSE = ""

    def _post_show(self):
        self._decorate_window()
        self._make_taskbar_window()
        self._set_hd_icons()
        self._draw_app_icon()          # 图标解码延后，先让窗口出现
        self.root.after(60, self._init_dnd)
        # 清理历史残留的解包目录放到后台，数以万计的文件删除不阻塞界面
        threading.Thread(target=_clean_stale_temp, daemon=True).start()
        try:
            self.root.focus_force()
        except Exception:
            pass

    def _hwnd(self):
        h = self.root.winfo_id()
        p = ctypes.windll.user32.GetParent(h)
        return p or h

    def _decorate_window(self):
        try:
            hwnd = self._hwnd()

            class _MARGINS(ctypes.Structure):
                _fields_ = [("l", ctypes.c_int), ("r", ctypes.c_int),
                            ("t", ctypes.c_int), ("b", ctypes.c_int)]

            margins = _MARGINS(1, 1, 1, 1)
            ctypes.windll.dwmapi.DwmExtendFrameIntoClientArea(hwnd, ctypes.byref(margins))
        except Exception:
            pass
        round_window(self.root)

    def _make_taskbar_window(self):
        try:
            user32 = ctypes.windll.user32
            user32.GetWindowLongW.restype = ctypes.c_long
            user32.SetWindowLongW.restype = ctypes.c_long
            hwnd = self._hwnd()
            GWL_EXSTYLE = -20
            WS_EX_APPWINDOW, WS_EX_TOOLWINDOW = 0x00040000, 0x00000080
            ex = user32.GetWindowLongW(hwnd, GWL_EXSTYLE)
            user32.SetWindowLongW(hwnd, GWL_EXSTYLE,
                                  (ex | WS_EX_APPWINDOW) & ~WS_EX_TOOLWINDOW)
        except Exception:
            pass

    def _set_hd_icons(self):
        """按当前 DPI 从多帧 ICO 里取对应尺寸设窗口图标，任务栏 / Alt-Tab 不做位图缩放。"""
        ico = resource_path("app.ico")
        if not os.path.exists(ico):
            return
        try:
            import ctypes.wintypes as wt

            user32 = ctypes.windll.user32
            user32.LoadImageW.argtypes = [wt.HINSTANCE, wt.LPCWSTR, wt.UINT,
                                          ctypes.c_int, ctypes.c_int, wt.UINT]
            user32.LoadImageW.restype = wt.HANDLE
            user32.SendMessageW.argtypes = [wt.HWND, wt.UINT, wt.WPARAM, wt.LPARAM]
            user32.SendMessageW.restype = wt.LPARAM

            targets = []
            inner = self.root.winfo_id()
            wrapped = user32.GetParent(inner)
            targets.append(wrapped or inner)
            if inner != targets[0]:
                targets.append(inner)

            for idx, metric in ((1, 11), (0, 49)):      # ICON_BIG=1 / ICON_SMALL=0
                cx = user32.GetSystemMetrics(metric)     # SM_CXICON / SM_CXSMICON
                cy = user32.GetSystemMetrics(metric + 1)
                if cx <= 0:
                    continue
                hicon = user32.LoadImageW(None, ico, 1, cx, cy, 0x00000010)
                if not hicon:
                    continue
                for hwnd in targets:
                    user32.SendMessageW(hwnd, 0x0080, idx, hicon)   # WM_SETICON
        except Exception:
            pass

    # ---------- 界面 ----------
    def _title_font(self):
        limit = WIN_W - (IBTN_RIGHT + IBTN_STEP * 4) - px(46)
        for size in (10, 9, 8, 7):
            f = tkfont.Font(family=FONT, size=-max(9, px(size * 4 / 3.0)))
            if f.measure(APP_TITLE) <= limit:
                return fs(size)
        return fs(8)

    def _build_ui(self):
        # 标题栏
        self.titlebar = tk.Frame(self.root, bg=BG)
        self.titlebar.place(x=0, y=0, width=WIN_W, height=TITLE_H)

        self.icon_canvas = tk.Canvas(self.titlebar, width=px(20), height=px(20), bg=BG,
                                     highlightthickness=0, bd=0)
        self.icon_canvas.place(x=px(12), y=px(8))

        self.title_label = tk.Label(self.titlebar, text=APP_TITLE, bg=BG, fg=TEXT,
                                    font=self._title_font(), anchor="w")
        self.title_label.place(x=px(40), y=0, height=TITLE_H)

        # 四个图标按钮：统一 28×26，统一系统线性图标
        right = IBTN_RIGHT
        self.btn_close = IconButton(self.titlebar, self._on_close,
                                    glyph=G_CLOSE or None,
                                    painter=None if G_CLOSE else paint_close,
                                    danger=True)
        self.btn_close.place(x=WIN_W - right - IBTN_W, y=(TITLE_H - IBTN_H) // 2)
        right += IBTN_STEP
        self.btn_min = IconButton(self.titlebar, self._minimize,
                                  glyph=G_MIN or None,
                                  painter=None if G_MIN else paint_min)
        self.btn_min.place(x=WIN_W - right - IBTN_W, y=(TITLE_H - IBTN_H) // 2)
        right += IBTN_STEP
        self.btn_help = IconButton(self.titlebar, self.on_help,
                                   glyph=G_HELP or None,
                                   painter=None if G_HELP else paint_help)
        self.btn_help.place(x=WIN_W - right - IBTN_W, y=(TITLE_H - IBTN_H) // 2)
        right += IBTN_STEP
        self.btn_pin = IconButton(self.titlebar, self.on_toggle_top,
                                  glyph=G_PIN or None,
                                  painter=None if G_PIN else paint_pin,
                                  active_fg=ACCENT)
        self.btn_pin.place(x=WIN_W - right - IBTN_W, y=(TITLE_H - IBTN_H) // 2)

        # 预览框
        self.box = tk.Frame(self.root, bg="#ececec", highlightthickness=1,
                            highlightbackground="#b8b8b8")
        self.box.place(x=PREVIEW_X, y=PREVIEW_Y, width=PREVIEW_W, height=PREVIEW_H)
        self.canvas = tk.Canvas(self.box, bg="#ececec", highlightthickness=0, bd=0,
                                cursor="hand2")
        self.canvas.pack(fill="both", expand=True)

        # 上排：生成 / 识别二维码
        self.btn_qr_make = RoundButton(self.root, "生成二维码", self.on_make_qr,
                                       HALF_W, BTN_H, radius=BTN_R, font_size=9)
        self.btn_qr_make.place(x=COL_X, y=QR_Y)
        self.btn_qr_scan = RoundButton(self.root, "识别二维码", self.on_scan_qr,
                                       HALF_W, BTN_H, radius=BTN_R, font_size=9)
        self.btn_qr_scan.place(x=COL_X + HALF_W + BTN_GAP, y=QR_Y)

        # 下排：复制 / 保存
        self.btn_copy = RoundButton(self.root, "复制图片", self.on_copy,
                                    HALF_W, BTN_H, radius=BTN_R, font_size=9)
        self.btn_copy.place(x=COL_X, y=ACT_Y)
        self.btn_save = RoundButton(self.root, "保存图片", self.on_save,
                                    HALF_W, BTN_H, radius=BTN_R, font_size=9)
        self.btn_save.place(x=COL_X + HALF_W + BTN_GAP, y=ACT_Y)

        # 尺寸档位
        for row, keys in enumerate(CHIP_ROWS):
            total = len(keys) * CHIP_W + (len(keys) - 1) * CHIP_GAP
            x0 = COL_X + (COL_W - total) // 2
            y0 = CHIP_ROW1_Y if row == 0 else CHIP_ROW2_Y
            for i, key in enumerate(keys):
                chip = RoundButton(self.root, key, lambda k=key: self._pick_size(k),
                                   CHIP_W, CHIP_H, radius=CHIP_R, font_size=9, chip=True)
                chip.place(x=x0 + i * (CHIP_W + CHIP_GAP), y=y0)
                chip.set_selected(key == self._size_key)
                self.chips.append((key, chip))

        # 圆角滑条
        self.round_label = tk.Label(self.root, text="圆角", bg=BG, fg=STATUS_FG,
                                    font=fs(9), anchor="w")
        self.round_label.place(x=COL_X, y=SLIDER_LABEL_Y, height=px(16))
        self.round_value = tk.Label(self.root, text=f"{self._round_pct}%", bg=BG,
                                    fg=STATUS_FG, font=fs(9), anchor="e")
        self.round_value.place(x=COL_X + COL_W - px(60), y=SLIDER_LABEL_Y,
                               width=px(60), height=px(16))

        self._install_round_slider()

        # 底部：左状态 / 右当前导出尺寸，其下是支持的格式清单
        self.status = tk.Label(self.root, text="", bg=BG, fg=STATUS_FG,
                               font=fs(8), anchor="w")
        self.status.place(x=PREVIEW_X, y=STATUS_Y, width=px(258), height=px(16))

        self.size_info = tk.Label(self.root, text="", bg=BG, fg=MUTED,
                                  font=fs(8), anchor="e")
        self.size_info.place(x=px(280), y=STATUS_Y,
                             width=WIN_W - px(280) - px(16), height=px(16))

        # 生成二维码内嵌面板容器：默认不 place（隐藏）。展开时 text_host 盖住
        # 右列「尺寸档位 + 圆角滑块」区域，ext_host 落在窗口右侧扩展区；
        # 收起时 place_forget，ico 档位与圆角滑块自动恢复可见。
        self._qr_text_host = tk.Frame(self.root, bg=BG)
        self._qr_ext_host = tk.Frame(self.root, bg=BG)

        self._sync_states()
        self._update_size_info()

    def _install_round_slider(self):
        """ttk.Scale + 图片元素：轨道细线、拖拽条为圆形（与弹窗共用样式）。"""
        ensure_round_slider_style()
        self.round_var = tk.DoubleVar(value=float(self._round_pct))
        self._round_sync = False
        self.slider = ttk.Scale(self.root, from_=0, to=50, orient="horizontal",
                                variable=self.round_var, command=self._on_round_change,
                                style=_SLIDER_STYLE, length=COL_W)
        self.slider.place(x=COL_X, y=SLIDER_Y, width=COL_W, height=SLIDER_H)

    def _draw_app_icon(self):
        """标题栏图标与任务栏 / 资源管理器同源：直接取 app.ico 里最接近的帧，不再单独画一套。"""
        side = self.icon_canvas.winfo_width()
        if side <= 1:
            side = px(20)
        im = None
        ico = resource_path("app.ico")
        if os.path.exists(ico):
            try:
                with Image.open(ico) as src:
                    try:
                        cand = sorted(src.ico.sizes())
                    except Exception:
                        cand = [src.size]
                    pick = next((s for s in cand if s[0] >= side), cand[-1])
                    src.size = pick
                    im = src.convert("RGBA")
            except Exception:
                im = None
        if im is None:
            p = resource_path("app.png")
            if not os.path.exists(p):
                return
            try:
                im = Image.open(p).convert("RGBA")
            except Exception:
                return
        if im.size[0] != side:
            im = im.resize((side, side), Image.LANCZOS)
        self._app_icon = ImageTk.PhotoImage(im)
        self.icon_canvas.delete("all")
        self.icon_canvas.create_image(0, 0, image=self._app_icon, anchor="nw")

    # ---------- 事件 ----------
    def _bind_events(self):
        self.canvas.bind("<Configure>", lambda e: self._render_preview())
        self.canvas.bind("<Button-1>", lambda e: self.on_import())
        for w in (self.titlebar, self.title_label, self.icon_canvas):
            w.bind("<Button-1>", self._drag_start)
            w.bind("<B1-Motion>", self._drag_move)

        self.root.bind("<Control-o>", lambda e: self.on_import())
        self.root.bind("<Control-s>", lambda e: self.on_save())
        self.root.bind("<Control-c>", lambda e: self.on_copy())
        self.root.bind("<Control-Return>", lambda e: self._qr_ctrl_enter())
        self.root.bind("<Escape>", lambda e: self._on_close())

    def _init_dnd(self):
        """首帧之后再加载 tkdnd 拖放扩展，缩短窗口出现时间。"""
        global HAS_DND, DND_FILES, DND_TEXT, TkinterDnD
        if HAS_DND:
            return
        try:
            from tkinterdnd2 import DND_FILES as _files
            from tkinterdnd2 import DND_TEXT as _text
            from tkinterdnd2 import TkinterDnD as _dnd
        except Exception:
            return
        try:
            _dnd._require(self.root)
        except Exception:
            _write_log("tkdnd 加载失败，已退回点击选择模式:\n" + traceback.format_exc())
            return
        TkinterDnD, DND_FILES, DND_TEXT = _dnd, _files, _text
        HAS_DND = True
        self._register_dnd()

    def _register_dnd(self):
        if not HAS_DND:
            return
        types = (DND_FILES, DND_TEXT) if DND_TEXT else DND_FILES
        for widget in (self.root, self.box, self.canvas, self.titlebar):
            try:
                widget.drop_target_register(*types)
                widget.dnd_bind("<<Drop>>", self._on_drop)
                widget.dnd_bind("<<DropEnter>>", self._on_drag_enter)
                widget.dnd_bind("<<DropLeave>>", self._on_drag_leave)
            except Exception:
                pass

    def _drag_start(self, e):
        self._drag = (e.x_root - self.root.winfo_x(), e.y_root - self.root.winfo_y())

    def _drag_move(self, e):
        if self._drag:
            self.root.geometry(f"+{e.x_root - self._drag[0]}+{e.y_root - self._drag[1]}")
            # 信息栏拖拽即时跟随，不依赖定时轮询
            bar = getattr(self, "_app_info", None)
            if bar is not None and bar._visible:
                bar._follow_pos()

    def _minimize(self):
        try:
            ctypes.windll.user32.ShowWindow(self._hwnd(), 6)   # SW_MINIMIZE
        except Exception:
            pass

    def _on_close(self):
        _purge_history_files()      # 关闭即清空历史记录与日志，不跨会话保留
        self.root.destroy()

    # ---------- 绘制 ----------
    def _render_preview(self):
        c = self.canvas
        c.delete("all")
        if self.current is None:
            self._draw_drop_hint()
            return
        w = max(c.winfo_width(), px(40))
        h = max(c.winfo_height(), px(40))
        img = self.current.image
        pad = px(14)
        scale = min((w - pad * 2) / img.width, (h - pad * 2) / img.height)
        if img.width <= 128 and not self.current.is_app_package:
            scale = min(scale, 4.0)
        nw, nh = max(1, int(img.width * scale)), max(1, int(img.height * scale))
        shown = img.resize((nw, nh), Image.LANCZOS)
        if self._round_pct:
            shown = round_corners(shown, self._round_pct)
        x0, y0 = (w - nw) // 2, (h - nh) // 2

        cell = max(4, px(8))
        c.create_rectangle(x0, y0, x0 + nw, y0 + nh, fill="#ffffff", outline="")
        for gy in range(0, nh, cell):
            for gx in range(0, nw, cell):
                if ((gx // cell) + (gy // cell)) % 2 == 0:
                    c.create_rectangle(x0 + gx, y0 + gy,
                                       min(x0 + gx + cell, x0 + nw),
                                       min(y0 + gy + cell, y0 + nh),
                                       fill="#e4e4e4", outline="")
        self._photo = ImageTk.PhotoImage(shown)
        c.create_image(x0, y0, image=self._photo, anchor="nw")

    def _draw_drop_hint(self):
        """空态提示：放大后的居中提示 + 紧接其下的三行支持格式。"""
        c = self.canvas
        w = max(c.winfo_width(), px(40))
        h = max(c.winfo_height(), px(40))
        cx, cy = w / 2.0, h / 2.0
        c.create_text(cx, cy - px(42), text="拖拽文件到此处",
                      fill=HINT_MAIN, font=fs(11))
        c.create_text(cx, cy - px(20), text="或点击选择文件",
                      fill=HINT_SUB, font=fs(10))
        self._draw_supported_hint(cx, cy)

    def _draw_supported_hint(self, cx: float, cy: float):
        """居中提示下方两行，左对齐：'支持：' + 应用格式 / 图片格式。"""
        c = self.canvas
        f = tkfont.Font(font=fs(8))
        label = "支持： "
        line1, line2 = APP_FORMATS_TEXT, IMAGE_FORMATS_TEXT
        w_label = f.measure(label)
        block_w = max(w_label + f.measure(line1), f.measure(line2))
        left = cx - block_w / 2.0
        y, step = cy + px(16), px(18)
        c.create_text(left, y, text=label, fill=HINT_MAIN,
                      font=fs(8), anchor="w")
        c.create_text(left + w_label, y, text=line1,
                      fill=HINT_LIST, font=fs(8), anchor="w")
        c.create_text(left, y + step, text=line2,
                      fill=HINT_LIST, font=fs(8), anchor="w")

    # ---------- 拖拽（本地文件 / 网络图片） ----------
    def _on_drag_enter(self, _e):
        self.box.configure(highlightbackground=ACCENT, highlightthickness=2)

    def _on_drag_leave(self, _e):
        self.box.configure(highlightbackground="#b8b8b8", highlightthickness=1)

    def _on_drop(self, event):
        self._on_drag_leave(event)
        if self._qr_expanded:
            self._qr_collapse()
        raw = event.data or ""
        try:
            items = list(self.root.tk.splitlist(raw))
        except Exception:
            items = [raw]

        url = ""
        for item in items:
            for line in str(item).splitlines():
                line = line.strip().strip("{}").strip()
                if not line:
                    continue
                if line.lower().startswith("file:///"):
                    line = line[8:]
                    if len(line) > 2 and line[1] == ":":
                        line = line.replace("/", "\\")
                if URL_RE.match(line):
                    url = url or line
                    continue
                if os.path.isdir(line):
                    self._status("请拖入文件，而不是文件夹", ERR)
                    show_toast(self.root, "无法导入", "拖入的是文件夹，请选择具体文件。", warn=True)
                    return
                if os.path.isfile(line):
                    self.load(line)
                    return
        if url:
            self.load_url(url)
            return
        # 有些浏览器只给纯文本，兜底再匹配一次 URL
        m = re.search(r"https?://\S+", raw)
        if m:
            self.load_url(m.group(0).strip("\"'<>"))
            return
        self._status("拖入的内容无法识别", ERR)
        show_toast(self.root, "无法导入", f"请拖入文件或图片链接。\n支持：{SUPPORTED_TEXT}", warn=True)

    # ---------- 状态 ----------
    def _sync_states(self):
        has_img = self.current is not None
        self.btn_qr_make.set_enabled(True)
        # 无图片 / 应用包时仍可用：会转入 1:1 截屏识别
        self.btn_qr_scan.set_enabled(True)
        self.btn_copy.set_enabled(has_img)
        self.btn_save.set_enabled(has_img)

        native = set(self.current.native_sizes) if has_img else set()
        for key, chip in self.chips:
            chip.set_accent(key != "原始" and int(key) in native)

    def on_import(self):
        if self._busy:
            return
        if self._qr_expanded:
            self._qr_collapse()
        initial = self.cfg.get("last_dir") or os.path.expanduser("~")
        path = filedialog.askopenfilename(title="选择文件", initialdir=initial,
                                          filetypes=FILETYPES)
        if path:
            self.load(path)

    def load(self, path: str):
        if self._busy:
            return
        self._busy = True
        self._status(f"正在解析 {os.path.basename(path)} …", STATUS_FG)
        threading.Thread(target=self._worker, args=(path,), daemon=True).start()

    def load_url(self, url: str):
        if self._busy:
            return
        self._busy = True
        self._status(f"正在获取网络图片 {url[:60]} …", STATUS_FG)
        threading.Thread(target=self._url_worker, args=(url,), daemon=True).start()

    def _worker(self, path: str):
        try:
            result = extract_icon(path)
            info = None
            if result.is_app_package:
                try:
                    from icon_extract import read_app_info

                    info = read_app_info(path)
                except Exception:
                    info = None
            self._q.put((self._on_ok, path, result, info))
        except ExtractError as exc:
            self._q.put((self._on_fail, path, str(exc)))
        except Exception as exc:  # pragma: no cover
            self._q.put((self._on_fail, path, f"{type(exc).__name__}: {exc}"))

    def _url_worker(self, url: str):
        try:
            from icon_extract import extract_image_bytes

            data = fetch_image_bytes(url)
            result = extract_image_bytes(data, url)
            self._q.put((self._on_net_ok, url, result))
        except ExtractError as exc:
            self._q.put((self._on_fail, url, str(exc)))
        except Exception as exc:  # pragma: no cover
            self._q.put((self._on_fail, url, f"{type(exc).__name__}: {exc}"))

    def _poll_queue(self):
        try:
            while True:
                fn, *args = self._q.get_nowait()
                fn(*args)
        except queue.Empty:
            pass
        except Exception:
            _write_log(traceback.format_exc())
        finally:
            try:
                self.root.after(30, self._poll_queue)
            except Exception:
                pass

    def _finish_load(self, result, label: str, stem: str):
        self._busy = False
        self.current = result
        self._save_stem = stem or "icon"
        self._qr_save_token = None
        self._qr_svg = None
        bar = getattr(self, "_app_info", None)
        if bar is not None:
            bar.clear()
        self._sync_states()
        self._render_preview()
        self._update_size_info()
        self._status(f"{label}   {result.kind} {result.width}×{result.height}", STATUS_FG)

    def _on_ok(self, path: str, result, info=None):
        self.current_path = path
        self.cfg["last_dir"] = os.path.dirname(path)
        stem = os.path.splitext(os.path.basename(path))[0]
        self._finish_load(result, os.path.basename(path), stem)
        bar = getattr(self, "_app_info", None)
        if bar is not None:
            bar.show(info) if info else bar.clear()

    def _on_net_ok(self, url: str, result):
        self.current_path = ""
        self._finish_load(result, f"网络图片 · {url_stem(url)}", url_stem(url))

    def _on_fail(self, path: str, msg: str):
        self._busy = False
        self._status(f"导入失败：{msg}", ERR)
        body = msg
        if "不支持的文件格式" in msg:
            body = f"{msg}\n支持：{SUPPORTED_TEXT}"
        show_toast(self.root, "无法导入", body, warn=True)

    # ---------- 尺寸 / 圆角 ----------
    def _pick_size(self, key: str):
        self._size_key = key
        for k, chip in self.chips:
            chip.set_selected(k == key)
        self.cfg["size"] = key
        self._update_size_info()

    def _update_size_info(self):
        """右下角常驻显示当前档位实际导出尺寸。"""
        key = self._size_key
        res = self.current
        if key == "原始":
            if res is not None:
                text = f"导出尺寸  原始 {res.width} × {res.height}"
            else:
                text = "导出尺寸  原始"
        else:
            text = f"导出尺寸  {key} × {key}"
        try:
            self.size_info.configure(text=text)
        except Exception:
            pass

    def _target_size(self):
        return None if self._size_key == "原始" else int(self._size_key)

    def _on_round_change(self, value):
        if self._round_sync:
            return
        try:
            v = int(round(float(value)))
        except Exception:
            return
        v = max(0, min(50, v))
        if v == self._round_pct:
            return
        self._round_pct = v
        self.round_value.configure(text=f"{v}%")
        self.cfg["round"] = v
        if self.current is not None:
            self._render_preview()

    # ---------- 导出合成 ----------
    def _compose(self, size, for_ico: bool):
        res = self.current
        native = res.native_for(size)
        if native is not None:
            base = native
        elif size is None:
            base = res.image
        else:
            base = fit_within(res.image, size)

        if for_ico:
            sq = pad_square(base)
            target = int(size) if size else min(256, max(sq.size))
            target = max(16, min(target, 256))
            if sq.size != (target, target):
                sq = sq.resize((target, target), Image.LANCZOS)
            base = sq

        if self._round_pct:
            base = round_corners(base, self._round_pct)

        exact = bool(native is not None and native.size == base.size)
        return base, exact

    # ---------- 动作 ----------
    def on_copy(self):
        if not self.current:
            return
        try:
            img, _exact = self._compose(self._target_size(), for_ico=False)
            copy_image_to_clipboard(img)
            self._status(f"已复制 PNG（含透明通道）   {img.width}×{img.height}", STATUS_FG)
        except ExtractError as exc:
            self._status(str(exc), ERR)
        except Exception as exc:
            self._status(f"复制失败：{exc}", ERR)

    def on_toggle_top(self):
        self._apply_topmost(not self._topmost)
        self._status("窗口已置顶" if self._topmost else "已取消置顶", STATUS_FG)

    def _apply_topmost(self, on: bool):
        self._topmost = bool(on)
        try:
            self.root.attributes("-topmost", self._topmost)
        except Exception:
            pass
        self.btn_pin.set_active(self._topmost)
        bar = getattr(self, "_app_info", None)
        if bar is not None:
            bar.sync_topmost(self._topmost)

    def on_save(self):
        if not self.current:
            return
        last_dir = (self.cfg.get("save_dir") or self.cfg.get("last_dir")
                    or os.path.expanduser("~"))
        # 仅当当前图片仍是「生成二维码」那次结果时：默认 PNG / 可选 SVG；
        # 任何后续导入 / 拖拽 / 网络图片等操作替换 current 后恢复默认 ICO + 备选 PNG。
        qr_state = (self._qr_save_token is not None
                    and self._qr_save_token is self.current)
        if qr_state:
            stem = datetime.now().strftime("qrcode_%Y%m%d_%H%M%S")
            default_ext = ".png"
            filetypes = [("PNG 图片", "*.png"), ("SVG 矢量图", "*.svg")]
        else:
            stem = self._save_stem or "icon"
            default_ext = ".ico"
            filetypes = [("ICO 图标", "*.ico"), ("PNG 图片", "*.png")]
        path = filedialog.asksaveasfilename(
            title="保存图片", initialdir=last_dir, initialfile=stem,
            defaultextension=default_ext, filetypes=filetypes)
        if not path:
            return
        ext = os.path.splitext(path)[1].lower()
        if ext == ".svg" and not qr_state:
            ext, path = ".png", os.path.splitext(path)[0] + ".png"
        if ext not in (".png", ".ico", ".svg"):
            ext = default_ext
            path += default_ext
        size = self._target_size()
        try:
            if qr_state and ext == ".svg":
                svg = self._qr_svg
                if not svg:
                    show_toast(self.root, "无法导出 SVG",
                               "请重新生成二维码后再导出。", warn=True)
                    return
                with open(path, "w", encoding="utf-8") as fh:
                    fh.write(svg)
                self._status("已保存 SVG 矢量二维码", STATUS_FG)
            elif qr_state and ext == ".png":
                # 二维码按弹窗参数原样导出，不受主界面尺寸档位 / 圆角影响
                img = self.current.image
                img.save(path, format="PNG")
                self._status(f"已保存 PNG   {img.width}×{img.height}", STATUS_FG)
            elif ext == ".png":
                img, exact = self._compose(size, for_ico=False)
                img.save(path, format="PNG")
                self._status(f"已保存 PNG   {img.width}×{img.height}"
                             f"{'   原始资源' if exact else '   缩放'}", STATUS_FG)
            else:
                img, exact = self._compose(size, for_ico=True)
                img.save(path, format="ICO", sizes=[(img.width, img.height)])
                self._status(f"已保存 ICO   {img.width}×{img.height}"
                             f"{'   原始资源' if exact else '   缩放'}", STATUS_FG)
            self.cfg["save_dir"] = os.path.dirname(path)
        except Exception as exc:
            messagebox.showerror("保存失败", str(exc), parent=self.root)

    # ---------- 二维码（内嵌面板，不再弹窗） ----------
    def _qr_clipboard_prefill(self):
        t = read_clipboard_text()
        return "" if len(t) > 400 else t

    def _qr_ctrl_enter(self):
        if self._qr_panel is not None:
            self._qr_panel._ok()

    def _qr_expand(self):
        """展开：右列下半区换文本框，窗口向右扩展出二维码配置区。"""
        if self._qr_expanded:
            return
        self._qr_expanded = True
        x, y = self.root.winfo_x(), self.root.winfo_y()
        sw = self._screen_w()
        if x + QR_W > sw:
            x = max(0, sw - QR_W)
        # 再次展开前清掉上一轮面板控件，避免叠加
        for host in (self._qr_text_host, self._qr_ext_host):
            for child in host.winfo_children():
                try:
                    child.destroy()
                except Exception:
                    pass
        bottom = SLIDER_Y + SLIDER_H
        self._qr_text_host.place(x=COL_X, y=CHIP_ROW1_Y, width=COL_W,
                                 height=bottom - CHIP_ROW1_Y)
        self._qr_ext_host.place(x=EX_X, y=0, width=EXT_W, height=WIN_H)
        # 扩展区后创建、默认盖在标题栏之上，需找回层级，窗口按钮才可见可点
        self.titlebar.lift()
        self.btn_qr_make.set_primary(True)
        self._qr_panel = QRPanel(self, self._qr_text_host,
                                 self._qr_ext_host, state=self._qr_state)
        self.root.geometry(f"{QR_W}x{WIN_H}+{x}+{y}")
        self._apply_frame_width(QR_W)
        self._status("二维码配置：参数即时预览", STATUS_FG)

    def _qr_collapse(self):
        """收起：隐藏扩展区，右列恢复 ico 尺寸档位 + 圆角滑块。"""
        if not self._qr_expanded:
            return
        self._qr_expanded = False
        x, y = self.root.winfo_x(), self.root.winfo_y()
        panel = self._qr_panel
        if panel is not None:
            try:
                self._qr_state = panel.state()
            except Exception:
                pass
            panel.close()
        self._qr_panel = None
        self._qr_text_host.place_forget()
        self._qr_ext_host.place_forget()
        self.root.geometry(f"{WIN_W}x{WIN_H}+{x}+{y}")
        self._apply_frame_width(WIN_W)
        self.btn_qr_make.set_primary(False)
        self._status("已收起二维码配置", STATUS_FG)

    def _apply_frame_width(self, w):
        """标题栏、右上角按钮、底部导出尺寸信息随窗口宽度联动。"""
        self.titlebar.place(x=0, y=0, width=w, height=TITLE_H)
        right = IBTN_RIGHT
        for btn in (self.btn_close, self.btn_min, self.btn_help, self.btn_pin):
            btn.place(x=w - right - IBTN_W, y=(TITLE_H - IBTN_H) // 2)
            right += IBTN_STEP
        # 导出尺寸贴当前窗口最右侧：展开时移到扩展区底部右端（需盖在扩展框架之上）
        if w > WIN_W:
            self.size_info.place_configure(x=EX_X, width=w - EX_X - px(16))
            self.size_info.lift()
        else:
            self.size_info.place_configure(x=px(280),
                                           width=WIN_W - px(280) - px(16))
        # 提示气泡同样贴右下角（Configure 事件时机不稳，这里显式联动）
        if Toast._live is not None:
            Toast._live._reposition()

    def on_make_qr(self):
        if ensure_qr_make() is None:
            show_toast(self.root, "无法生成二维码", "二维码生成组件未加载。", warn=True)
            return
        if self._qr_expanded:
            self._qr_collapse()
            return
        self._qr_expand()

    def _qr_live(self, text, params=None):
        self._qr_done(text, params, live=True)

    def _qr_fail(self, msg, live):
        first = (msg or "生成失败").splitlines()[0]
        self._status(first, ERR)
        if not live:
            show_toast(self.root, "无法生成二维码", msg, warn=True)

    def _qr_done(self, text: str, params=None, live=False):
        p = params or {}

        def ci(key, lo, hi, default):
            try:
                return max(lo, min(hi, int(p.get(key, default))))
            except Exception:
                return default

        size = ci("size", QR_SIZE_MIN, QR_SIZE_MAX, 500)
        border = ci("border", QR_BORDER_MIN, QR_BORDER_MAX, QR_BORDER_DEFAULT)
        ecc = p.get("ecc") if p.get("ecc") in QR_ECC_KEYS else "M"
        transparent = bool(p.get("transparent"))
        bg = p.get("bg") or "#ffffff"
        logo = p.get("logo")
        logo_png = p.get("logo_png")
        try:
            img = make_qr_image(text, target=size, border=border, ecc=ecc,
                                transparent=transparent, bg=bg, logo=logo)
            svg = make_qr_svg(text, target=size, border=border, ecc=ecc,
                              transparent=transparent, bg=bg,
                              logo_png=logo_png)
        except ExtractError as exc:
            self._qr_fail(str(exc), live)
            return
        except Exception as exc:
            self._qr_fail(f"{type(exc).__name__}: {exc}", live)
            return

        bar = getattr(self, "_app_info", None)
        if bar is not None:
            bar.clear()
        self.current = IconResult(img, "IMAGE", "生成的二维码", [img])
        self.current_path = ""
        self._save_stem = "qrcode"
        self._qr_save_token = self.current
        self._qr_svg = svg
        self._sync_states()
        self._render_preview()
        self._update_size_info()
        extra = f"   {ecc} 级纠错"
        if transparent:
            extra += " · 透明背景"
        if logo is not None:
            extra += " · 中心 Logo"
        self._status(f"已生成二维码   {img.width}×{img.height}{extra}   "
                     f"{len(text)} 字符", STATUS_FG)

    def on_scan_qr(self):
        if ensure_qr_scan() is None:
            show_toast(self.root, "无法识别二维码", "二维码识别组件未加载。", warn=True)
            return

        # 1) 已有可识别图片（非应用包）：直接识别，仅接受二维码
        if self.current is not None and not self.current.is_app_package:
            try:
                hits = decode_barcodes(self.current.image)
            except ExtractError as exc:
                show_toast(self.root, "无法识别二维码", str(exc), warn=True)
                return
            except Exception as exc:
                show_toast(self.root, "无法识别二维码",
                           f"{type(exc).__name__}: {exc}", warn=True)
                return
            qr_hits = self._qr_only(hits)
            if qr_hits:
                self._accept_barcodes(qr_hits)
                return
            if hits:
                self._status("图中未识别到二维码", ERR)
                show_toast(self.root, "未识别到二维码",
                           "当前图片只包含其他类型条码；本工具仅识别二维码。",
                           warn=True)
                return

        # 2) 初始无图片 / 应用包 / 图中未识别到：转为 1:1 截屏识别
        self._status("截屏识别：拖拽框选 1:1 区域，右键取消", STATUS_FG)
        self.btn_qr_scan.set_primary(True)
        ScreenCaptureQR(self.root, on_done=self._capture_done,
                        on_cancel=self._capture_cancel)

    def _capture_cancel(self):
        self.btn_qr_scan.set_primary(False)
        self._status("已取消截屏识别", STATUS_FG)

    def _capture_done(self, img):
        self.btn_qr_scan.set_primary(False)
        self._status("截屏识别中…", STATUS_FG)
        try:
            hits = decode_barcodes(img)
        except ExtractError as exc:
            show_toast(self.root, "无法识别二维码", str(exc), warn=True)
            return
        except Exception as exc:
            show_toast(self.root, "无法识别二维码",
                       f"{type(exc).__name__}: {exc}", warn=True)
            return
        qr_hits = self._qr_only(hits)
        if not qr_hits:
            if hits:
                self._status("未在截屏中识别到二维码", ERR)
                show_toast(self.root, "未识别到二维码",
                           "截屏区域中只有其他类型条码；本工具仅识别二维码。",
                           warn=True)
            else:
                self._status("未在截屏中识别到二维码", ERR)
                show_toast(self.root, "未识别到二维码",
                           "截屏区域中没有检测到二维码，可重新框选再试。",
                           warn=True)
            return
        self._accept_barcodes(qr_hits)

    @staticmethod
    def _qr_only(hits):
        return [(text, fmt) for text, fmt in hits if fmt == "QR Code"]

    def _accept_qr_text(self, text: str, fmt: str = "QR Code"):
        """兼容单结果调用。"""
        self._accept_barcodes([(text, fmt)])

    def _accept_barcodes(self, hits):
        """多码批量：合并复制到剪贴板，链接自动打开。"""
        text = "\n".join(t for t, _fmt in hits)
        try:
            copy_text_to_clipboard(text)
        except Exception:
            pass
        label = "二维码" if len(hits) == 1 else f"{len(hits)} 个二维码"
        self._status(f"已复制 {label} 内容   {len(text)} 字符", STATUS_FG)
        first = hits[0][0].strip()
        if URL_RE.match(first):
            self.root.after(200, lambda t=first: self._open_url(t))
            show_toast(self.root, "已复制到剪贴板，并已打开链接", text[:400])
        else:
            show_toast(self.root, f"已复制 {label} 到剪贴板", text[:400])

    @staticmethod
    def _open_url(url: str):
        try:
            if url.lower().startswith("www."):
                url = "http://" + url
            webbrowser.open(url)
        except Exception:
            pass

    # ---------- 帮助 ----------
    def on_help(self):
        dlg = self._help_dlg
        if dlg is not None:
            if dlg.exists():
                dlg.lift()
                return
            self._help_dlg = None
        self._help_dlg = HelpDialog(self.root, on_closed=self._help_closed)

    def _help_closed(self):
        self._help_dlg = None

    def _status(self, text: str, color: str = STATUS_FG):
        self.status.configure(text=text, fg=color)
        # 状态文字变长变短都会挪动左下角「应用信息 ▸」入口，这里跟着重新贴位
        bar = getattr(self, "_app_info", None)
        if bar is not None:
            bar._sync_toggle()


# --------------------------------------------------------------------------- #
LOG_PATH = os.path.join(tempfile.gettempdir(), f"{APP_NAME}_last_error.log")


def _write_log(text: str) -> None:
    try:
        with open(LOG_PATH, "w", encoding="utf-8") as fh:
            fh.write(text)
    except Exception:
        pass


def _create_root():
    return tk.Tk()


def main():
    if not acquire_single_instance():
        activate_existing_window()
        return
    _purge_history_files()       # 启动即清掉上次的配置与错误日志
    try:
        root = _create_root()
        app = IconExtractorApp(root)
        if len(sys.argv) > 1:
            arg = sys.argv[1]
            if os.path.isfile(arg):
                root.after(120, lambda: app.load(arg))
            elif URL_RE.match(arg):
                root.after(120, lambda: app.load_url(arg))
        root.mainloop()
    except Exception:
        tb = traceback.format_exc()
        _write_log(tb)
        try:
            messagebox.showerror("启动失败", tb[-1200:] + "\n\n日志：" + LOG_PATH)
        except Exception:
            pass


if __name__ == "__main__":
    main()
