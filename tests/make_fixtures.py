# -*- coding: utf-8 -*-
"""生成测试用 APK / XAPK / IPA 假样本。"""
import os
import plistlib
import zipfile

from PIL import Image, ImageDraw

HERE = os.path.dirname(os.path.abspath(__file__))


def icon(size, color, text=""):
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    d.rounded_rectangle([0, 0, size - 1, size - 1], radius=size // 6, fill=color)
    if text:
        d.text((size * 0.3, size * 0.4), text, fill=(255, 255, 255, 255))
    return img


def png_bytes(size, color, text=""):
    import io

    buf = io.BytesIO()
    icon(size, color, text).save(buf, "PNG")
    return buf.getvalue()


MANIFEST = b"\x03\x00\x08\x00" + b"\x00" * 64  # 占位，仅用于类型识别

ADAPTIVE_XML = """<?xml version="1.0" encoding="utf-8"?>
<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">
    <background android:drawable="@color/ic_launcher_background"/>
    <foreground android:drawable="@mipmap/ic_launcher_foreground"/>
</adaptive-icon>
"""

COLORS_XML = """<?xml version="1.0" encoding="utf-8"?>
<resources>
    <color name="ic_launcher_background">#FF2B6CF0</color>
</resources>
"""


def build_legacy_apk(path):
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as zf:
        zf.writestr("AndroidManifest.xml", MANIFEST)
        zf.writestr("classes.dex", b"dex\n035\x00" + b"\x00" * 32)
        zf.writestr("res/mipmap-mdpi/ic_launcher.png", png_bytes(48, (60, 120, 200, 255)))
        zf.writestr("res/mipmap-hdpi/ic_launcher.png", png_bytes(72, (60, 120, 200, 255)))
        zf.writestr("res/mipmap-xhdpi/ic_launcher.png", png_bytes(96, (60, 120, 200, 255)))
        zf.writestr("res/mipmap-xxhdpi/ic_launcher.png", png_bytes(144, (60, 120, 200, 255)))
        zf.writestr("res/mipmap-xxxhdpi/ic_launcher.png", png_bytes(192, (60, 120, 200, 255)))
        zf.writestr("res/mipmap-xxxhdpi/ic_launcher_round.png", png_bytes(192, (20, 60, 140, 255)))
        zf.writestr("res/drawable-xhdpi/splash_banner.png", png_bytes(720, (240, 240, 240, 255)))


def build_adaptive_apk(path):
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as zf:
        zf.writestr("AndroidManifest.xml", MANIFEST)
        zf.writestr("res/mipmap-anydpi-v26/ic_launcher.xml", ADAPTIVE_XML)
        zf.writestr("res/values/colors.xml", COLORS_XML)
        zf.writestr("res/mipmap-xxxhdpi/ic_launcher_foreground.png",
                    png_bytes(432, (255, 255, 255, 255)))
        zf.writestr("res/mipmap-xxxhdpi/ic_launcher.png", png_bytes(192, (30, 30, 30, 255)))


def build_xapk(path, inner_apk):
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as zf:
        zf.write(inner_apk, "com.demo.app.apk")
        zf.writestr("manifest.json", b'{"package_name":"com.demo.app"}')


def build_ipa(path):
    plist = {
        "CFBundleIdentifier": "com.demo.app",
        "CFBundleName": "Demo",
        "CFBundleIconName": "AppIcon",
        "CFBundleIcons": {
            "CFBundlePrimaryIcon": {
                "CFBundleIconFiles": ["AppIcon60x60"],
                "CFBundleIconName": "AppIcon",
            }
        },
    }
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as zf:
        zf.writestr("Payload/Demo.app/Info.plist", plistlib.dumps(plist, fmt=plistlib.FMT_BINARY))
        zf.writestr("Payload/Demo.app/Demo", b"\xcf\xfa\xed\xfe" + b"\x00" * 64)
        zf.writestr("Payload/Demo.app/AppIcon60x60@2x.png", png_bytes(120, (200, 60, 60, 255)))
        zf.writestr("Payload/Demo.app/AppIcon60x60@3x.png", png_bytes(180, (200, 60, 60, 255)))
        zf.writestr("Payload/Demo.app/AppIcon76x76@2x~ipad.png", png_bytes(152, (200, 60, 60, 255)))
        zf.writestr("Payload/Demo.app/Assets.car", b"\x00" * 128)


if __name__ == "__main__":
    legacy = os.path.join(HERE, "demo_legacy.apk")
    adaptive = os.path.join(HERE, "demo_adaptive.apk")
    xapk = os.path.join(HERE, "demo_bundle.xapk")
    ipa = os.path.join(HERE, "demo.ipa")
    build_legacy_apk(legacy)
    build_adaptive_apk(adaptive)
    build_xapk(xapk, legacy)
    build_ipa(ipa)
    for p in (legacy, adaptive, xapk, ipa):
        print("built", p, os.path.getsize(p), "bytes")
