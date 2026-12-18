# -*- coding: utf-8 -*-
"""
icon_extract.py  -  APK / IPA / EXE 图标提取核心引擎

支持：
  * APK / APKS / XAPK / APKM  ->  res/mipmap-* 里的 launcher 图标，自动处理 adaptive-icon(XML) 前景+背景合成
  * IPA                       ->  Info.plist 的 CFBundleIcons / CFBundleIconName，挑最大尺寸
  * EXE                       ->  直接解析 PE 的 RT_GROUP_ICON 资源（无损，含 256x256 PNG 条目），
                                 失败时回退 PrivateExtractIcons
  * ICO                       ->  全帧收集
  * 普通图片                  ->  PNG / JPG / WEBP / BMP / TIFF

Windows 侧只认 exe 与 ico 两种原生图标格式：dll / scr / cpl / ocx / sys 等一律拒绝；
gif 也不在支持范围（避免动图取首帧造成误解）。

每个结果都带 variants：{边长: 原始位图}，导出时优先取原始资源，缺失才缩放。
对外主要暴露：extract_icon(path) -> IconResult
"""
from __future__ import annotations

import io
import math
import os
import plistlib
import re
import struct
import sys
import zipfile
import zlib

from PIL import Image, ImageDraw, ImageOps

try:                                  # 同目录模块，打包与源码运行都能吃到
    import arsc
except Exception:                     # pragma: no cover - 极端情况下退化为名字启发式
    arsc = None

try:
    import cfb
except Exception:                     # pragma: no cover
    cfb = None

IMAGE_EXTS = (".png", ".webp", ".jpg", ".jpeg", ".bmp",
              ".tif", ".tiff", ".jfif", ".jpe")
SVG_EXTS = (".svg", ".svgz")

APP_FORMATS_TEXT = "apk / ipa / exe / dll / msi / ico"
IMAGE_FORMATS_TEXT = "png / jpg / webp / bmp / tif / svg"
SUPPORTED_TEXT = APP_FORMATS_TEXT + " / " + IMAGE_FORMATS_TEXT

DENSITY = {"ldpi": 120, "mdpi": 160, "hdpi": 240, "xhdpi": 320, "xxhdpi": 480, "xxxhdpi": 640}

# Windows 侧支持 exe / dll（PE 里带 RT_GROUP_ICON 的），以及 MSI 安装包内嵌图标
PE_EXT = {".exe", ".dll"}
ARCHIVE_EXT = {".apk", ".apks", ".xapk", ".apkm", ".ipa"}
MSI_EXT = {".msi"}
BLOCKED_EXT = {".gif", ".scr", ".cpl", ".ocx", ".mun", ".pyd", ".sys", ".efi"}


class ExtractError(Exception):
    """可直接展示给用户的错误。"""


class IconResult:
    __slots__ = ("image", "kind", "source", "width", "height", "variants")

    def __init__(self, image: Image.Image, kind: str, source: str, variants=None):
        self.image = image
        self.kind = kind
        self.source = source
        self.width, self.height = image.size
        self.variants = {}
        for img in (variants or []):
            if img is None:
                continue
            self.variants[max(img.size)] = img
        self.variants.setdefault(max(image.size), image)

    def native_for(self, size):
        """返回该边长的原始位图；没有则返回 None（调用方自行缩放）。"""
        if size is None:
            return self.variants[max(self.variants)]
        return self.variants.get(int(size))

    @property
    def native_sizes(self):
        return sorted(self.variants)

    @property
    def is_app_package(self) -> bool:
        return self.kind in ("APK", "IPA", "EXE", "DLL", "MSI")

    def __repr__(self) -> str:  # pragma: no cover
        return f"<IconResult {self.kind} {self.width}x{self.height} {self.source}>"


# --------------------------------------------------------------------------- #
# 类型探测
# --------------------------------------------------------------------------- #
def detect_kind(path: str) -> str:
    ext = os.path.splitext(path)[1].lower()
    try:
        with open(path, "rb") as fh:
            sniff = fh.read(4096)
        head = sniff[:8]
    except OSError as exc:
        raise ExtractError(f"文件无法读取：{exc}") from exc

    # Windows 侧支持 exe / dll / msi / ico，其余可执行类扩展名直接拒绝
    if ext in BLOCKED_EXT:
        raise ExtractError(f"不支持的格式：{ext}")

    # SVG（含 gzip 压缩的 .svgz）：扩展名优先，其次按内容嗅探（无扩展名也能认）
    if ext in SVG_EXTS:
        return "SVG"
    if head[:2] == b"\x1f\x8b":               # gzip：解出头部再嗅探
        try:
            import gzip as _gz
            sniff = _gz.decompress(sniff)
        except Exception:
            pass
    try:
        import svg_extract as _svg
        if _svg.looks_like_svg(sniff):
            return "SVG"
    except Exception:
        pass

    if head[:8] == b"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1":
        return "MSI"                       # OLE 复合文档：MSI 安装包

    if head[:2] == b"MZ":
        return "DLL" if ext == ".dll" else "EXE"

    if head[:4] == b"PK\x03\x04":
        try:
            with zipfile.ZipFile(path) as zf:
                names = zf.namelist()
        except zipfile.BadZipFile as exc:
            raise ExtractError("压缩包已损坏或不是标准 ZIP") from exc
        if any(n == "AndroidManifest.xml" or n.endswith("/AndroidManifest.xml") for n in names):
            return "APK"
        if any(n.startswith("Payload/") or "/Payload/" in n for n in names):
            return "IPA"
        if any(n.lower().endswith(".apk") for n in names):
            return "APK"
        if ext in (".ipa",):
            return "IPA"
        raise ExtractError("普通 ZIP 包：未找到 AndroidManifest.xml 或 Payload/ 目录")

    if ext in MSI_EXT:
        return "MSI"
    if ext == ".ico":
        return "ICO"
    if ext in PE_EXT:
        return "DLL" if ext == ".dll" else "EXE"
    if ext in ARCHIVE_EXT:
        return "APK" if ext != ".ipa" else "IPA"
    if ext in IMAGE_EXTS:
        return "IMAGE"
    if ext in BLOCKED_EXT or head[:4] == b"GIF8":
        raise ExtractError(f"不支持的格式：{ext or 'gif'}")

    # 扩展名不认识：再试一次按图片解码（少数文件没有扩展名）
    try:
        with Image.open(path) as im:
            if (getattr(im, "format", "") or "").upper() == "GIF":
                raise ExtractError("不支持 gif 格式")
            im.verify()
        return "IMAGE"
    except ExtractError:
        raise
    except Exception:
        pass
    raise ExtractError(f"不支持的文件格式：{ext or '无扩展名'}")


def extract_icon(path: str) -> IconResult:
    path = os.path.abspath(path)
    if not os.path.isfile(path):
        raise ExtractError("文件不存在")
    kind = detect_kind(path)

    if kind == "APK":
        img, variants, src = extract_apk(path)
    elif kind == "IPA":
        img, variants, src = extract_ipa(path)
    elif kind == "ICO":
        img, variants, src = extract_ico(path)
    elif kind == "MSI":
        img, variants, src = extract_msi(path)
    elif kind == "SVG":
        from svg_extract import extract_svg
        img, variants, src = extract_svg(path)
    elif kind == "IMAGE":
        img, variants, src = extract_image(path)
    else:
        img, variants, src = extract_pe_icon(path)

    if img is None:
        raise ExtractError("没有在该文件中找到图标资源")
    return IconResult(img, kind, src, variants)


