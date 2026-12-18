# -*- coding: utf-8 -*-
"""生成 app.ico / app.png / app_small.png（程序图标 / 窗口图标 / 任务栏图标）。

每个尺寸单独渲染（4 倍超采样后缩回），不做整张缩小，避免小尺寸发糊。
所有尺寸统一「蓝底 + 白色卡片 + ICO 字标」，小尺寸只调整留白与字号，
保证标题栏、任务栏、资源管理器看到的是同一枚图标：
  * >= 48px：常规留白
  * 24~47px：卡片放大、字标加重
  * < 24px：卡片更满、字标更大（16px 仍可读出 ICO）
"""
import os

from PIL import Image, ImageDraw, ImageFont

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT_ICO = os.path.join(ROOT, "assets", "app.ico")
OUT_PNG = os.path.join(ROOT, "assets", "app.png")
PREVIEW_PNG = os.path.join(ROOT, "tests", "app_icon_preview.png")

BLUE = (43, 108, 240, 255)
BLUE_D = (24, 74, 178, 255)
WHITE = (255, 255, 255, 255)

SIZES = (16, 20, 24, 32, 40, 48, 64, 96, 128, 256)
SS = 4                      # 超采样倍数

FONT_BOLD = "C:/Windows/Fonts/segoeuib.ttf"
FONT_FALLBACK = "C:/Windows/Fonts/arialbd.ttf"


def load_font(px):
    for path in (FONT_BOLD, FONT_FALLBACK):
        try:
            return ImageFont.truetype(path, max(4, int(px)))
        except Exception:
            continue
    return ImageFont.load_default()


def build(size: int) -> Image.Image:
    S = size * SS
    img = Image.new("RGBA", (S, S), (0, 0, 0, 0))

    # 底板：渐变画在独立图层，再套圆角蒙版，四角都是圆角
    grad = Image.new("RGBA", (S, S), BLUE)
    gd = ImageDraw.Draw(grad)
    for i in range(S):
        t = min(1.0, i / (S * 0.78))
        gd.line([(0, i), (S - 1, i)],
                fill=(int(BLUE[0] + (BLUE_D[0] - BLUE[0]) * t),
                      int(BLUE[1] + (BLUE_D[1] - BLUE[1]) * t),
                      int(BLUE[2] + (BLUE_D[2] - BLUE[2]) * t), 255))
    mask = Image.new("L", (S, S), 0)
    ImageDraw.Draw(mask).rounded_rectangle([0, 0, S - 1, S - 1],
                                           radius=int(S * 0.22), fill=255)
    img.paste(grad, (0, 0), mask)
    d = ImageDraw.Draw(img)

    if size >= 48:
        pad, font_ratio = 0.155, 0.265
    elif size >= 24:
        pad, font_ratio = 0.105, 0.345
    else:
        pad, font_ratio = 0.080, 0.420

    card_w = S * (1 - 2 * pad)
    card_h = card_w * 0.78
    card = [(S - card_w) / 2, (S - card_h) / 2,
            (S + card_w) / 2, (S + card_h) / 2]
    d.rounded_rectangle(card, radius=card_w * 0.13, fill=WHITE)

    font = load_font(S * font_ratio)
    d.text((S / 2, S / 2 + S * 0.010), "ICO", font=font, fill=BLUE, anchor="mm")

    return img.resize((size, size), Image.LANCZOS)


def main():
    frames = {s: build(s) for s in SIZES}
    base = frames[max(SIZES)]
    base.save(OUT_ICO, format="ICO",
              sizes=[(s, s) for s in SIZES],
              append_images=[])
    # PIL 的 ICO 保存只接受单图 + sizes 缩放，这里改为手工写多帧，保证每帧独立渲染
    import struct
    blobs = []
    for s in SIZES:
        buf = _png_bytes(frames[s])
        blobs.append((s, buf))
    _write_ico(OUT_ICO, blobs)

    frames[256].save(OUT_PNG)

    # 小尺寸检查图
    sheet_w = sum(s * 6 + 14 for s in SIZES[:7]) + 14
    sheet = Image.new("RGBA", (sheet_w, 256), (243, 243, 243, 255))
    x = 14
    for s in SIZES[:7]:
        sheet.alpha_composite(frames[s].resize((s * 6, s * 6), Image.NEAREST),
                              (x, 246 - s * 6))
        x += s * 6 + 14
    sheet.save(PREVIEW_PNG)
    print("saved", OUT_ICO, "frames", len(blobs))


def _png_bytes(im: Image.Image) -> bytes:
    import io
    buf = io.BytesIO()
    im.save(buf, format="PNG", optimize=True)
    return buf.getvalue()


def _write_ico(path: str, frames):
    """手写 ICO：每帧都是独立渲染好的 PNG。"""
    import struct
    n = len(frames)
    header = struct.pack("<HHH", 0, 1, n)
    offset = 6 + 16 * n
    entries, data = b"", b""
    for size, blob in frames:
        w = 0 if size >= 256 else size
        entries += struct.pack("<BBBBHHII", w, w, 0, 0, 1, 32,
                               len(blob), offset + len(data))
        data += blob
    with open(path, "wb") as fh:
        fh.write(header + entries + data)


if __name__ == "__main__":
    main()
