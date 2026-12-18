# -*- coding: utf-8 -*-
"""
svg_extract.py  -  轻量 SVG 栅格化（零新增第三方依赖）

只依赖标准库 xml.etree + 已有的 icon_extract 里的 path 折线化器。之所以不引入
cairosvg 之类的库：本项目的卖点是单文件、体积可控，cairosvg 会拖进 cairo 动态库。

支持范围（覆盖绝大多数图标类 SVG）：
  * 根 <svg> 的 viewBox / width / height / preserveAspectRatio(xMidYMid meet, none)
  * 元素：<g> <path> <rect>(含 rx/ry 圆角) <circle> <ellipse> <line>
          <polyline> <polygon> <defs> <use> <symbol>
  * transform：translate / scale / rotate(含中心) / matrix / skewX / skewY
  * 样式：fill / stroke / stroke-width / fill-opacity / stroke-opacity / opacity
          / fill-rule / display / visibility / style="..." 内联 CSS
  * 颜色：#rgb / #rrggbb / #aarrggbb / #rrggbbaa / rgb() / rgba() / 颜色名 /
          currentColor / url(#渐变取首色)
  * 抗锯齿：超采样后 LANCZOS 降采样

已知限制（图标场景基本遇不到）：不支持滤镜、蒙版、裁剪路径、文本渲染、图案填充；
fill-rule=nonzero 与 evenodd 一样按嵌套奇偶处理（同心圆环可正确挖空）。

对外主要暴露：
  * extract_svg(path)           -> (img, variants, source)  供 icon_extract 分发
  * render_svg_text(text,target)-> Image                    按 target 渲染
  * svg_variants(text, base)    -> [Image, ...]             各档位原生尺寸
  * looks_like_svg(data/text)   -> bool
"""
from __future__ import annotations

import gzip
import math
import os
import re
import xml.etree.ElementTree as ET

from PIL import Image, ImageColor, ImageDraw

# 复用 APK 矢量图标那套已经验证过的 path 解析器（折线化曲线/椭圆弧）
from icon_extract import _num, _vec_parse_path

# 导出档位（与 app.py 的 SIZES 去掉“原始”一致）
SVG_VARIANT_SIZES = (512, 256, 192, 128, 96, 64, 48)
_MAX_BASE = 1024     # 原始尺寸上限，避免超大 viewBox 造成巨图
_MIN_BASE = 64
_SS = 3              # 超采样倍数
_ARC_SEG = 48        # 圆/椭圆离散段数
_CORNER_SEG = 8      # 圆角矩形每角弧段数

_IDENTITY = (1.0, 0.0, 0.0, 1.0, 0.0, 0.0)


# --------------------------------------------------------------------------- #
# 识别
# --------------------------------------------------------------------------- #
def looks_like_svg(data) -> bool:
    """字节或文本是否是 SVG。"""
    if isinstance(data, bytes):
        if data[:2] == b"\x1f\x8b":          # gzip（.svgz）
            try:
                data = gzip.decompress(data[: _MAX_BASE * 16])
            except Exception:
                return False
        try:
            head = data[:4096].decode("utf-8-sig", "ignore")
        except Exception:
            return False
    else:
        head = str(data)[:4096]
    head = head.lstrip("\ufeff \t\r\n").lower()
    # 跳过 XML 声明 / 注释 / doctype，找到第一个真正的元素标签
    pos = 0
    while True:
        if head.startswith("<?xml", pos):
            end = head.find("?>", pos)
            if end < 0:
                return False
            pos = end + 2
        elif head.startswith("<!--", pos):
            end = head.find("-->", pos)
            if end < 0:
                return False
            pos = end + 3
        elif head.startswith("<!doctype", pos):
            end = head.find(">", pos)
            if end < 0:
                return False
            pos = end + 1
        else:
            break
        pos = len(head) - len(head[pos:].lstrip(" \t\r\n"))
    return head.startswith("<svg", pos) or head.startswith("<svg:", pos)


# --------------------------------------------------------------------------- #
# 变换矩阵：(a,b,c,d,e,f) -> x'=a*x+c*y+e, y'=b*x+d*y+f
# --------------------------------------------------------------------------- #
def _mat_mul(m1, m2):
    a1, b1, c1, d1, e1, f1 = m1
    a2, b2, c2, d2, e2, f2 = m2
    return (a1 * a2 + c1 * b2, b1 * a2 + d1 * b2,
            a1 * c2 + c1 * d2, b1 * c2 + d1 * d2,
            a1 * e2 + c1 * f2 + e1, b1 * e2 + d1 * f2 + f1)