# --------------------------------------------------------------------------- #
# 通用工具
# --------------------------------------------------------------------------- #
def _decode_cgbi_png(data: bytes):
    """Apple 优化过的 PNG（带 CgBI 块：BGRA + 预乘 alpha），Pillow 打不开，这里自己解。

    iOS 打包出来的 AppIcon 基本都是这种，属于 IPA 侧最容易踩的坑。
    """
    try:
        if data[:8] != b"\x89PNG\r\n\x1a\n" or b"CgBI" not in data[:64]:
            return None
        pos = 8
        width = height = bit_depth = color_type = 0
        idat = bytearray()
        while pos + 8 <= len(data):
            (length,) = struct.unpack(">I", data[pos:pos + 4])
            ctype = data[pos + 4:pos + 8]
            body = data[pos + 8:pos + 8 + length]
            pos += 12 + length
            if ctype == b"IHDR":
                width, height, bit_depth, color_type = struct.unpack(">IIBB", body[:10])
            elif ctype == b"IDAT":
                idat += body
            elif ctype == b"IEND":
                break
        if width <= 0 or height <= 0 or bit_depth != 8 or color_type not in (2, 6):
            return None
        bpp = 4 if color_type == 6 else 3
        try:
            raw = zlib.decompress(bytes(idat))
        except zlib.error:
            # CgBI 的 IDAT 是裸 deflate（没有 zlib 头）
            raw = zlib.decompressobj(-15).decompress(bytes(idat))
        stride = width * bpp
        out = bytearray(height * stride)
        prev = bytearray(stride)
        src = raw
        p = 0
        for y in range(height):
            if p >= len(src):
                return None
            filt = src[p]
            p += 1
            line = bytearray(src[p:p + stride])
            if len(line) < stride:
                return None
            p += stride
            if filt == 1:
                for i in range(bpp, stride):
                    line[i] = (line[i] + line[i - bpp]) & 0xFF
            elif filt == 2:
                for i in range(stride):
                    line[i] = (line[i] + prev[i]) & 0xFF
            elif filt == 3:
                for i in range(stride):
                    a = line[i - bpp] if i >= bpp else 0
                    line[i] = (line[i] + ((a + prev[i]) >> 1)) & 0xFF
            elif filt == 4:
                for i in range(stride):
                    a = line[i - bpp] if i >= bpp else 0
                    b = prev[i]
                    c = prev[i - bpp] if i >= bpp else 0
                    pp = a + b - c
                    pa, pb, pc = abs(pp - a), abs(pp - b), abs(pp - c)
                    if pa <= pb and pa <= pc:
                        pr = a
                    elif pb <= pc:
                        pr = b
                    else:
                        pr = c
                    line[i] = (line[i] + pr) & 0xFF
            out[y * stride:(y + 1) * stride] = line
            prev = line

        img = Image.frombytes("RGB" if bpp == 3 else "RGBA", (width, height),
                              bytes(out), "raw", "BGR" if bpp == 3 else "BGRA")
        if bpp == 4 and width * height <= 512 * 512:
            # 取消预乘（大图跳过：只影响抗锯齿边缘的亮度，肉眼几乎无感）
            buf = bytearray(img.tobytes())
            for i in range(0, len(buf), 4):
                alpha = buf[i + 3]
                if 0 < alpha < 255:
                    buf[i] = min(255, buf[i] * 255 // alpha)
                    buf[i + 1] = min(255, buf[i + 1] * 255 // alpha)
                    buf[i + 2] = min(255, buf[i + 2] * 255 // alpha)
            img = Image.frombytes("RGBA", (width, height), bytes(buf))
        return img
    except Exception:
        return None


def _image_size(data: bytes):
    try:
        with Image.open(io.BytesIO(data)) as im:
            return im.size
    except Exception:
        img = _decode_cgbi_png(data)
        return img.size if img is not None else None


def _load_image(data: bytes):
    try:
        with Image.open(io.BytesIO(data)) as im:
            return im.convert("RGBA")
    except Exception:
        return _decode_cgbi_png(data)


def _strip_scale(name: str) -> str:
    """AppIcon60x60@3x -> AppIcon60x60"""
    stem = name.rsplit(".", 1)[0]
    return re.sub(r"@\d+x$", "", stem, flags=re.I)


# --------------------------------------------------------------------------- #
# APK
# --------------------------------------------------------------------------- #
def extract_apk(path: str):
    with zipfile.ZipFile(path) as zf:
        names = zf.namelist()
        if "AndroidManifest.xml" not in names:
            inner = [n for n in names if n.lower().endswith(".apk")]
            if inner:
                # XAPK / APKS / APKM：外部是壳，真正的清单和图标在内层 APK 里
                best = _pick_inner_apk(zf, inner)
                data = zf.read(best)
                with zipfile.ZipFile(io.BytesIO(data)) as sub:
                    img, variants, src = _extract_apk_zip(sub)
                return img, variants, f"{best} → {src}"
        return _extract_apk_zip(zf)


def _pick_inner_apk(zf: zipfile.ZipFile, inner):
    """在分卷里挑出 base：优先「清单里声明了图标」的那个，其次体积最大。"""
    ranked = sorted(inner, key=lambda n: zf.getinfo(n).file_size, reverse=True)
    best, best_score = ranked[0], -1
    for name in ranked[:4]:
        score = 0
        try:
            data = zf.read(name)
            with zipfile.ZipFile(io.BytesIO(data)) as sub:
                if "AndroidManifest.xml" in sub.namelist():
                    score += 4
                    if _app_icon_refs(sub):
                        score += 6
        except Exception:
            score = 0
        if score > best_score:
            best, best_score = name, score
    return best


# --------------------------------------------------------------------------- #
# APK 图标：按资源 ID 精确解析（资源混淆包也有效）
# --------------------------------------------------------------------------- #
DENSITY_NAME = {0: "默认", 120: "ldpi", 160: "mdpi", 240: "hdpi",
                320: "xhdpi", 480: "xxhdpi", 640: "xxxhdpi",
                0xFFFE: "anydpi", 0xFFFF: "nodpi"}

ICON_NAME_HINTS = ("ic_launcher", "ic_launcher_round", "ic_launcher_foreground",
                   "app_icon", "appicon", "ic_app", "icon", "logo")


def _load_arsc(zf: zipfile.ZipFile):
    """读 resources.arsc；没有或不认识就返回 None（回落到启发式扫描）。"""
    if arsc is None:
        return None
    try:
        data = zf.read("resources.arsc")
    except (KeyError, OSError):
        return None
    try:
        return arsc.ArscTable.parse(data)
    except Exception:
        return None


def _rid_from_value(table, value):
    """把 android:icon 的写法统一成资源 ID：@0x7f0f0000 / @mipmap/ic_launcher / ic_launcher。"""
    text = (value or "").strip()
    if not text:
        return 0
    m = re.match(r"^@?0x([0-9a-fA-F]{6,8})$", text)
    if m:
        return int(m.group(1), 16)
    if text.startswith("@"):
        text = text[1:]
    if "/" in text:
        text = text.split("/", 1)[1]
    return table.find_by_name(text) if table is not None else 0


def _app_icon_refs(zf: zipfile.ZipFile):
    """AndroidManifest.xml 里 application 的 icon / roundIcon 原始值。"""
    try:
        data = zf.read("AndroidManifest.xml")
    except KeyError:
        return []
    try:
        elems = (_text_manifest_elements(data) if data[:1] == b"<"
                 else _axml_elements(data))
    except Exception:
        return []
    for tag, attrs in elems:
        if tag == "application":
            return [attrs[k] for k in ("icon", "roundIcon") if attrs.get(k)]
    return []


def _apk_icon_rids(zf: zipfile.ZipFile, table):
    """按可信度排列的候选资源 ID：清单声明 → 常见图标资源名 → 全部 mipmap 位图。"""
    rids = []
    for ref in _app_icon_refs(zf):
        rid = _rid_from_value(table, ref)
        if rid and rid not in rids:
            rids.append(rid)
    for name in ICON_NAME_HINTS:
        rid = table.find_by_name(name)
        if rid and rid not in rids:
            rids.append(rid)
    for rid in _mipmap_rids(table):
        if rid not in rids:
            rids.append(rid)
    return rids


def _mipmap_rids(table):
    """清单没写图标（少数游戏 / 混淆包）时，mipmap 类型里的位图几乎只有启动图标。"""
    scored = []
    for pkg in table.packages.values():
        for (type_id, entry_id), metas in pkg.entries.items():
            if pkg.type_name(type_id).lower() != "mipmap":
                continue
            name = (metas[0].name or "").lower() if metas else ""
            if any(k in name for k in ("notification", "status", "ic_stat",
                                       "foreground", "background")):
                continue
            top = 0
            for entry in metas:
                if entry.complex or entry.value is None:
                    continue
                text = table.text_of(entry.value)
                if not text:
                    continue
                # 不看扩展名：资源可能被改名为 res/4z 这类无扩展名条目
                if text.lower().endswith(".xml"):
                    continue
                top = max(top, entry.density)
            if top:
                scored.append((top, (pkg.id << 24) | (type_id << 16) | entry_id))
    scored.sort(reverse=True)
    return [rid for _dpi, rid in scored[:6]]


def _member(zf: zipfile.ZipFile, name: str):
    try:
        return zf.read(name)
    except KeyError:
        return None


# --------------------------------------------------------------------------- #
# VectorDrawable -> 位图
# 现代 APK 的自适应图标常只给一份矢量前景（<vector> + <path>），没有位图可拿，
# 这里做一个够用的 SVG path 栅格化：折线化曲线 → 按嵌套奇偶填充 → 超采样降采样。
# --------------------------------------------------------------------------- #
_VEC_TOKEN = re.compile(
    r"([MmLlHhVvCcSsQqTtAaZz])|([-+]?(?:\d*\.\d+|\d+)(?:[eE][-+]?\d+)?)")


def _num(value, default=0.0):
    """'432' / '432.0' / '24dp' -> float。"""
    if value is None:
        return default
    m = re.match(r"[-+]?(?:\d*\.\d+|\d+)(?:[eE][-+]?\d+)?", str(value).strip())
    if not m:
        return default
    try:
        return float(m.group(0))
    except ValueError:
        return default


def _vec_arc(pts, cur, rx, ry, rot, large, sweep, end, steps=20):
    """SVG 椭圆弧：端点参数化 -> 圆心参数化后采样。"""
    x1, y1 = cur
    x2, y2 = end
    rx, ry = abs(rx), abs(ry)
    if rx == 0 or ry == 0 or (x1 == x2 and y1 == y2):
        pts.append((x2, y2))
        return
    phi = math.radians(rot)
    cos_p, sin_p = math.cos(phi), math.sin(phi)
    dx2, dy2 = (x1 - x2) / 2.0, (y1 - y2) / 2.0
    x1p = cos_p * dx2 + sin_p * dy2
    y1p = -sin_p * dx2 + cos_p * dy2
    lam = (x1p * x1p) / (rx * rx) + (y1p * y1p) / (ry * ry)
    if lam > 1:
        s = math.sqrt(lam)
        rx, ry = rx * s, ry * s
    num = rx * rx * ry * ry - rx * rx * y1p * y1p - ry * ry * x1p * x1p
    den = rx * rx * y1p * y1p + ry * ry * x1p * x1p
    coef = math.sqrt(max(0.0, num / den)) if den else 0.0
    if large == sweep:
        coef = -coef
    cxp = coef * rx * y1p / ry
    cyp = -coef * ry * x1p / rx
    cx = cos_p * cxp - sin_p * cyp + (x1 + x2) / 2.0
    cy = sin_p * cxp + cos_p * cyp + (y1 + y2) / 2.0

    def angle(ux, uy, vx, vy):
        dot = ux * vx + uy * vy
        norm = math.hypot(ux, uy) * math.hypot(vx, vy)
        if norm == 0:
            return 0.0
        a = math.acos(max(-1.0, min(1.0, dot / norm)))
        return -a if (ux * vy - uy * vx) < 0 else a

    theta1 = angle(1, 0, (x1p - cxp) / rx, (y1p - cyp) / ry)
    dtheta = angle((x1p - cxp) / rx, (y1p - cyp) / ry,
                   (-x1p - cxp) / rx, (-y1p - cyp) / ry)
    if not sweep and dtheta > 0:
        dtheta -= 2 * math.pi
    elif sweep and dtheta < 0:
        dtheta += 2 * math.pi
    for i in range(1, steps + 1):
        th = theta1 + dtheta * i / steps
        px_ = cx + rx * math.cos(th) * cos_p - ry * math.sin(th) * sin_p
        py_ = cy + rx * math.cos(th) * sin_p + ry * math.sin(th) * cos_p
        pts.append((px_, py_))


def _vec_parse_path(text, steps=14):
    """把 pathData 解析成若干折线化子路径。"""
    toks = [(m.group(1), m.group(2)) for m in _VEC_TOKEN.finditer(text or "")]
    total = len(toks)
    i = 0
    subpaths = []
    pts = []
    cur = (0.0, 0.0)
    sub_start = (0.0, 0.0)
    prev_ctrl = None
    prev_cmd = ""
    cmd = ""

    def take(k):
        nonlocal i
        vals = []
        for _ in range(k):
            if i >= total or toks[i][0] is not None:
                raise ValueError
            vals.append(float(toks[i][1]))
            i += 1
        return vals

    while i < total:
        if toks[i][0]:
            cmd = toks[i][0]
            i += 1
        if not cmd:
            break
        rel = cmd.islower()
        c = cmd.upper()
        try:
            if c == "Z":
                if len(pts) >= 2:
                    pts.append(sub_start)
                    subpaths.append(pts)
                pts = []
                cur = sub_start
                prev_cmd, prev_ctrl, cmd = c, None, ""
                continue
            if c == "M":
                x, y = take(2)
                if rel:
                    x, y = cur[0] + x, cur[1] + y
                if len(pts) >= 2:
                    subpaths.append(pts)
                pts = [(x, y)]
                cur = sub_start = (x, y)
                prev_ctrl = None
                cmd = "l" if rel else "L"
            elif c == "L":
                x, y = take(2)
                if rel:
                    x, y = cur[0] + x, cur[1] + y
                pts.append((x, y))
                cur = (x, y)
                prev_ctrl = None
            elif c == "H":
                x = take(1)[0] + (cur[0] if rel else 0.0)
                pts.append((x, cur[1]))
                cur = (x, cur[1])
                prev_ctrl = None
            elif c == "V":
                y = take(1)[0] + (cur[1] if rel else 0.0)
                pts.append((cur[0], y))
                cur = (cur[0], y)
                prev_ctrl = None
            elif c in ("C", "S"):
                if c == "C":
                    x1, y1, x2, y2, x, y = take(6)
                    if rel:
                        x1 += cur[0]; y1 += cur[1]
                        x2 += cur[0]; y2 += cur[1]
                        x += cur[0]; y += cur[1]
                    ctrl1 = (x1, y1)
                else:
                    x2, y2, x, y = take(4)
                    if rel:
                        x2 += cur[0]; y2 += cur[1]
                        x += cur[0]; y += cur[1]
                    if prev_cmd in ("C", "S") and prev_ctrl:
                        ctrl1 = (2 * cur[0] - prev_ctrl[0], 2 * cur[1] - prev_ctrl[1])
                    else:
                        ctrl1 = cur
                for s in range(1, steps + 1):
                    t = s / steps
                    mt = 1 - t
                    px_ = (mt ** 3 * cur[0] + 3 * mt * mt * t * ctrl1[0]
                           + 3 * mt * t * t * x2 + t ** 3 * x)
                    py_ = (mt ** 3 * cur[1] + 3 * mt * mt * t * ctrl1[1]
                           + 3 * mt * t * t * y2 + t ** 3 * y)
                    pts.append((px_, py_))
                prev_ctrl = (x2, y2)
                cur = (x, y)
            elif c in ("Q", "T"):
                if c == "Q":
                    x1, y1, x, y = take(4)
                    if rel:
                        x1 += cur[0]; y1 += cur[1]
                        x += cur[0]; y += cur[1]
                    ctrl = (x1, y1)
                else:
                    x, y = take(2)
                    if rel:
                        x += cur[0]; y += cur[1]
                    if prev_cmd in ("Q", "T") and prev_ctrl:
                        ctrl = (2 * cur[0] - prev_ctrl[0], 2 * cur[1] - prev_ctrl[1])
                    else:
                        ctrl = cur
                for s in range(1, steps + 1):
                    t = s / steps
                    mt = 1 - t
                    pts.append((mt * mt * cur[0] + 2 * mt * t * ctrl[0] + t * t * x,
                                mt * mt * cur[1] + 2 * mt * t * ctrl[1] + t * t * y))
                prev_ctrl = ctrl
                cur = (x, y)
            elif c == "A":
                rx, ry, rot, large, sweep, x, y = take(7)
                if rel:
                    x += cur[0]; y += cur[1]
                _vec_arc(pts, cur, rx, ry, rot, int(large), int(sweep), (x, y))
                cur = (x, y)
                prev_ctrl = None
            else:
                break
        except (ValueError, IndexError, ZeroDivisionError):
            break
        prev_cmd = c
    if len(pts) >= 2:
        subpaths.append(pts)
    return subpaths


def _vec_matrix(attrs, parent):
    """<group> 的变换：translate(pivot+t) · rotate · scale · translate(-pivot)。"""
    px_ = _num(attrs.get("pivotX"))
    py_ = _num(attrs.get("pivotY"))
    tx = _num(attrs.get("translateX"))
    ty = _num(attrs.get("translateY"))
    sx = _num(attrs.get("scaleX"), 1.0)
    sy = _num(attrs.get("scaleY"), 1.0)
    rot = math.radians(_num(attrs.get("rotation")))
    cos_r, sin_r = math.cos(rot), math.sin(rot)
    a, b = cos_r * sx, sin_r * sx
    c, d = -sin_r * sy, cos_r * sy
    e = px_ + tx - (a * px_ + c * py_)
    f = py_ + ty - (b * px_ + d * py_)
    m = (a, b, c, d, e, f)
    if parent is None:
        return m
    pa, pb, pc, pd, pe, pf = parent
    return (pa * m[0] + pc * m[1], pb * m[0] + pd * m[1],
            pa * m[2] + pc * m[3], pb * m[2] + pd * m[3],
            pa * m[4] + pc * m[5] + pe, pb * m[4] + pd * m[5] + pf)


def _vec_apply(m, pts):
    a, b, c, d, e, f = m
    return [(a * x + c * y + e, b * x + d * y + f) for x, y in pts]


def _point_in_poly(x, y, poly):
    inside = False
    n = len(poly)
    for i in range(n):
        x1, y1 = poly[i]
        x2, y2 = poly[(i + 1) % n]
        if (y1 > y) != (y2 > y):
            xt = x1 + (y - y1) * (x2 - x1) / (y2 - y1)
            if xt > x:
                inside = not inside
    return inside


def _vec_fill_mask(size, polys, color_mask=255):
    """按嵌套深度做奇偶填充：外层填实，里层挖空（图标里的“圆环”就靠这个）。"""
    mask = Image.new("L", (size, size), 0)
    draw = ImageDraw.Draw(mask)
    depths = []
    for i, poly in enumerate(polys):
        px_, py_ = poly[0]
        depth = 0
        for j, other in enumerate(polys):
            if i != j and _point_in_poly(px_, py_, other):
                depth += 1
        depths.append(depth)
    for poly, depth in sorted(zip(polys, depths), key=lambda it: it[1]):
        if len(poly) < 3:
            continue
        draw.polygon(poly, fill=color_mask if depth % 2 == 0 else 0)
    return mask


def _xml_root_node(zf, path):
    data = _member(zf, path)
    if not data or data[:1] == b"<":
        return None
    tree = _axml_tree(data)
    return tree[0] if tree else None


def _color_from_node(zf, table, node, depth=0):
    """从 <selector>/<color>/<gradient>/<shape> 节点里取一个代表色（渐变取起始色）。"""
    if depth > 4 or not node:
        return None
    _tag, attrs, children = node
    for key in ("color", "startColor", "centerColor", "endColor"):
        value = attrs.get(key)
        if not value:
            continue
        color = _vec_color(zf, table, value, depth + 1)
        if color is not None:
            return color
    for child in children:
        color = _color_from_node(zf, table, child, depth + 1)
        if color is not None:
            return color
    return None


def _vec_color(zf, table, value, depth=0):
    """矢量图里的颜色：'#aarrggbb'、@color/xxx 引用，或指向颜色 XML 的资源。"""
    if not value or depth > 4:
        return None
    if isinstance(value, str) and value.startswith("#"):
        return _parse_hex_color(value)
    rid = _rid_from_value(table, value)
    if not rid:
        return None
    texts, refs = [], []
    for entry in table.entries(rid):
        if entry.complex:
            for _n, val in (entry.maps or []):
                color = table.color_of(val)
                if color is not None:
                    return color
            continue
        if entry.value is None:
            continue
        color = table.color_of(entry.value)
        if color is not None:
            return color
        if entry.value.type == arsc.TYPE_REFERENCE:
            refs.append(f"@0x{entry.value.data:08x}")
        else:
            text = table.text_of(entry.value)
            if text:
                texts.append(text)
    for ref in refs:
        color = _vec_color(zf, table, ref, depth + 1)
        if color is not None:
            return color
    for text in texts:
        # 颜色资源常常是一个 selector / gradient XML
        node = _xml_root_node(zf, text)
        color = _color_from_node(zf, table, node, depth + 1) if node else None
        if color is not None:
            return color
    return None


def _vec_inline_color(zf, table, children, want):
    """<aapt:attr name="android:fillColor"><gradient …/></aapt:attr> 这种内联颜色。"""
    for child in children or []:
        tag, attrs, _kids = child
        name = (tag or "").split("}")[-1].lower()
        target = (attrs.get("name") or "").split(":")[-1].lower()
        if name in ("attr", "gradient") and (not target or want in target):
            color = _color_from_node(zf, table, child)
            if color is not None:
                return color
    return None


def _vec_draw_path(canvas, node, table, zf, matrix, scale):
    _tag, attrs, children = node
    subpaths = _vec_parse_path(attrs.get("pathData") or "")
    if not subpaths:
        return
    polys = [_vec_apply(matrix, pts) for pts in subpaths]
    side = canvas.width

    fill = _vec_color(zf, table, attrs.get("fillColor"))
    if fill is None and children:
        fill = _vec_inline_color(zf, table, children, "fillcolor")
    if fill is not None:
        alpha = max(0.0, min(1.0, _num(attrs.get("fillAlpha"), 1.0)))
        mask = _vec_fill_mask(side, polys)
        if alpha < 1:
            mask = mask.point(lambda v: int(v * alpha))
        canvas.paste(Image.new("RGBA", (side, side), tuple(fill) + (255,)),
                     (0, 0), mask)

    stroke = _vec_color(zf, table, attrs.get("strokeColor"))
    if stroke is None and children:
        stroke = _vec_inline_color(zf, table, children, "strokecolor")
    if stroke is not None:
        width = max(1, int(round(_num(attrs.get("strokeWidth"), 0.0) * scale)))
        s_alpha = max(0.0, min(1.0, _num(attrs.get("strokeAlpha"), 1.0)))
        mask = Image.new("L", (side, side), 0)
        draw = ImageDraw.Draw(mask)
        for poly in polys:
            if len(poly) >= 2:
                draw.line(poly, fill=255, width=width, joint="curve")
        if s_alpha < 1:
            mask = mask.point(lambda v: int(v * s_alpha))
        canvas.paste(Image.new("RGBA", (side, side), tuple(stroke) + (255,)),
                     (0, 0), mask)


def _vec_draw_nodes(canvas, nodes, table, zf, matrix, scale, depth=0):
    if depth > 6:
        return
    for node in nodes:
        tag, attrs, children = node
        name = (tag or "").split("}")[-1].lower()
        if name == "group":
            _vec_draw_nodes(canvas, children, table, zf, _vec_matrix(attrs, matrix),
                            scale, depth + 1)
        elif name == "path":
            _vec_draw_path(canvas, node, table, zf, matrix, scale)
        elif children:
            _vec_draw_nodes(canvas, children, table, zf, matrix, scale, depth + 1)


def _vector_render(zf, node, table, target: int = 432):
    """把 <vector> 节点画成位图（返回 RGBA Image），失败返回 None。"""
    if not node:
        return None
    _tag, attrs, children = node
    vw = _num(attrs.get("viewportWidth"))
    vh = _num(attrs.get("viewportHeight"))
    if vw <= 0 or vh <= 0:
        return None

    target = max(48, min(1024, int(target)))
    ss = 2                                    # 超采样倍数，用来做抗锯齿
    side = target * ss
    scale = side / max(vw, vh)
    canvas = Image.new("RGBA", (side, side), (0, 0, 0, 0))
    base = (scale, 0.0, 0.0, scale, 0.0, 0.0)
    _vec_draw_nodes(canvas, children, table, zf, base, scale)
    return canvas.resize((target, target), Image.LANCZOS)


def _vector_image(zf, data: bytes, table, target: int = 432):
    """从矢量图 XML 字节直接渲染（保底入口）。"""
    tree = _axml_tree(data)
    if not tree:
        return None
    if (tree[0][0] or "").split("}")[-1].lower() != "vector":
        return None
    return _vector_render(zf, tree[0], table, target)


def _member_kind(zf: zipfile.ZipFile, name: str) -> str:
    """按文件头判断成员类型："image" / "xml" / ""。

    不能只看扩展名：aapt2 --no-compress / 资源混淆后，图标常常是 `res/4z`
    这种没有扩展名的条目。
    """
    try:
        with zf.open(name) as fh:
            head = fh.read(16)
    except (KeyError, OSError, zipfile.BadZipFile):
        return ""
    if head[:8] == b"\x89PNG\r\n\x1a\n" or head[:3] == b"\xff\xd8\xff" \
            or head[:6] in (b"GIF87a", b"GIF89a") or head[:2] == b"BM" \
            or head[:4] in (b"II*\x00", b"MM\x00*"):
        return "image"
    if head[:4] == b"RIFF" and head[8:12] == b"WEBP":
        return "image"
    if head[:2] == b"\x03\x00" or head[:1] == b"<":   # 二进制 AXML / 明文 XML
        return "xml"
    return ""


def _parse_hex_color(text: str):
    """#RGB / #ARGB / #RRGGBB / #AARRGGBB -> (r, g, b)。"""
    s = (text or "").strip().lstrip("#")
    try:
        if len(s) == 3:
            return tuple(int(c * 2, 16) for c in s)
        if len(s) == 4:
            return tuple(int(c * 2, 16) for c in s[1:])
        if len(s) == 6:
            return tuple(int(s[i:i + 2], 16) for i in (0, 2, 4))
        if len(s) == 8:
            return tuple(int(s[i:i + 2], 16) for i in (2, 4, 6))
    except ValueError:
        return None
    return None


def _drawable_from_rid(zf, table, rid, depth=0):
    """把某个资源 ID 解析成 Image（位图）或 (r,g,b)（纯色）。"""
    if depth > 4 or not rid:
        return None
    imgs, colors, xmls = [], [], []
    for entry in table.entries(rid):
        if entry.complex:
            # 复杂条目：颜色状态列表取默认色，其余（style 等）忽略
            for _name, val in (entry.maps or []):
                color = table.color_of(val)
                if color is not None:
                    colors.append(color)
            continue
        if entry.value is None:
            continue
        color = table.color_of(entry.value)
        if color is not None:
            colors.append(color)
            continue
        if entry.value.type == arsc.TYPE_REFERENCE:
            got = _drawable_from_rid(zf, table, entry.value.data, depth + 1)
            if isinstance(got, Image.Image):
                imgs.append(got)
            elif got:
                colors.append(got)
            continue
        text = table.text_of(entry.value)
        kind = _member_kind(zf, text)
        if kind == "image":
            img = _load_image(_member(zf, text) or b"")
            if img is not None:
                imgs.append(img)
        elif kind == "xml":
            xmls.append(text)

    if imgs:
        return max(imgs, key=lambda i: i.size[0] * i.size[1])
    for path in xmls:
        got = _drawable_from_xml(zf, table, path, depth + 1)
        if got is not None:
            return got
    return colors[0] if colors else None


def _drawable_from_xml(zf, table, path, depth=0):
    """把一个 drawable XML 解析成位图 / 颜色：矢量、自适应图标、inset、layer-list 都在这里分派。"""
    if depth > 5:
        return None
    data = _member(zf, path)
    if not data:
        return None
    if data[:1] == b"<":                 # 明文 XML（测试夹具 / 少数手工包）
        return _drawable_from_text_xml(zf, table, data, depth)
    tree = _axml_tree(data)
    if not tree:
        return None
    return _drawable_from_node(zf, table, tree[0], depth)


def _drawable_from_text_xml(zf, table, data, depth=0):
    try:
        elems = _text_manifest_elements(data)
    except Exception:
        return None
    if not elems:
        return None
    root, attrs = elems[0]
    root = (root or "").split(":")[-1].lower()
    if root == "vector":
        return None                      # 明文矢量图暂不栅格化（真实 APK 里不会出现）
    for tag, sub in elems[1:]:
        tag = (tag or "").split(":")[-1].lower()
        if tag in ("foreground", "background", "item", "bitmap", "inset", "drawable"):
            got = _drawable_from_attrs(zf, table, sub, depth + 1)
            if got is not None:
                return got
    return _drawable_from_attrs(zf, table, attrs, depth + 1)


def _drawable_from_node(zf, table, node, depth=0):
    """按节点类型分派：adaptive-icon / vector / shape / bitmap / inset …"""
    if depth > 5 or not node:
        return None
    tag, attrs, children = node
    name = (tag or "").split("}")[-1].split(":")[-1].lower()

    if name == "adaptive-icon":
        fg = bg = None
        for child in children:
            cname = (child[0] or "").split("}")[-1].lower()
            if cname == "foreground" and fg is None:
                fg = _drawable_from_node(zf, table, child, depth + 1)
            elif cname == "background" and bg is None:
                bg = _drawable_from_node(zf, table, child, depth + 1)
        if isinstance(fg, tuple):
            fg = None
        if fg is None and bg is None:
            return None
        if fg is None:
            return bg if isinstance(bg, Image.Image) else None
        canvas = _composite(fg, bg if bg is not None else (0, 0, 0, 0))
        return _crop_to_content(canvas, fg)

    if name == "vector":
        return _vector_render(zf, node, table)

    if name == "shape":
        for child in children:
            if (child[0] or "").split("}")[-1].lower() == "solid":
                color = _vec_color(zf, table, child[1].get("color"))
                if color is not None:
                    return color
        return None

    got = _drawable_from_attrs(zf, table, attrs, depth + 1)
    if got is not None:
        return got
    for child in children:
        got = _drawable_from_node(zf, table, child, depth + 1)
        if got is not None:
            return got
    return None


def _drawable_from_attrs(zf, table, attrs, depth=0):
    for key in ("drawable", "color", "src", "path"):
        value = (attrs or {}).get(key)
        if not value:
            continue
        if value.startswith("#"):
            return _parse_hex_color(value)
        rid = _rid_from_value(table, value)
        if rid:
            return _drawable_from_rid(zf, table, rid, depth + 1)
    return None


def _adaptive_composite(zf, table, xml_path):
    """解析 adaptive-icon XML：前景 + 背景合成（含内联 aapt:attr 资源）。"""
    data = _member(zf, xml_path)
    if not data:
        return None
    tree = _axml_tree(data) if data[:1] != b"<" else None
    if not tree:
        return None
    return _drawable_from_node(zf, table, tree[0])


def _xml_root_tag(zf, path):
    data = _member(zf, path)
    if not data:
        return ""
    if data[:1] == b"<":
        m = re.search(r"<([\w:.-]+)", data.decode("utf-8", "ignore"))
        return (m.group(1).split(":")[-1].lower() if m else "")
    tree = _axml_tree(data)
    if not tree:
        return ""
    return (tree[0][0] or "").split("}")[-1].lower()


def _crop_to_content(canvas: Image.Image, fg: Image.Image,
                     pad_ratio: float = 0.08):
    """自适应图标是 108dp 画布，图形只占中间 72dp：按内容裁掉多余留白。

    画布的裁切框以“前景的可见像素外接框”为中心并留一点边距，这样导出的图标
    不会是一张四周大片留白的小图。
    """
    try:
        alpha = fg.getchannel("A")
        box = alpha.getbbox()
    except Exception:
        box = None
    if not box:
        return canvas
    w, h = canvas.size
    bw, bh = box[2] - box[0], box[3] - box[1]
    if bw <= 0 or bh <= 0:
        return canvas
    side = int(round(max(bw, bh) * (1 + pad_ratio * 2)))
    side = max(1, min(side, min(w, h)))
    cx = (box[0] + box[2]) / 2.0
    cy = (box[1] + box[3]) / 2.0
    left = int(round(cx - side / 2.0))
    top = int(round(cy - side / 2.0))
    left = max(0, min(left, w - side))
    top = max(0, min(top, h - side))
    if side >= min(w, h) * 0.95:
        return canvas
    return canvas.crop((left, top, left + side, top + side))


def _icon_from_resource(zf, table, rid):
    """按资源 ID 取图标：优先最大密度位图，其次自适应 / 矢量 XML 渲染。"""
    bitmaps, xmls = [], []
    for entry in table.entries(rid):
        if entry.complex or entry.value is None:
            continue
        text = table.text_of(entry.value)
        if not text:
            continue
        kind = _member_kind(zf, text)
        if kind == "image":
            img = _load_image(_member(zf, text) or b"")
            if img is not None:
                bitmaps.append((img.size[0] * img.size[1], entry.density, text, img))
        elif kind == "xml":
            xmls.append((entry.config.get("sdk", 0), text))
    if not bitmaps and not xmls:
        return None

    label = table.label(rid)
    bitmaps.sort(key=lambda b: (b[0], b[1]), reverse=True)
    xmls.sort(reverse=True)

    variants, seen = [], set()
    for _area, _dpi, _path, img in bitmaps:
        if img.size in seen:
            continue
        seen.add(img.size)
        variants.append(img)

    composed, xml_path, xml_root = None, "", ""
    for _sdk, path in xmls:
        got = _drawable_from_xml(zf, table, path)
        if isinstance(got, Image.Image):
            composed, xml_path = got, path
            xml_root = _xml_root_tag(zf, path)
            break

    # 位图是系统按 legacy 方式渲染的那张；XML（自适应 / 矢量）是 8.0+ 的实际显示效果。
    # 两者都有时取边长更大的那个，保证导出档位有原生像素可用。
    best = bitmaps[0][3] if bitmaps else None
    if composed is not None and (best is None or max(composed.size) > max(best.size)):
        how = ("自适应图标合成" if xml_root == "adaptive-icon"
               else "矢量图标绘制" if xml_root == "vector" else "XML 图标")
        img, src = composed, f"{xml_path}（{how}）"
    elif best is not None:
        _area, dpi, path, img = bitmaps[0]
        src = f"{path}（{DENSITY_NAME.get(dpi, dpi)} · {label}）"
    else:
        # 只有一层 <bitmap>/<inset>/<layer-list> 包装的 XML 图标
        got = _drawable_from_rid(zf, table, rid)
        if not isinstance(got, Image.Image):
            return None
        return got, [got], f"{label}（XML 引用位图）"
    if variants:
        return img, variants, src
    return img, [img], src


def _apk_rank(name: str, size):
    """排序键：名字优先级 > 像素面积 > 方形优先于圆形。"""
    base = name.lower().rsplit("/", 1)[-1]
    stem = base.rsplit(".", 1)[0]
    # 素材 / 示例 / 截图一类的图，绝不是 launcher 图标，先压到最低
    if any(k in stem for k in ("sample", "screenshot", "preview", "demo",
                               "cover", "thumbnail", "bg_", "background",
                               "wallpaper", "photo", "banner", "splash")):
        bucket = -3
    elif any(k in base for k in ("notification", "status_bar", "ic_stat",
                                 "feature")):
        bucket = -1
    elif any(k in stem for k in ("launcher", "ic_launcher")):
        bucket = 3
    elif any(k in base for k in ("app_icon", "appicon", "app_logo", "ic_app")):
        bucket = 2
    elif "icon" in base:
        bucket = 2
    elif "logo" in base:
        bucket = 1
    elif not name.lower().startswith("res/"):
        bucket = -2                  # assets / 其它目录：只在没别的候选时才用
    else:
        bucket = 0
    return (bucket, size[0] * size[1], 0 if "round" not in base else -1)


def _extract_apk_zip(zf: zipfile.ZipFile):
    """先按资源 ID 精确取（含资源混淆包），拿不到再退回名字启发式。"""
    table = _load_arsc(zf)
    if table is not None:
        try:
            rids = _apk_icon_rids(zf, table)
        except Exception:
            rids = []
        for rid in rids:
            try:
                hit = _icon_from_resource(zf, table, rid)
            except Exception:
                continue          # 单个资源读不了就换下一个候选，不影响整次导入
            if hit is not None:
                return hit
    return _apk_scan(zf)


def _apk_scan(zf: zipfile.ZipFile):
    cands = []
    xml_cands = []
    for info in zf.infolist():
        if info.is_dir():
            continue
        low = info.filename.lower()
        if low.endswith(".xml"):
            if "anydpi" in low and ("launcher" in low or "app_icon" in low):
                xml_cands.append(info.filename)
            continue
        if not (low.startswith("res/") or low.startswith("assets/") or "/res/" in low):
            continue
        if info.file_size > 8 * 1024 * 1024:
            continue
        # 扩展名不认识时（资源改名成 res/4z 这类）再按文件头嗅探，别漏掉无扩展名位图
        if not low.endswith(IMAGE_EXTS) and \
                _member_kind(zf, info.filename) != "image":
            continue
        data = zf.read(info.filename)
        size = _image_size(data)
        if not size or min(size) < 8:
            continue
        cands.append((_apk_rank(info.filename, size), info.filename, data))

    if not cands and xml_cands:
        img = _resolve_adaptive(zf, xml_cands[0])
        if img is not None:
            return img, [img], f"{xml_cands[0]}（自适应图标合成）"

    if not cands:
        raise ExtractError("APK 内没有找到可用的图标位图")

    cands.sort(key=lambda c: c[0], reverse=True)

    for _rank, name, data in cands[:12]:
        imgs = _apk_family(zf, name)
        if not imgs:
            single = _load_image(data)
            if single is None:
                continue
            imgs = [single]
        # 命中自适应图标的前景图时，尝试补一块背景
        if "foreground" in name.lower():
            bg = _background_for(zf, name)
            if bg is not None:
                imgs = [_composite(i, bg) for i in imgs]
        main = max(imgs, key=lambda i: i.size[0] * i.size[1])
        return main, imgs, name

    raise ExtractError("APK 内的图标无法解码")


def _apk_family(zf: zipfile.ZipFile, name: str):
    """同名（不同 density）的所有位图，用于“原资源导出”。"""
    base = _strip_scale(name.rsplit("/", 1)[-1]).lower()
    out = []
    for info in zf.infolist():
        if info.is_dir():
            continue
        low = info.filename.lower()
        if not low.endswith(IMAGE_EXTS):
            continue
        if _strip_scale(low.rsplit("/", 1)[-1]) != base:
            continue
        if info.file_size > 8 * 1024 * 1024:
            continue
        img = _load_image(zf.read(info.filename))
        if img is not None:
            out.append(img)
    return out


def _find_resource(zf: zipfile.ZipFile, res_name: str):
    """按资源名（不含扩展名）在 res/ 下找面积最大的位图。"""
    best = None
    target = res_name.lower()
    for info in zf.infolist():
        if info.is_dir():
            continue
        low = info.filename.lower()
        if not low.endswith(IMAGE_EXTS):
            continue
        if _strip_scale(low.rsplit("/", 1)[-1]) != target:
            continue
        data = zf.read(info.filename)
        size = _image_size(data)
        if not size:
            continue
        key = size[0] * size[1]
        if best is None or key > best[0]:
            best = (key, info.filename, data)
    return best


def _resolve_adaptive(zf: zipfile.ZipFile, xml_name: str):
    try:
        text = zf.read(xml_name).decode("utf-8", "ignore")
    except Exception:
        return None
    fg = re.search(r'android:foreground="([^"]+)"', text)
    bg = re.search(r'android:background="([^"]+)"', text)

    fg_img = None
    if fg:
        ref = fg.group(1).split("/")[-1]
        hit = _find_resource(zf, ref)
        if hit:
            fg_img = _load_image(hit[2])

    bg_img = None
    bg_rgb = None
    if bg:
        ref = bg.group(1).split("/")[-1]
        if "@color/" in bg.group(1) or "color" in bg.group(1):
            bg_rgb = _lookup_color(zf, ref)
        else:
            hit = _find_resource(zf, ref)
            if hit:
                bg_img = _load_image(hit[2])

    if fg_img is None:
        for info in zf.infolist():
            low = info.filename.lower()
            if low.endswith(IMAGE_EXTS) and ("launcher" in low or "icon" in low):
                data = zf.read(info.filename)
                img = _load_image(data)
                if img:
                    fg_img = img
                    break
    if fg_img is None:
        return None
    if bg_img is not None:
        return _composite(fg_img, bg_img)
    if bg_rgb is not None:
        return _composite(fg_img, bg_rgb)
    return fg_img


def _background_for(zf: zipfile.ZipFile, fg_name: str):
    """给 xxx_foreground.png 找配套背景（xxx_background 或 colors.xml）。"""
    base = fg_name.rsplit("/", 1)[-1].lower()
    if "foreground" not in base:
        return None
    bg_name = _strip_scale(base).replace("foreground", "background")
    hit = _find_resource(zf, bg_name)
    if hit:
        img = _load_image(hit[2])
        if img is not None:
            return img
    color = _lookup_color(zf, "ic_launcher_background")
    if color:
        return color
    return None


def _rgba_color(color):
    """把 3/4 元组颜色统一成 RGBA；认不出来就当全透明。"""
    try:
        vals = tuple(color)
    except TypeError:
        return (0, 0, 0, 0)
    if len(vals) == 3:
        return vals + (255,)
    if len(vals) == 4:
        return vals
    return (0, 0, 0, 0)


def _composite(fg: Image.Image, bg):
    side = max(fg.size)
    canvas = Image.new("RGBA", (side, side), (0, 0, 0, 0))
    if isinstance(bg, tuple):
        canvas.paste(Image.new("RGBA", (side, side), _rgba_color(bg)), (0, 0))
    else:
        bg2 = bg.copy()
        w, h = bg2.size
        scale = side / max(w, h)
        if scale != 1:
            bg2 = bg2.resize((max(1, int(w * scale)), max(1, int(h * scale))), Image.LANCZOS)
        canvas.paste(bg2, ((side - bg2.width) // 2, (side - bg2.height) // 2))
    fg2 = fg
    if fg2.size != (side, side):
        fg2 = Image.new("RGBA", (side, side), (0, 0, 0, 0))
        src = fg.copy()
        fg2.paste(src, ((side - src.width) // 2, (side - src.height) // 2))
    canvas.alpha_composite(fg2)
    return canvas


def _lookup_color(zf: zipfile.ZipFile, name: str):
    pat = re.compile(r'<color\s+name="%s"\s*>\s*#([0-9a-fA-F]{6,8})\s*</color>' % re.escape(name))
    for info in zf.infolist():
        low = info.filename.lower()
        if not (low.startswith("res/values") and low.endswith(".xml")):
            continue
        try:
            text = zf.read(info.filename).decode("utf-8", "ignore")
        except Exception:
            continue
        m = pat.search(text)
        if m:
            hexv = m.group(1)
            if len(hexv) == 8:
                hexv = hexv[2:]
            return tuple(int(hexv[i:i + 2], 16) for i in (0, 2, 4))
    return None


# --------------------------------------------------------------------------- #
# IPA
# --------------------------------------------------------------------------- #
def extract_ipa(path: str):
    with zipfile.ZipFile(path) as zf:
        names = zf.namelist()
        plists = [n for n in names if n.endswith(".app/Info.plist")]
        if not plists:
            raise ExtractError("IPA 内未找到 .app/Info.plist")
        plists.sort(key=lambda n: n.count("/"))
        info_name = plists[0]
        app_dir = info_name.rsplit("/", 1)[0] + "/"
        try:
            pl = plistlib.loads(zf.read(info_name))
        except Exception as exc:
            raise ExtractError(f"Info.plist 解析失败：{exc}") from exc

        wanted = []
        for key in ("CFBundleIcons", "CFBundleIcons~ipad"):
            node = pl.get(key) or {}
            prim = node.get("CFBundlePrimaryIcon") or {}
            wanted += [str(x) for x in (prim.get("CFBundleIconFiles") or [])]
            if prim.get("CFBundleIconName"):
                wanted.append(str(prim["CFBundleIconName"]))
        for key in ("CFBundleIconName", "CFBundleIconFile"):
            if pl.get(key):
                wanted.append(str(pl[key]))

        entries = [n for n in names if n.startswith(app_dir) and n.lower().endswith(IMAGE_EXTS)]
        root_entries = [n for n in entries if "/" not in n[len(app_dir):]]

        scored = []
        for name in root_entries:
            base = name[len(app_dir):]
            stem = _strip_scale(base).lower()
            hit = 0
            for w in wanted:
                wl = _strip_scale(w).lower()
                if stem == wl:
                    hit = 100
                    break
                if stem.startswith(wl):
                    hit = 60
            if not hit and ("appicon" in stem or "icon" in stem):
                hit = 30
            if not hit:
                continue
            data = zf.read(name)
            size = _image_size(data)
            if not size:
                continue
            scored.append((hit, size[0] * size[1], name, data))

        if not scored:  # 兜底：.app 根目录里任意 png
            for name in root_entries:
                data = zf.read(name)
                size = _image_size(data)
                if size:
                    scored.append((0, size[0] * size[1], name, data))
        if not scored:
            raise ExtractError("IPA 内没有找到图标（可能只打包了 Assets.car 资产目录）")

        scored.sort(key=lambda c: (c[0], c[1]), reverse=True)
        for _h, _a, name, data in scored[:10]:
            imgs = _ipa_family(zf, name, app_dir)
            if not imgs:
                single = _load_image(data)
                if single is None:
                    continue
                imgs = [single]
            main = max(imgs, key=lambda i: i.size[0] * i.size[1])
            return main, imgs, name
        raise ExtractError("IPA 内的图标无法解码")


def _ipa_family(zf: zipfile.ZipFile, name: str, app_dir: str):
    """同一 AppIcon 名的全部尺寸（@2x / @3x），用于“原资源导出”。"""
    base = _strip_scale(name.rsplit("/", 1)[-1]).lower()
    out = []
    for entry in zf.namelist():
        if not entry.startswith(app_dir) or not entry.lower().endswith(IMAGE_EXTS):
            continue
        if "/" in entry[len(app_dir):]:
            continue
        if _strip_scale(entry.rsplit("/", 1)[-1]).lower() != base:
            continue
        img = _load_image(zf.read(entry))
        if img is not None:
            out.append(img)
    return out


# --------------------------------------------------------------------------- #
# ICO
# --------------------------------------------------------------------------- #
def extract_ico(path: str):
    try:
        im = Image.open(path)
    except Exception as exc:
        raise ExtractError(f"ICO 解析失败：{exc}") from exc
    frames = _frames_from_ico(im)
    if not frames:
        raise ExtractError("ICO 内没有可用的图像帧")
    main = max(frames, key=lambda i: i.size[0] * i.size[1])
    return main, frames, f"ICO 最大帧 {main.width}×{main.height}"


def _frames_from_ico(im):
    frames = []
    try:
        sizes = sorted(im.ico.sizes(), key=lambda s: s[0] * s[1], reverse=True)
    except Exception:
        sizes = []
    for size in sizes:
        try:
            frame = im.ico.getimage(size)
        except Exception:
            continue
        if frame is None:
            continue
        frames.append(frame.convert("RGBA"))
    if not frames:
        try:
            frames.append(im.convert("RGBA"))
        except Exception:
            pass
    return frames


# --------------------------------------------------------------------------- #
# 普通图片（PNG / JPG / WEBP / BMP / GIF / TIFF）
# --------------------------------------------------------------------------- #
def extract_image(path: str):
    try:
        im = Image.open(path)
        im = ImageOps.exif_transpose(im)
        img = im.convert("RGBA")
    except Exception as exc:
        raise ExtractError(f"图片无法解码：{exc}") from exc
    return img, [img], os.path.basename(path)


def extract_image_bytes(data: bytes, source_name: str = "网络图片") -> IconResult:
    """直接解码内存中的图片（网络下载 / 拖拽得到的数据），也支持 SVG。"""
    if not data:
        raise ExtractError("图片数据为空")
    sniff = data[:4096]
    if sniff[:2] == b"\x1f\x8b":
        try:
            import gzip as _gz
            sniff = _gz.decompress(sniff)
        except Exception:
            pass
    try:
        import svg_extract as _svg
        is_svg = _svg.looks_like_svg(sniff)
    except Exception:
        is_svg = False
    if is_svg:
        try:
            from svg_extract import extract_svg_bytes
            img, variants = extract_svg_bytes(data, source_name)
            return IconResult(img, "SVG", source_name, variants)
        except Exception as exc:
            raise ExtractError(f"SVG 渲染失败：{exc}") from exc
    try:
        with Image.open(io.BytesIO(data)) as im:
            im = ImageOps.exif_transpose(im)
            img = im.convert("RGBA")
    except Exception as exc:
        raise ExtractError(f"图片无法解码：可能不是图片或已损坏（{exc}）") from exc
    return IconResult(img, "IMAGE", source_name, [img])


# --------------------------------------------------------------------------- #
# MSI —— OLE 复合文档里的 Icon / Binary 流
# Icon 表 / Binary 表在容器里就是一条条流，内容要么是 .ico，要么是带图标的 PE，
# 所以不必解析 MSI 的二进制表结构：遍历流 + 嗅探文件头即可。
# --------------------------------------------------------------------------- #
def _msi_streams(path: str):
    """扫 MSI 流，按文件头分出 ICO / PE 候选。"""
    if cfb is None:
        raise ExtractError("MSI 支持未加载（缺少 cfb 模块）")
    try:
        cf = cfb.CompoundFile(path)
        streams = cf.walk()
    except Exception as exc:
        raise ExtractError(f"MSI 容器解析失败：{exc}") from exc

    icos, pes = [], []
    for name, size in streams:
        if not name or name.startswith("\x05"):      # 摘要信息等系统流
            continue
        if size < 256 or size > 256 * 1024 * 1024:
            continue
        try:
            head = cf.head(name, 8)
        except Exception:
            continue
        if head[:4] == b"\x00\x00\x01\x00":
            icos.append((size, name))
        elif head[:2] == b"MZ":
            pes.append((size, name))
    icos.sort(reverse=True)
    pes.sort(reverse=True)
    return cf, icos, pes


def extract_msi(path: str):
    cf, icos, pes = _msi_streams(path)
    best = None                                  # (面积, 主图, 全部帧)
    for size, name in icos[:24]:
        try:
            data = cf.read(name)
            frames = _frames_from_ico(Image.open(io.BytesIO(data)))
        except Exception:
            continue
        if not frames:
            continue
        top = max(frames, key=lambda i: i.size[0] * i.size[1])
        area = top.size[0] * top.size[1]
        if best is None or area > best[0]:
            best = (area, top, frames)
    if best is not None:
        return (best[1], best[2],
                f"MSI 内嵌图标（{best[1].width}×{best[1].height}）")

    # 有些安装包只放了带图标的可执行文件（ARPPRODUCTICON 之类）
    import tempfile
    for size, name in pes[:4]:
        tmp = None
        try:
            data = cf.read(name)
            fd, tmp = tempfile.mkstemp(suffix=".exe")
            with os.fdopen(fd, "wb") as fh:
                fh.write(data)
            img, variants, src = extract_pe_icon(tmp)
            return img, variants, f"MSI 内嵌程序 → {src}"
        except Exception:
            continue
        finally:
            if tmp and os.path.exists(tmp):
                try:
                    os.remove(tmp)
                except OSError:
                    pass
    raise ExtractError("该安装包内没有可用的图标资源")


def _msi_info(path: str):
    try:
        _cf, icos, pes = _msi_streams(path)
    except Exception as exc:
        return [("解析状态", f"不可用（{type(exc).__name__}）")], os.path.basename(path)
    best = 0
    for size, name in icos[:24]:
        try:
            data = _cf.read(name)
            frames = _frames_from_ico(Image.open(io.BytesIO(data)))
        except Exception:
            continue
        for frame in frames:
            best = max(best, max(frame.size))
    fields = [
        ("类型", "Windows Installer 包"),
        ("内嵌图标", f"{len(icos)} 个" + (f"，最大 {best}×{best}" if best else "")),
        ("内嵌程序", f"{len(pes)} 个"),
    ]
    return fields, os.path.basename(path)


# --------------------------------------------------------------------------- #
# EXE / DLL  —— 读 PE 的 RT_GROUP_ICON 资源
# --------------------------------------------------------------------------- #
def _collect_group(groups, ptr):
    """EnumResourceNames 回调里区分整数 ID / 字符串名。"""
    if not ptr:
        return
    try:
        value = int(ptr)
    except Exception:
        return
    if value <= 0xFFFF:                       # IS_INTRESOURCE
        groups.append((value, f"#{value}"))
        return
    try:
        import ctypes

        name = ctypes.wstring_at(value)
    except Exception:
        name = ""
    groups.append((name if name else value, name or f"@{value}"))


def _ico_max_side(data: bytes) -> int:
    """只读 ICONDIR 目录，拿到最大边长（不解码像素）。"""
    if len(data) < 6:
        return 0
    try:
        _r, _t, count = struct.unpack_from("<HHH", data, 0)
    except Exception:
        return 0
    best = 0
    off = 6
    for _ in range(count):
        if off + 16 > len(data):
            break
        b_w, b_h = data[off], data[off + 1]
        best = max(best, b_w or 256, b_h or 256)
        off += 16
    return best


def extract_pe_icon(path: str):
    if sys.platform != "win32":
        raise ExtractError("EXE / DLL 图标提取需要 Windows 环境")

    import ctypes
    from ctypes import wintypes

    kernel32 = ctypes.windll.kernel32
    RT_ICON, RT_GROUP_ICON = 3, 14
    LOAD_LIBRARY_AS_DATAFILE = 0x00000002
    LOAD_LIBRARY_AS_IMAGE_RESOURCE = 0x00000020

    kernel32.LoadLibraryExW.restype = wintypes.HMODULE
    kernel32.LoadLibraryExW.argtypes = [wintypes.LPCWSTR, wintypes.HANDLE, wintypes.DWORD]
    kernel32.FindResourceW.restype = wintypes.HANDLE
    kernel32.FindResourceW.argtypes = [wintypes.HMODULE, ctypes.c_void_p, ctypes.c_void_p]
    kernel32.SizeofResource.restype = wintypes.DWORD
    kernel32.SizeofResource.argtypes = [wintypes.HMODULE, wintypes.HANDLE]
    kernel32.LoadResource.restype = wintypes.HANDLE
    kernel32.LoadResource.argtypes = [wintypes.HMODULE, wintypes.HANDLE]
    kernel32.LockResource.restype = ctypes.c_void_p
    kernel32.LockResource.argtypes = [wintypes.HANDLE]
    kernel32.FreeLibrary.restype = wintypes.BOOL
    kernel32.FreeLibrary.argtypes = [wintypes.HMODULE]

    ENUMPROC = ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HMODULE,
                                  ctypes.c_void_p, ctypes.c_void_p, ctypes.c_void_p)
    kernel32.EnumResourceNamesW.restype = wintypes.BOOL
    kernel32.EnumResourceNamesW.argtypes = [wintypes.HMODULE, ctypes.c_void_p,
                                            ENUMPROC, ctypes.c_void_p]

    def read_res(hmod, key, res_type) -> bytes:
        name_arg = ctypes.c_wchar_p(key) if isinstance(key, str) else ctypes.c_void_p(int(key))
        hres = kernel32.FindResourceW(hmod, name_arg, ctypes.c_void_p(res_type))
        if not hres:
            return b""
        size = kernel32.SizeofResource(hmod, hres)
        hl = kernel32.LoadResource(hmod, hres)
        if not size or not hl:
            return b""
        ptr = kernel32.LockResource(hl)
        if not ptr:
            return b""
        return ctypes.string_at(ptr, size)

    hmod = kernel32.LoadLibraryExW(path, None,
                                   LOAD_LIBRARY_AS_DATAFILE | LOAD_LIBRARY_AS_IMAGE_RESOURCE)
    best = None
    if hmod:
        try:
            groups = []          # (raw_id, label)
            callback = ENUMPROC(lambda m, t, n, p: (_collect_group(groups, n), True)[1])
            kernel32.EnumResourceNamesW(hmod, ctypes.c_void_p(RT_GROUP_ICON), callback, None)

            # 先只解析图标目录，按最大边长排序，避免逐个解码所有组（DLL 往往几十个组）
            ranked = []
            for raw, label in groups:
                try:
                    grp = read_res(hmod, raw, RT_GROUP_ICON)
                    if not grp:
                        continue
                    ico = _grp_to_ico(grp, lambda rid: read_res(hmod, rid, RT_ICON))
                    if not ico:
                        continue
                    ranked.append((_ico_max_side(ico), len(ico), ico, label))
                except Exception:
                    continue
            ranked.sort(key=lambda r: (r[0], r[1]), reverse=True)

            for side, _n, ico, label in ranked[:4]:
                try:
                    frames = _frames_from_ico_bytes(ico)
                except Exception:
                    continue
                if not frames:
                    continue
                img = max(frames, key=lambda i: i.size[0] * i.size[1])
                # 多组图标的 EXE：只留面积最大的那组，别被后面的小组覆盖
                area = img.size[0] * img.size[1]
                if best is None or area > best[0].size[0] * best[0].size[1]:
                    best = (img, frames,
                            f"PE 图标资源 {label}（{img.width}×{img.height}）")
                if side >= 256:
                    break
        finally:
            kernel32.FreeLibrary(hmod)

    if best is None:
        best = _extract_hicon_fallback(path)
    if best is None:
        raise ExtractError("该 EXE / DLL 没有图标资源")
    return best


def _grp_to_ico(grp: bytes, get_icon_bytes):
    if len(grp) < 6:
        return None
    _reserved, itype, count = struct.unpack_from("<HHH", grp, 0)
    if itype != 1 or count <= 0:
        return None
    entries = []
    off = 6
    for _ in range(count):
        if off + 14 > len(grp):
            break
        bW, bH, bColor, bRes, wPlanes, wBits, _dwBytes, nID = struct.unpack_from(
            "<BBBBHHIH", grp, off)
        off += 14
        data = get_icon_bytes(nID)
        if not data:
            continue
        entries.append((bW, bH, bColor, bRes, wPlanes, wBits, data))
    if not entries:
        return None

    out = struct.pack("<HHH", 0, 1, len(entries))
    offset = 6 + 16 * len(entries)
    dirs = b""
    for bW, bH, bColor, bRes, wPlanes, wBits, data in entries:
        dirs += struct.pack("<BBBBHHII", bW, bH, bColor, bRes, wPlanes, wBits, len(data), offset)
        offset += len(data)
    return out + dirs + b"".join(e[6] for e in entries)


def _frames_from_ico_bytes(data: bytes):
    try:
        im = Image.open(io.BytesIO(data))
    except Exception:
        return []
    return _frames_from_ico(im)


def _extract_hicon_fallback(path: str):
    """资源枚举失败时，用 PrivateExtractIconsW 兜底。"""
    import ctypes
    from ctypes import wintypes

    user32 = ctypes.windll.user32

    class ICONINFO(ctypes.Structure):
        _fields_ = [("fIcon", wintypes.BOOL), ("xHotspot", wintypes.DWORD),
                    ("yHotspot", wintypes.DWORD), ("hbmMask", wintypes.HBITMAP),
                    ("hbmColor", wintypes.HBITMAP)]

    class BITMAP(ctypes.Structure):
        _fields_ = [("bmType", wintypes.LONG), ("bmWidth", wintypes.LONG),
                    ("bmHeight", wintypes.LONG), ("bmWidthBytes", wintypes.LONG),
                    ("bmPlanes", wintypes.WORD), ("bmBitsPixel", wintypes.WORD),
                    ("bmBits", ctypes.c_void_p)]

    class BMIH(ctypes.Structure):
        _fields_ = [("biSize", wintypes.DWORD), ("biWidth", wintypes.LONG),
                    ("biHeight", wintypes.LONG), ("biPlanes", wintypes.WORD),
                    ("biBitCount", wintypes.WORD), ("biCompression", wintypes.DWORD),
                    ("biSizeImage", wintypes.DWORD), ("biXPelsPerMeter", wintypes.LONG),
                    ("biYPelsPerMeter", wintypes.LONG), ("biClrUsed", wintypes.DWORD),
                    ("biClrImportant", wintypes.DWORD)]

    class BMI(ctypes.Structure):
        _fields_ = [("bmiHeader", BMIH), ("bmiColors", wintypes.DWORD * 3)]

    user32.PrivateExtractIconsW.restype = wintypes.UINT
    user32.PrivateExtractIconsW.argtypes = [wintypes.LPCWSTR, ctypes.c_int, ctypes.c_int,
                                            ctypes.c_int, ctypes.POINTER(wintypes.HICON),
                                            ctypes.POINTER(wintypes.UINT), wintypes.UINT,
                                            wintypes.UINT]

    def hicon_to_image(hicon):
        gdi32 = ctypes.windll.gdi32
        ii = ICONINFO()
        if not user32.GetIconInfo(hicon, ctypes.byref(ii)):
            return None
        try:
            bm = BITMAP()
            gdi32.GetObjectW(ii.hbmColor, ctypes.sizeof(BITMAP), ctypes.byref(bm))
            w, h = int(bm.bmWidth), int(bm.bmHeight)
            if w <= 0 or h <= 0:
                return None
            hdc = user32.GetDC(None)
            try:
                bi = BMI()
                bi.bmiHeader.biSize = ctypes.sizeof(BMIH)
                bi.bmiHeader.biWidth = w
                bi.bmiHeader.biHeight = -h
                bi.bmiHeader.biPlanes = 1
                bi.bmiHeader.biBitCount = 32
                bi.bmiHeader.biCompression = 0
                buf = ctypes.create_string_buffer(w * h * 4)
                if not gdi32.GetDIBits(hdc, ii.hbmColor, 0, h, buf, ctypes.byref(bi), 0):
                    return None
                img = Image.frombytes("RGBA", (w, h), buf.raw, "raw", "BGRA", 0, 1).copy()
            finally:
                user32.ReleaseDC(None, hdc)
            if img.getchannel("A").getextrema()[1] == 0:  # 无 alpha -> 用 mask 还原
                row = ((w + 31) // 32) * 4
                hdc = user32.GetDC(None)
                try:
                    bi = BMI()
                    bi.bmiHeader.biSize = ctypes.sizeof(BMIH)
                    bi.bmiHeader.biWidth = w
                    bi.bmiHeader.biHeight = -h
                    bi.bmiHeader.biPlanes = 1
                    bi.bmiHeader.biBitCount = 1
                    mbuf = ctypes.create_string_buffer(row * h)
                    ok = gdi32.GetDIBits(hdc, ii.hbmMask, 0, h, mbuf, ctypes.byref(bi), 0)
                finally:
                    user32.ReleaseDC(None, hdc)
                if ok:
                    raw = mbuf.raw
                    alpha = bytearray(w * h)
                    for y in range(h):
                        base = y * row
                        for x in range(w):
                            bit = (raw[base + (x >> 3)] >> (7 - (x & 7))) & 1
                            alpha[y * w + x] = 0 if bit else 255
                    img.putalpha(Image.frombytes("L", (w, h), bytes(alpha)))
            return img
        finally:
            if ii.hbmColor:
                ctypes.windll.gdi32.DeleteObject(ii.hbmColor)
            if ii.hbmMask:
                ctypes.windll.gdi32.DeleteObject(ii.hbmMask)

    for size in (256, 128, 96, 64, 48, 32, 16):
        arr = (wintypes.HICON * 1)()
        count = user32.PrivateExtractIconsW(path, 0, size, size, arr, None, 1, 0)
        if count and arr[0]:
            try:
                img = hicon_to_image(arr[0])
            finally:
                user32.DestroyIcon(arr[0])
            if img is not None:
                return img, [img], f"HICON {img.width}×{img.height}"
    return None


# --------------------------------------------------------------------------- #
# 命令行自测： python icon_extract.py <文件> [-o out.png]
# --------------------------------------------------------------------------- #
# --------------------------------------------------------------------------- #
# 应用包信息（零新增依赖：plistlib / zipfile / struct / bcrypt / re）
# --------------------------------------------------------------------------- #
def _fmt_size(n: int) -> str:
    if n < 1024:
        return f"{n} B"
    if n < 1024 * 1024:
        return f"{n / 1024:.1f} KB"
    return f"{n / 1024 / 1024:.2f} MB"


def _cng_sha256(path: str) -> bytes:
    """用系统 CNG（bcrypt.dll）计算 SHA-256，避免打包 hashlib/OpenSSL 栈。"""
    import ctypes
    from ctypes import wintypes

    bcrypt = ctypes.windll.bcrypt
    bcrypt.BCryptOpenAlgorithmProvider.argtypes = [
        ctypes.POINTER(ctypes.c_void_p), wintypes.LPCWSTR, wintypes.LPCWSTR,
        wintypes.ULONG]
    bcrypt.BCryptGetProperty.argtypes = [
        ctypes.c_void_p, wintypes.LPCWSTR, ctypes.c_void_p, wintypes.ULONG,
        ctypes.POINTER(wintypes.ULONG), wintypes.ULONG]
    bcrypt.BCryptCreateHash.argtypes = [
        ctypes.c_void_p, ctypes.POINTER(ctypes.c_void_p), ctypes.c_void_p,
        wintypes.ULONG, ctypes.c_void_p, wintypes.ULONG, wintypes.ULONG]
    bcrypt.BCryptHashData.argtypes = [
        ctypes.c_void_p, ctypes.c_char_p, wintypes.ULONG, wintypes.ULONG]
    bcrypt.BCryptFinishHash.argtypes = [
        ctypes.c_void_p, ctypes.c_void_p, wintypes.ULONG, wintypes.ULONG]
    bcrypt.BCryptDestroyHash.argtypes = [ctypes.c_void_p]
    bcrypt.BCryptCloseAlgorithmProvider.argtypes = [ctypes.c_void_p, wintypes.ULONG]

    alg = ctypes.c_void_p()
    if bcrypt.BCryptOpenAlgorithmProvider(ctypes.byref(alg), "SHA256",
                                          None, 0) != 0:
        raise OSError("BCryptOpenAlgorithmProvider 失败")
    try:
        obj_len = wintypes.ULONG()
        cb = wintypes.ULONG()
        if bcrypt.BCryptGetProperty(alg, "ObjectLength", ctypes.byref(obj_len),
                                    ctypes.sizeof(obj_len),
                                    ctypes.byref(cb), 0) != 0:
            raise OSError("BCryptGetProperty 失败")
        obj = ctypes.create_string_buffer(obj_len.value)
        h = ctypes.c_void_p()
        if bcrypt.BCryptCreateHash(alg, ctypes.byref(h), obj, obj_len.value,
                                   None, 0, 0) != 0:
            raise OSError("BCryptCreateHash 失败")
        try:
            with open(path, "rb") as fh:
                while True:
                    chunk = fh.read(1024 * 1024)
                    if not chunk:
                        break
                    if bcrypt.BCryptHashData(h, chunk, len(chunk), 0) != 0:
                        raise OSError("BCryptHashData 失败")
            out = ctypes.create_string_buffer(32)
            if bcrypt.BCryptFinishHash(h, out, 32, 0) != 0:
                raise OSError("BCryptFinishHash 失败")
            return out.raw
        finally:
            bcrypt.BCryptDestroyHash(h)
    finally:
        bcrypt.BCryptCloseAlgorithmProvider(alg, 0)


def _sha_short(path: str) -> str:
    try:
        return _cng_sha256(path).hex()[:16] + "…"
    except Exception:
        return "—"


def read_app_info(path: str) -> dict:
    """读取 APK / IPA / EXE 的可展示信息。

    返回 {"kind", "name", "fields": [(label, value), ...]}；解析失败时
    仍返回文件大小与 SHA-256，保证信息面板永远有内容。
    """
    path = os.path.abspath(path)
    try:
        kind = detect_kind(path)
    except Exception:
        kind = os.path.splitext(path)[1].lower().lstrip(".").upper() or "APP"
    try:
        size_s = _fmt_size(os.path.getsize(path))
    except Exception:
        size_s = "—"
    base = [("文件大小", size_s), ("SHA-256", _sha_short(path))]
    fields, name = [], os.path.basename(path)
    try:
        if kind == "APK":
            fields, name = _apk_info(path)
        elif kind == "IPA":
            fields, name = _ipa_info(path)
        elif kind == "MSI":
            fields, name = _msi_info(path)
        elif kind in ("EXE", "DLL"):
            fields, name = _exe_info(path)
        else:
            fields = [("类型", kind)]
    except Exception as exc:
        fields = [("解析状态", f"部分信息不可用（{type(exc).__name__}）")]
    return {"kind": kind, "name": name, "fields": fields + base}


# --------------------------- APK / AXML ---------------------------
def _axml_strings(data: bytes, start: int = 8):
    """解析 Android 二进制 XML 的 string pool（UTF-8 / UTF-16 两种编码）。"""
    try:
        ctype, hsize, _csize = struct.unpack_from("<HHI", data, start)
        if ctype != 0x0001:
            return []
        (scount, _stycount, flags,
         str_start, _sty_start) = struct.unpack_from("<IIIII", data, start + 8)
        offs = struct.unpack_from(f"<{scount}I", data, start + hsize)
    except Exception:
        return []
    utf8 = bool(flags & 0x100)

    def len8(p):
        n = data[p]
        if n & 0x80:
            return ((n & 0x7F) << 8) | data[p + 1], p + 2
        return n, p + 1

    def len16(p):
        n = struct.unpack_from("<H", data, p)[0]
        if n & 0x8000:
            return ((n & 0x7FFF) << 16) | struct.unpack_from("<H", data, p + 2)[0], p + 4
        return n, p + 2

    out = []
    for rel in offs:
        p = start + str_start + rel
        try:
            if utf8:
                _, p = len8(p)
                blen, p = len8(p)
                s = data[p:p + blen].decode("utf-8", "ignore")
            else:
                n, p = len16(p)
                s = data[p:p + n * 2].decode("utf-16-le", "ignore")
            out.append(s.rstrip("\x00"))
        except Exception:
            out.append("")
    return out


def _axml_start_element(data: bytes, pos: int, strings):
    """解析一个 START_ELEMENT 节点，返回 (tag, {attr: value})。"""
    _ns, name = struct.unpack_from("<II", data, pos + 16)
    (attr_start, attr_size, attr_count,
     _id, _cls, _sty) = struct.unpack_from("<HHHHHH", data, pos + 24)
    attrs = {}
    a0 = pos + 16 + attr_start
    for i in range(attr_count):
        a = a0 + i * attr_size
        if a + 20 > len(data):
            break
        _a_ns, a_name, raw = struct.unpack_from("<III", data, a)
        dtype = data[a + 15]
        dval = struct.unpack_from("<I", data, a + 16)[0]
        key = strings[a_name] if a_name < len(strings) else ""
        if not key:
            continue
        if dtype == 0x03:                     # TYPE_STRING
            val = (strings[raw] if raw != 0xFFFFFFFF and raw < len(strings)
                   else "")
        elif dtype in (0x10, 0x11):           # INT_DEC / INT_HEX
            val = str(dval if dval < 0x80000000 else dval - 0x100000000)
        elif dtype == 0x12:                   # TYPE_INT_BOOLEAN
            val = "true" if dval else "false"
        elif dtype == 0x01:                   # TYPE_REFERENCE
            val = f"@0x{dval:08x}"
        elif dtype == 0x04:                   # TYPE_FLOAT（矢量图 viewport）
            val = f"{struct.unpack('<f', struct.pack('<I', dval))[0]:g}"
        elif dtype in (0x1C, 0x1D, 0x1E, 0x1F):   # 颜色：统一成 #aarrggbb
            val = "#%08x" % dval
        elif raw != 0xFFFFFFFF and raw < len(strings):
            val = strings[raw]                # 尺寸等带单位的原始写法（24dp）
        else:
            val = ""
        attrs[key] = val
    return (strings[name] if name < len(strings) else ""), attrs


def _axml_walk(data: bytes):
    """顺序遍历 XML 节点：产出 ("start", tag, attrs) / ("end", tag)。"""
    strings = _axml_strings(data)
    try:
        limit = struct.unpack_from("<I", data, 4)[0] or len(data)
    except Exception:
        return
    limit = min(limit, len(data))
    pos = 8
    while pos + 16 <= limit:
        try:
            ctype, _hsize, csize = struct.unpack_from("<HHI", data, pos)
        except Exception:
            return
        if csize < 8 or pos + csize > len(data):
            return
        if ctype == 0x0102:
            tag, attrs = _axml_start_element(data, pos, strings)
            yield ("start", tag, attrs)
        elif ctype == 0x0103:
            try:
                _ns, name = struct.unpack_from("<II", data, pos + 16)
                tag = strings[name] if name < len(strings) else ""
            except Exception:
                tag = ""
            yield ("end", tag)
        pos += csize


def _axml_elements(data: bytes):
    """返回 [(tag, {attr: value})]，只解析 START_ELEMENT 节点。"""
    out = []
    try:
        for event in _axml_walk(data):
            if event[0] == "start":
                out.append((event[1], event[2]))
    except Exception:
        pass
    return out


def _axml_tree(data: bytes):
    """返回嵌套结构 [(tag, attrs, children)]，矢量图的 <group> 层级要用。"""
    roots = []
    stack = []
    try:
        for event in _axml_walk(data):
            if event[0] == "start":
                node = (event[1], event[2], [])
                (stack[-1][2] if stack else roots).append(node)
                stack.append(node)
            elif stack:
                stack.pop()
    except Exception:
        return roots
    return roots


def _apk_has_signing_block(path: str) -> bool:
    """检测中央目录前的 APK Signing Block（v2 / v3 签名）。"""
    try:
        with zipfile.ZipFile(path) as zf:
            cd = zf.start_dir
        if cd < 32:
            return False
        with open(path, "rb") as fh:
            fh.seek(cd - 24)
            tail = fh.read(24)
        return len(tail) == 24 and tail[8:] == b"APK Sig Block 42"
    except Exception:
        return False


def _text_manifest_elements(data: bytes):
    """兼容少数明文 AndroidManifest.xml。"""
    try:
        text = data.decode("utf-8", "ignore")
    except Exception:
        return []
    out = []
    for m in re.finditer(r"<([\w.-]+)([^>]*)/?>", text):
        attrs = {}
        for a in re.finditer(r'([\w:.-]+)\s*=\s*"([^"]*)"', m.group(2)):
            attrs[a.group(1).split(":")[-1]] = a.group(2)
        out.append((m.group(1), attrs))
    return out


def _resolve_text(table, value):
    """把清单里的 @0x7f… 字符串资源引用换成真实文案（应用名常被混淆成引用）。"""
    if table is None or not value:
        return value
    m = re.match(r"^@?0x([0-9a-fA-F]{6,8})$", str(value))
    if not m:
        return value
    entries = table.entries(int(m.group(1), 16))
    for default_only in (True, False):
        for entry in entries:
            if entry.complex or entry.value is None:
                continue
            if default_only and entry.config.get("locale"):
                continue
            text = table.text_of(entry.value)
            if text:
                return text
    return value


def _apk_info(path: str):
    with zipfile.ZipFile(path) as zf:
        names = zf.namelist()
        manifest = None
        table = None
        if "AndroidManifest.xml" in names:
            manifest = zf.read("AndroidManifest.xml")
            table = _load_arsc(zf)
        else:
            inner = [n for n in names if n.lower().endswith(".apk")]
            if inner:
                best = _pick_inner_apk(zf, inner)
                with zipfile.ZipFile(io.BytesIO(zf.read(best))) as sub:
                    subnames = sub.namelist()
                    if "AndroidManifest.xml" in subnames:
                        manifest = sub.read("AndroidManifest.xml")
                        table = _load_arsc(sub)
                    names = subnames

        if not manifest:
            elems = []
        elif manifest[:1] == b"<":
            elems = _text_manifest_elements(manifest)
        else:
            elems = _axml_elements(manifest)
        mattrs = {}
        for tag, attrs in elems:
            if tag == "manifest":
                mattrs = attrs
                break

        app_name = "—"
        min_sdk = target_sdk = launcher = "—"
        perms_list = []
        cur_act, main_seen, launcher_seen = None, False, False
        for tag, attrs in elems:
            if tag in ("activity", "activity-alias"):
                cur_act = attrs.get("name")
                main_seen = launcher_seen = False
            elif tag == "application":
                app_name = attrs.get("label") or app_name
                cur_act = None
            elif tag == "uses-sdk":
                min_sdk = attrs.get("minSdkVersion") or min_sdk
                target_sdk = attrs.get("targetSdkVersion") or target_sdk
            elif tag == "uses-permission":
                v = attrs.get("name")
                if v:
                    perms_list.append(v)
            elif tag == "action":
                if attrs.get("name") == "android.intent.action.MAIN":
                    main_seen = True
            elif tag == "category":
                if attrs.get("name") == "android.intent.category.LAUNCHER":
                    launcher_seen = True
                if main_seen and launcher_seen and cur_act and launcher == "—":
                    launcher = cur_act

        app_name = _resolve_text(table, app_name)

        v1 = any(n.upper().startswith("META-INF/")
                 and n.upper().endswith((".RSA", ".DSA", ".EC")) for n in names)
        v2 = _apk_has_signing_block(path)
        sig = " + ".join(x for x in (("v1" if v1 else ""),
                                    ("v2/v3" if v2 else "")) if x) or "未检测到"
        abis = sorted({n.split("/")[1] for n in names
                       if n.startswith("lib/") and n.count("/") >= 2})
        dex = sum(1 for n in names if re.fullmatch(r"classes\d*\.dex", n))

        fields = [
            ("包名", mattrs.get("package") or "—"),
            ("应用名", app_name),
            ("版本", mattrs.get("versionName") or "—"),
            ("版本号", mattrs.get("versionCode") or "—"),
            ("最低 SDK", min_sdk),
            ("目标 SDK", target_sdk),
            ("权限", f"{len(perms_list)} 项"),
            ("入口 Activity", launcher),
            ("签名方案", sig),
            ("DEX / ABI", f"{dex} 个 / {', '.join(abis[:3]) or '—'}"),
        ]
        return fields, (app_name if app_name != "—" else os.path.basename(path))


# --------------------------- IPA ---------------------------
def _ipa_info(path: str):
    with zipfile.ZipFile(path) as zf:
        plists = [n for n in zf.namelist() if n.endswith(".app/Info.plist")]
        if not plists:
            raise ExtractError("未找到 Info.plist")
        plists.sort(key=lambda n: n.count("/"))
        pl = plistlib.loads(zf.read(plists[0]))
        fam = pl.get("UIDeviceFamily") or []
        if isinstance(fam, (int, str)):
            fam = [fam]
        dev_map = {1: "iPhone", 2: "iPad", 3: "Apple TV", 4: "Apple Watch"}
        devices = ", ".join(sorted({dev_map.get(int(x), str(x)) for x in fam})) or "—"
        name = (pl.get("CFBundleDisplayName") or pl.get("CFBundleName")
                or os.path.basename(path))
        fields = [
            ("Bundle ID", pl.get("CFBundleIdentifier") or "—"),
            ("应用名", pl.get("CFBundleName") or "—"),
            ("版本", pl.get("CFBundleShortVersionString") or "—"),
            ("构建号", pl.get("CFBundleVersion") or "—"),
            ("最低系统", "iOS " + str(pl["MinimumOSVersion"])
             if pl.get("MinimumOSVersion") else "—"),
            ("设备族", devices),
            ("可执行文件", pl.get("CFBundleExecutable") or "—"),
            ("平台 / SDK", f"{pl.get('DTPlatformName') or '—'} / "
                           f"{pl.get('DTSDKName') or '—'}"),
            ("开发区域", pl.get("CFBundleDevelopmentRegion") or "—"),
        ]
        return fields, name


# --------------------------- EXE / PE ---------------------------
def _pe_version_blob(data: bytes, res_off: int, rva2off):
    def entries(off):
        if off + 16 > len(data):
            return []
        named, idc = struct.unpack_from("<HH", data, off + 12)
        out = []
        for i in range(named + idc):
            p = off + 16 + 8 * i
            if p + 8 > len(data):
                break
            out.append(struct.unpack_from("<II", data, p))
        return out

    def walk(off, depth, want=None):
        for name, off2 in entries(off):
            if want is not None and name != want:
                continue
            if off2 & 0x80000000:                # 指向下一层目录
                if depth < 3:
                    got = walk(res_off + (off2 & 0x7FFFFFFF), depth + 1)
                    if got:
                        return got
            else:                                 # IMAGE_RESOURCE_DATA_ENTRY
                de = res_off + off2
                if de + 8 > len(data):
                    continue
                rva, size = struct.unpack_from("<II", data, de)
                o = rva2off(rva)
                if o and 0 < size <= len(data) - o:
                    return data[o:o + min(size, 65536)]
        return None

    return walk(res_off, 0, 16)


def _vs_strings(blob: bytes):
    keys = ("CompanyName", "FileDescription", "FileVersion", "InternalName",
            "LegalCopyright", "OriginalFilename", "ProductName",
            "ProductVersion", "Comments", "LegalTrademarks", "SpecialBuild")
    out = {}
    for key in keys:
        needle = (key + "\x00").encode("utf-16-le")
        p = blob.find(needle)
        if p < 0:
            continue
        base = p + len(needle)
        cands = []
        for q in (base, (base + 3) & ~3):
            q = max(base, q)
            if q % 2:
                q += 1
            if q not in cands:
                cands.append(q)
        for start in cands:
            end = start
            while end + 1 < len(blob) and blob[end:end + 2] != b"\x00\x00":
                end += 2
            if end <= start:
                continue
            try:
                val = blob[start:end].decode("utf-16-le").strip("\x00 ").strip()
            except Exception:
                continue
            if val and sum(ch.isprintable() for ch in val) >= len(val) * 0.8:
                out[key] = val
                break
    return out


def _exe_info(path: str):
    import time

    with open(path, "rb") as fh:
        data = fh.read()
    if len(data) < 0x40 or data[:2] != b"MZ":
        raise ExtractError("不是有效 PE 文件")
    pe = struct.unpack_from("<I", data, 0x3C)[0]
    if pe + 24 > len(data) or data[pe:pe + 4] != b"PE\x00\x00":
        raise ExtractError("PE 头无效")
    machine, nsec, stamp, _, _, opt_size, _c = struct.unpack_from(
        "<HHIIIHH", data, pe + 4)
    opt = pe + 24
    magic = struct.unpack_from("<H", data, opt)[0]
    pe32p = magic == 0x20B
    _subsystem, dllchars = struct.unpack_from("<HH", data, opt + 68)
    nrva_off = opt + (108 if pe32p else 92)
    dd_off = opt + (112 if pe32p else 96)
    nrva = (struct.unpack_from("<I", data, nrva_off)[0]
            if nrva_off + 4 <= len(data) else 0)
    dirs = []
    for i in range(min(nrva, 16)):
        if dd_off + 8 * (i + 1) > len(data):
            break
        dirs.append(struct.unpack_from("<II", data, dd_off + 8 * i))

    sec_off = opt + opt_size
    sections = []
    for i in range(nsec):
        s = sec_off + 40 * i
        if s + 40 > len(data):
            break
        # IMAGE_SECTION_HEADER: Name[8] | VirtualSize | VirtualAddress |
        #                       SizeOfRawData | PointerToRawData
        vsize = struct.unpack_from("<I", data, s + 8)[0]
        vaddr = struct.unpack_from("<I", data, s + 12)[0]
        rawsize = struct.unpack_from("<I", data, s + 16)[0]
        rawptr = struct.unpack_from("<I", data, s + 20)[0]
        sections.append((vaddr, max(vsize, rawsize), rawptr))

    def rva2off(rva):
        for va, vs, raw in sections:
            if va <= rva < va + vs:
                return raw + rva - va
        return None

    version = {}
    res_rva = dirs[2][0] if len(dirs) > 2 else 0
    res_off = rva2off(res_rva) if res_rva else None
    if res_off:
        blob = _pe_version_blob(data, res_off, rva2off)
        if blob:
            version = _vs_strings(blob)

    arch = {0x014C: "x86 (32-bit)", 0x8664: "x64 (64-bit)",
            0xAA64: "ARM64", 0x01C0: "ARM", 0x0200: "IA64"}.get(
                machine, f"0x{machine:04X}")
    prot = "/".join(x for x in (
        ("ASLR" if dllchars & 0x0040 else ""),
        ("DEP" if dllchars & 0x0100 else ""),
        ("HEVA" if dllchars & 0x0020 else "")) if x) or "未启用"
    signed = bool(len(dirs) > 4 and dirs[4][1] > 0)
    ts = "—"
    if 0 < stamp < 4102444800:
        s = time.strftime("%Y-%m-%d", time.gmtime(stamp))
        # 可复现构建会把 timestamp 换成哈希，年份明显越界时标注
        ts = s if int(s[:4]) <= 2030 else "时间戳哈希"
    name = version.get("ProductName") or version.get("FileDescription") \
        or os.path.basename(path)
    fields = [
        ("产品", version.get("ProductName") or "—"),
        ("公司", version.get("CompanyName") or "—"),
        ("描述", version.get("FileDescription") or "—"),
        ("文件版本", version.get("FileVersion") or "—"),
        ("产品版本", version.get("ProductVersion") or "—"),
        ("架构", arch),
        ("编译时间", ts),
        ("保护特性", prot),
        ("签名", "Authenticode 已签名" if signed else "未签名"),
        ("节数量", f"{nsec} 个"),
    ]
    return fields, name


if __name__ == "__main__":
    import time

    if len(sys.argv) < 2:
        print("用法: python icon_extract.py <apk|ipa|exe|ico> [-o out.png]")
        raise SystemExit(1)
    t0 = time.time()
    try:
        result = extract_icon(sys.argv[1])
    except ExtractError as exc:
        print("ERROR:", exc)
        raise SystemExit(2)
    print(f"kind={result.kind} size={result.width}x{result.height} "
          f"source={result.source} elapsed={time.time() - t0:.2f}s")
    if "-o" in sys.argv:
        out = sys.argv[sys.argv.index("-o") + 1]
        result.image.save(out)
        print("saved ->", out)
