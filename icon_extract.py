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
import os
import plistlib
import re
import struct
import sys
import zipfile

from PIL import Image, ImageOps

IMAGE_EXTS = (".png", ".webp", ".jpg", ".jpeg", ".bmp",
              ".tif", ".tiff", ".jfif", ".jpe")

APP_FORMATS_TEXT = "apk / ipa / exe / ico"
IMAGE_FORMATS_TEXT = "png / jpg / webp / bmp / tif"
SUPPORTED_TEXT = APP_FORMATS_TEXT + " / " + IMAGE_FORMATS_TEXT

DENSITY = {"ldpi": 120, "mdpi": 160, "hdpi": 240, "xhdpi": 320, "xxhdpi": 480, "xxxhdpi": 640}

# Windows 下只认 exe（PE 可执行）与 ico，dll / scr / cpl 等一律不支持
PE_EXT = {".exe"}
ARCHIVE_EXT = {".apk", ".apks", ".xapk", ".apkm", ".ipa"}
BLOCKED_EXT = {".gif", ".dll", ".scr", ".cpl", ".ocx", ".mun", ".pyd", ".sys", ".efi", ".msi"}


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
        return self.kind in ("APK", "IPA", "EXE")

    def __repr__(self) -> str:  # pragma: no cover
        return f"<IconResult {self.kind} {self.width}x{self.height} {self.source}>"


# --------------------------------------------------------------------------- #
# 类型探测
# --------------------------------------------------------------------------- #
def detect_kind(path: str) -> str:
    ext = os.path.splitext(path)[1].lower()
    try:
        with open(path, "rb") as fh:
            head = fh.read(8)
    except OSError as exc:
        raise ExtractError(f"文件无法读取：{exc}") from exc

    # Windows 侧只提供 exe / ico 两种原生图标格式，其余可执行类扩展名直接拒绝
    if ext in BLOCKED_EXT:
        raise ExtractError(f"不支持的格式：{ext}")

    if head[:2] == b"MZ":
        return "EXE"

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

    if ext == ".ico":
        return "ICO"
    if ext in PE_EXT:
        return "EXE"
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
def _image_size(data: bytes):
    try:
        with Image.open(io.BytesIO(data)) as im:
            return im.size
    except Exception:
        return None


def _load_image(data: bytes):
    try:
        with Image.open(io.BytesIO(data)) as im:
            return im.convert("RGBA")
    except Exception:
        return None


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
                # XAPK / APKS / APKM：取体积最大的内层 APK
                best = max(inner, key=lambda n: zf.getinfo(n).file_size)
                data = zf.read(best)
                with zipfile.ZipFile(io.BytesIO(data)) as sub:
                    img, variants, src = _extract_apk_zip(sub)
                return img, variants, f"{best} → {src}"
        return _extract_apk_zip(zf)


def _apk_rank(name: str, size):
    """排序键：名字优先级 > 像素面积 > 方形优先于圆形。"""
    base = name.lower().rsplit("/", 1)[-1]
    if any(k in base for k in ("notification", "splash", "banner", "background",
                               "status_bar", "ic_stat")):
        bucket = 0
    elif "ic_launcher" in base or "launcher" in base:
        bucket = 3
    elif any(k in base for k in ("app_icon", "appicon", "app_logo", "ic_app")):
        bucket = 2
    elif "icon" in base:
        bucket = 2
    elif "logo" in base:
        bucket = 1
    else:
        bucket = 0
    return (bucket, size[0] * size[1], 0 if "round" not in base else -1)


def _extract_apk_zip(zf: zipfile.ZipFile):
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
        if not low.endswith(IMAGE_EXTS):
            continue
        if not (low.startswith("res/") or low.startswith("assets/") or "/res/" in low):
            continue
        if info.file_size > 8 * 1024 * 1024:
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


def _composite(fg: Image.Image, bg):
    side = max(fg.size)
    canvas = Image.new("RGBA", (side, side), (0, 0, 0, 0))
    if isinstance(bg, tuple):
        canvas.paste(Image.new("RGBA", (side, side), bg + (255,)), (0, 0))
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
    """直接解码内存中的图片（网络下载 / 拖拽得到的数据）。"""
    if not data:
        raise ExtractError("图片数据为空")
    try:
        with Image.open(io.BytesIO(data)) as im:
            im = ImageOps.exif_transpose(im)
            img = im.convert("RGBA")
    except Exception as exc:
        raise ExtractError(f"图片无法解码：可能不是图片或已损坏（{exc}）") from exc
    return IconResult(img, "IMAGE", source_name, [img])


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
        elif kind == "EXE":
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


def _axml_elements(data: bytes):
    """返回 [(tag, {attr: value})]，只解析 START_ELEMENT 节点。"""
    strings = _axml_strings(data)
    out = []
    try:
        limit = struct.unpack_from("<I", data, 4)[0] or len(data)
    except Exception:
        return out
    limit = min(limit, len(data))
    pos = 8
    while pos + 16 <= limit:
        ctype, _hsize, csize = struct.unpack_from("<HHI", data, pos)
        if csize < 8 or pos + csize > len(data):
            break
        if ctype == 0x0102:                       # RES_XML_START_ELEMENT_TYPE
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
                if dtype == 0x03:                 # TYPE_STRING
                    val = (strings[raw] if raw != 0xFFFFFFFF and raw < len(strings)
                           else "")
                elif dtype in (0x10, 0x11):      # INT_DEC / INT_HEX
                    val = str(dval if dval < 0x80000000 else dval - 0x100000000)
                elif dtype == 0x12:               # TYPE_INT_BOOLEAN
                    val = "true" if dval else "false"
                elif dtype == 0x01:               # TYPE_REFERENCE
                    val = f"@0x{dval:08x}"
                else:
                    val = "" if raw == 0xFFFFFFFF else str(dval)
                attrs[key] = val
            out.append((strings[name] if name < len(strings) else "", attrs))
        pos += csize
    return out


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


def _apk_info(path: str):
    with zipfile.ZipFile(path) as zf:
        names = zf.namelist()
        manifest = None
        if "AndroidManifest.xml" in names:
            manifest = zf.read("AndroidManifest.xml")
        else:
            inner = [n for n in names if n.lower().endswith(".apk")]
            if inner:
                best = max(inner, key=lambda n: zf.getinfo(n).file_size)
                with zipfile.ZipFile(io.BytesIO(zf.read(best))) as sub:
                    subnames = sub.namelist()
                    if "AndroidManifest.xml" in subnames:
                        manifest = sub.read("AndroidManifest.xml")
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