def _parse_transform(value):
    m = _IDENTITY
    if not value:
        return m
    for name, args in re.findall(r"([A-Za-z]+)\s*\(([^)]*)\)", value):
        nums = [_num(x) for x in re.split(r"[\s,]+", args.strip()) if x.strip()]
        low = name.lower()
        if low == "matrix" and len(nums) >= 6:
            cur = tuple(nums[:6])
        elif low == "translate":
            cur = (1.0, 0.0, 0.0, 1.0, nums[0] if nums else 0.0,
                   nums[1] if len(nums) > 1 else 0.0)
        elif low == "scale":
            sx = nums[0] if nums else 1.0
            sy = nums[1] if len(nums) > 1 else sx
            cur = (sx, 0.0, 0.0, sy, 0.0, 0.0)
        elif low == "rotate":
            ang = math.radians(nums[0] if nums else 0.0)
            co, si = math.cos(ang), math.sin(ang)
            rot = (co, si, -si, co, 0.0, 0.0)
            if len(nums) >= 3:
                cx, cy = nums[1], nums[2]
                cur = _mat_mul(_mat_mul((1, 0, 0, 1, cx, cy), rot),
                               (1, 0, 0, 1, -cx, -cy))
            else:
                cur = rot
        elif low == "skewx":
            cur = (1.0, 0.0, math.tan(math.radians(nums[0] if nums else 0.0)),
                   1.0, 0.0, 0.0)
        elif low == "skewy":
            cur = (1.0, math.tan(math.radians(nums[0] if nums else 0.0)),
                   0.0, 1.0, 0.0, 0.0)
        else:
            continue
        m = _mat_mul(m, cur)
    return m


def _apply(m, pts):
    a, b, c, d, e, f = m
    return [(a * x + c * y + e, b * x + d * y + f) for x, y in pts]


# --------------------------------------------------------------------------- #
# 颜色 / 样式
# --------------------------------------------------------------------------- #
_NAMED_FALLBACK = {"currentcolor": (0, 0, 0, 255), "transparent": (0, 0, 0, 0)}


def _parse_color(value, defs=None, depth=0):
    """返回 (r,g,b,a)；无法解析返回 None。"""
    if not value or depth > 4:
        return None
    v = str(value).strip().lower()
    if v in ("none", ""):
        return None
    if v in _NAMED_FALLBACK:
        return _NAMED_FALLBACK[v]
    if v.startswith("url("):                       # 渐变取第一个 stop 的颜色
        ref = re.search(r"#([\w\-:]+)", v)
        if ref and defs is not None and depth < 3:
            node = defs.get(ref.group(1))
            if node is not None:
                for stop in node.iter():
                    if _tag(stop).lower() == "stop":
                        col = _parse_color(stop.get("stop-color") or
                                           _style(stop).get("stop-color"), defs, depth + 1)
                        if col:
                            return col
        return (128, 128, 128, 255)
    if v.startswith("rgb"):
        nums = [x for x in re.findall(r"[-+]?\d*\.?\d+%?", v)]
        if len(nums) >= 3:
            def ch(s):
                if s.endswith("%"):
                    return max(0, min(255, round(float(s[:-1]) * 255 / 100)))
                return max(0, min(255, round(float(s))))
            rgb = [ch(x) for x in nums[:3]]
            a = 255
            if len(nums) >= 4:
                a = max(0, min(255, round(float(nums[3]) * 255))) if not nums[3].endswith("%") \
                    else max(0, min(255, round(float(nums[3][:-1]) * 255 / 100)))
            return tuple(rgb) + (a,)
        return None
    try:
        if v.startswith("#"):
            h = v[1:]
            if len(h) == 3:                          # #rgb
                h = "".join(ch * 2 for ch in h) + "ff"
            elif len(h) == 4:                        # #rgba (SVG 2)
                h = "".join(ch * 2 for ch in h)
            elif len(h) == 6:                        # #rrggbb
                h = h + "ff"
            # 统一为 #rrggbbaa
            if len(h) == 8:
                return (int(h[0:2], 16), int(h[2:4], 16),
                        int(h[4:6], 16), int(h[6:8], 16))
            return None
        r, g, b = ImageColor.getrgb(v)[:3]
        return (r, g, b, 255)
    except Exception:
        return None


def _tag(el):
    return el.tag.rsplit("}", 1)[-1] if isinstance(el.tag, str) else ""


def _style(el):
    out = {}
    raw = el.get("style") or ""
    for decl in raw.split(";"):
        if ":" in decl:
            k, v = decl.split(":", 1)
            out[k.strip().lower()] = v.strip()
    return out


def _prop(el, name, inherited=None):
    st = _style(el)
    if name in st:
        return st[name]
    if el.get(name) is not None:
        return el.get(name)
    return inherited.get(name) if inherited else None


# --------------------------------------------------------------------------- #
# 几何：把元素转成若干折线子路径（用户坐标）
# --------------------------------------------------------------------------- #
def _poly_circle(cx, cy, rx, ry, seg=_ARC_SEG):
    return [(cx + rx * math.cos(2 * math.pi * i / seg),
             cy + ry * math.sin(2 * math.pi * i / seg)) for i in range(seg)]


def _points(value):
    nums = [_num(x) for x in re.findall(r"[-+]?(?:\d*\.\d+|\d+)(?:[eE][-+]?\d+)?", value or "")]
    return list(zip(nums[0::2], nums[1::2]))


def _rounded_rect(x, y, w, h, rx, ry):
    rx = max(0.0, min(rx, w / 2.0))
    ry = max(0.0, min(ry, h / 2.0))
    if rx <= 0 or ry <= 0:
        return [[(x, y), (x + w, y), (x + w, y + h), (x, y + h)]]
    pts = []
    corners = ((x + w - rx, y + ry, -math.pi / 2, 0),
               (x + w - rx, y + h - ry, 0, math.pi / 2),
               (x + rx, y + h - ry, math.pi / 2, math.pi),
               (x + rx, y + ry, math.pi, 3 * math.pi / 2))
    for cx, cy, a0, a1 in corners:
        for i in range(_CORNER_SEG + 1):
            a = a0 + (a1 - a0) * i / _CORNER_SEG
            pts.append((cx + rx * math.cos(a), cy + ry * math.sin(a)))
    return [pts]


def _geometry(el):
    """返回 (subpaths, closed) 或 None。"""
    tag = _tag(el).lower()
    g = el
    if tag == "path":
        return _vec_parse_path(g.get("d") or ""), True
    if tag == "rect":
        x, y = _num(g.get("x")), _num(g.get("y"))
        w, h = _num(g.get("width")), _num(g.get("height"))
        if w <= 0 or h <= 0:
            return None
        rx = _num(g.get("rx"), _num(g.get("ry")))
        ry = _num(g.get("ry"), rx)
        return _rounded_rect(x, y, w, h, rx, ry), True
    if tag == "circle":
        r = _num(g.get("r"))
        if r <= 0:
            return None
        return [_poly_circle(_num(g.get("cx")), _num(g.get("cy")), r, r)], True
    if tag == "ellipse":
        rx, ry = _num(g.get("rx")), _num(g.get("ry"))
        if rx <= 0 or ry <= 0:
            return None
        return [_poly_circle(_num(g.get("cx")), _num(g.get("cy")), rx, ry)], True
    if tag == "line":
        return [[(_num(g.get("x1")), _num(g.get("y1"))),
                 (_num(g.get("x2")), _num(g.get("y2")))]], False
    if tag in ("polyline", "polygon"):
        pts = _points(g.get("points"))
        if len(pts) < 2:
            return None
        if tag == "polygon":
            pts.append(pts[0])
        return [pts], tag == "polygon"
    return None


# --------------------------------------------------------------------------- #
# 填充遮罩：按嵌套奇偶挖空
# --------------------------------------------------------------------------- #
def _inside(x, y, poly):
    hit = False
    n = len(poly)
    for i in range(n):
        x1, y1 = poly[i]
        x2, y2 = poly[(i + 1) % n]
        if (y1 > y) != (y2 > y):
            xt = x1 + (y - y1) * (x2 - x1) / (y2 - y1)
            if xt > x:
                hit = not hit
    return hit


def _fill_mask(size_wh, polys, value):
    w, h = size_wh
    mask = Image.new("L", (w, h), 0)
    draw = ImageDraw.Draw(mask)
    depths = []
    for i, poly in enumerate(polys):
        if len(poly) < 3:
            depths.append(1)
            continue
        px_, py_ = poly[0]
        depth = sum(1 for j, other in enumerate(polys)
                    if j != i and len(other) >= 3 and _inside(px_, py_, other))
        depths.append(depth)
    for poly, depth in sorted(zip(polys, depths), key=lambda it: it[1]):
        if len(poly) >= 3:
            draw.polygon(poly, fill=value if depth % 2 == 0 else 0)
    return mask


# --------------------------------------------------------------------------- #
# 渲染
# --------------------------------------------------------------------------- #
_SKIP_TAGS = {"title", "desc", "metadata", "lineargradient", "radialgradient",
              "clippath", "mask", "filter", "pattern", "style", "symbol"}


def _render_nodes(canvas, nodes, matrix, scale, inherited, defs, depth):
    if depth > 12:
        return
    for el in nodes:
        if not isinstance(el.tag, str):
            continue
        tag = _tag(el).lower()
        if tag in _SKIP_TAGS:
            continue
        st = dict(inherited or {})
        for key in ("fill", "stroke", "stroke-width", "fill-opacity",
                    "stroke-opacity", "opacity", "fill-rule", "display",
                    "visibility"):
            v = _prop(el, key, inherited)
            if v is not None:
                st[key] = v
        if str(st.get("display", "")).lower() == "none" or \
           str(st.get("visibility", "")).lower() == "hidden":
            continue

        local = _mat_mul(matrix, _parse_transform(el.get("transform")))

        if tag == "use":
            ref = el.get("href") or el.get("{http://www.w3.org/1999/xlink}href") or ""
            target = defs.get(ref.lstrip("#"))
            if target is not None and ref.lstrip("#") != el.get("data-seen"):
                off = (1.0, 0.0, 0.0, 1.0, _num(el.get("x")), _num(el.get("y")))
                _render_nodes(canvas, [target], _mat_mul(local, off), scale,
                              st, defs, depth + 1)
            continue
        if tag == "g" or tag == "svg" or tag == "a":
            _render_nodes(canvas, list(el), local, scale, st, defs, depth + 1)
            continue

        geom = _geometry(el)
        if not geom:
            continue
        subpaths, closed = geom
        polys = [_apply(local, pts) for pts in subpaths]
        opacity = max(0.0, min(1.0, _num(st.get("opacity"), 1.0)))
        if opacity <= 0:
            continue

        fill = _parse_color(st.get("fill"), defs)
        if fill and closed:
            fo = max(0.0, min(1.0, _num(st.get("fill-opacity"), 1.0))) * opacity
            alpha = int(round(fill[3] * fo))
            if alpha > 0:
                mask = _fill_mask(canvas.size, polys, alpha)
                if mask.getbbox():
                    solid = Image.new("RGBA", canvas.size, fill[:3] + (255,))
                    canvas.paste(solid, (0, 0), mask)

        stroke = _parse_color(st.get("stroke"), defs)
        if stroke:
            so = max(0.0, min(1.0, _num(st.get("stroke-opacity"), 1.0))) * opacity
            alpha = int(round(stroke[3] * so))
            width = _num(st.get("stroke-width"), 1.0) * scale
            width = max(1, int(round(width)))
            if alpha > 0:
                smask = Image.new("L", canvas.size, 0)
                draw = ImageDraw.Draw(smask)
                for poly in polys:
                    if len(poly) >= 2:
                        draw.line(poly, fill=alpha, width=width, joint="curve")
                        if closed and len(poly) >= 3:
                            draw.line([poly[-1], poly[0]], fill=alpha,
                                      width=width, joint="curve")
                if smask.getbbox():
                    solid = Image.new("RGBA", canvas.size, stroke[:3] + (255,))
                    canvas.paste(solid, (0, 0), smask)


def _view_info(root):
    """返回 (vb, aspect, intrinsic)。vb=(minx,miny,w,h) 或 None。"""
    vbv = root.get("viewBox") or root.get("viewbox")
    vb = None
    if vbv:
        nums = [_num(x) for x in re.split(r"[\s,]+", vbv.strip()) if x.strip()]
        if len(nums) == 4 and nums[2] > 0 and nums[3] > 0:
            vb = tuple(nums)
    wv, hv = root.get("width"), root.get("height")
    wnum = _num(wv, None) if wv and "%" not in wv and "em" not in wv else None
    hnum = _num(hv, None) if hv and "%" not in hv and "em" not in hv else None
    if vb:
        bw, bh = vb[2], vb[3]
    elif wnum and hnum:
        bw, bh = wnum, hnum
    else:
        bw = bh = 512.0
    intrinsic = max(bw, bh)
    if vb and ((wnum and wnum > 0 and hnum and hnum > 0) or wnum or hnum):
        # width/height 给了明确像素时，以其较大者为原始尺寸更贴近作者意图
        if wnum and hnum:
            intrinsic = max(wnum, hnum)
    return vb, bw / bh, max(_MIN_BASE, min(_MAX_BASE, int(round(intrinsic))))


def render_svg_text(text, target):
    """把 SVG 文本渲染成 RGBA 图，最长边约等于 target（保持宽高比）。"""
    target = max(16, min(_MAX_BASE, int(target)))
    try:
        root = ET.fromstring(text if isinstance(text, str) else text.decode("utf-8-sig", "ignore"))
    except Exception as exc:
        raise ValueError(f"SVG 解析失败：{exc}") from exc
    if _tag(root).lower() != "svg":
        raise ValueError("不是 SVG 文档")

    vb, aspect, _ = _view_info(root)
    if aspect >= 1:
        W, H = target, max(1, int(round(target / aspect)))
    else:
        H, W = target, max(1, int(round(target * aspect)))
    cw, ch = W * _SS, H * _SS

    if vb:
        minx, miny, vw, vh = vb
        preserve = (root.get("preserveAspectRatio") or "").strip().lower()
        if preserve.startswith("none"):
            sx, sy = cw / vw, ch / vh
        else:
            s = min(cw / vw, ch / vh)
            sx = sy = s
        tx = (cw - vw * sx) / 2.0 - minx * sx
        ty = (ch - vh * sy) / 2.0 - miny * sy
        base = (sx, 0.0, 0.0, sy, tx, ty)
        scale = max(sx, sy)
    else:
        bw = W / _SS
        bh = H / _SS
        sx, sy = cw / bw, ch / bh
        base = (sx, 0.0, 0.0, sy, 0.0, 0.0)
        scale = max(sx, sy)

    defs = {}
    for el in root.iter():
        if el.get("id"):
            defs[el.get("id")] = el

    canvas = Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
    _render_nodes(canvas, list(root), base, scale, {}, defs, 0)
    return canvas.resize((W, H), Image.LANCZOS)


def render_svg_file(path, target):
    data = open(path, "rb").read()
    if data[:2] == b"\x1f\x8b":
        data = gzip.decompress(data)
    return render_svg_text(data, target)


def svg_variants(text, base_img=None):
    """按各档位尺寸矢量原生渲染，返回变体列表（含原始尺寸）。"""
    out = []
    if base_img is not None:
        out.append(base_img)
    for size in SVG_VARIANT_SIZES:
        try:
            out.append(render_svg_text(text, size))
        except Exception:
            continue
    return out


def extract_svg(path: str):
    """icon_extract.extract_icon 的分发目标：返回 (img, variants, source)。"""
    data = open(path, "rb").read()
    if data[:2] == b"\x1f\x8b":
        try:
            data = gzip.decompress(data)
        except Exception as exc:
            raise ValueError(f"SVG 解压失败：{exc}") from exc
    _, _, intrinsic = _view_info_from_text(data)
    img = render_svg_text(data, intrinsic)
    return img, svg_variants(data, img), os.path.basename(path)


def _view_info_from_text(data):
    try:
        root = ET.fromstring(data if isinstance(data, str) else data.decode("utf-8-sig", "ignore"))
        return _view_info(root)
    except Exception:
        return None, 1.0, 512


def extract_svg_bytes(data: bytes, source_name="SVG"):
    """网络/剪贴板得到的 SVG 字节 -> (img, variants)。"""
    if data[:2] == b"\x1f\x8b":
        data = gzip.decompress(data)
    _, _, intrinsic = _view_info_from_text(data)
    img = render_svg_text(data, intrinsic)
    return img, svg_variants(data, img)
