# -*- mode: python ; coding: utf-8 -*-
"""
icons.spec —— 一次构建两个目标（Python 3.10 + PyInstaller 6，
Windows 10 1903+ / 11，系统预装 .NET Framework 4.8）。
版本号取自 app.py 的 APP_VERSION，构建收尾自动打包 ZIP 并清理 dist：

  1) dist/IcoPick-<ver>.exe              单文件便携版（PyInstaller onefile）
  2) dist/IcoPick-Portable-<ver>.zip     绿色免安装版（压缩包，内含
     IcoPick-Portable-<ver>/IcoPick-Portable.exe + App/ 依赖目录）

关键优化：剔掉 Tcl/Tk 里用不到的数据文件（时区库 609 个、语言包 143 个、
tk 示例图片、qrcode 测试用例）。PyInstaller 单文件每次启动都要把这些文件
解包到临时目录，条目数从 1063 降到约 290，启动时间显著下降。
"""
import os
import re
import shutil

MANIFEST = os.path.join(SPECPATH, "app.manifest")

with open(os.path.join(SPECPATH, "app.py"), encoding="utf-8") as _fh:
    VER = re.search(r'^APP_VERSION\s*=\s*"([^"]+)"', _fh.read(), re.M).group(1)
EXE_NAME = f"IcoPick-{VER}"
PORTABLE_NAME = f"IcoPick-Portable-{VER}"

TKDND = os.path.join(
    os.path.dirname(os.path.dirname(__import__("tkinterdnd2").__file__)),
    "tkinterdnd2", "tkdnd", "win-x64")

SKIP_PREFIX = (
    "_tcl_data/tzdata",      # Tcl clock 时区库，本项目不用
    "_tcl_data/msgs",        # Tcl 本地化消息
    "_tk_data/msgs",         # Tk 本地化消息
    "_tk_data/images",       # Tk 示例图片
    "qrcode/tests",          # 测试用例
)

# Tcl 编码表：只保留各语言 Windows 系统代码页所需，其余（EUC/JIS/ISO2022/Mac 等）全部剔除
KEEP_ENCODING = {
    "ascii.enc", "iso8859-1.enc", "iso8859-15.enc", "cp874.enc",
    "cp1250.enc", "cp1251.enc", "cp1252.enc", "cp1253.enc", "cp1254.enc",
    "cp1255.enc", "cp1256.enc", "cp1257.enc", "cp1258.enc",
    "cp932.enc", "cp936.enc", "cp949.enc", "cp950.enc",
}

# Win10 1903+ 系统自带 UCRT；不再随包携带，省 1.1 MB
SKIP_BINARIES = {"ucrtbase.dll"}

EXCLUDES = [
    "numpy", "pandas", "matplotlib", "scipy", "PyQt5", "PySide2",
    "IPython", "pytest", "lxml",
    "PIL.ImageQt", "PIL.ImageShow", "PIL.AvifImagePlugin", "PIL._avif",
    "PIL.ImageFont", "PIL._imagingft",
    "PIL.ImageCms", "PIL._imagingcms", "PIL.ImageMath", "PIL._imagingmath",
    "unittest", "pydoc", "doctest", "pdb", "lib2to3",
    # 网络下载走系统 WinHTTP（schannel），无需 Python 的 ssl/OpenSSL 栈（约 4 MB）
    "ssl", "_ssl", "hashlib", "_hashlib",
    "urllib.request", "urllib.error", "http", "http.client",
]

a = Analysis(
    ["app.py"],
    pathex=[],
    binaries=[],
    datas=[
        (os.path.join(TKDND, "*"), "tkinterdnd2/tkdnd/win-x64"),
        ("assets/app.ico", "."),
        ("assets/app.png", "."),
        ("assets/mei.tag", "."),      # 解包目录标记：下次启动可安全清理残留
        (os.path.join(SPECPATH, "..", "docs", "收款-微信.png"), "docs"),
        (os.path.join(SPECPATH, "..", "docs", "收款-支付宝.png"), "docs"),
    ],
    hiddenimports=["tkinterdnd2", "svg_extract"],
    hookspath=[],
    hooksconfig={},
    runtime_hooks=[],
    excludes=EXCLUDES,
    noarchive=False,
    optimize=2,
)


def _keep(entry):
    name = entry[0].replace("\\", "/")
    if name.startswith("_tcl_data/encoding/"):
        return name.rsplit("/", 1)[-1].lower() in KEEP_ENCODING
    return not any(name.startswith(p) for p in SKIP_PREFIX)


a.datas = [d for d in a.datas if _keep(d)]
a.binaries = [b for b in a.binaries if _keep(b)
              and os.path.basename(b[0]).lower() not in SKIP_BINARIES]

pyz = PYZ(a.pure)

# ---- 1) 单文件便携版 ----
exe_one = EXE(
    pyz,
    a.scripts,
    a.binaries,
    a.datas,
    [],
    name=EXE_NAME,
    debug=False,
    bootloader_ignore_signals=False,
    strip=False,
    upx=False,
    console=False,
    disable_windowed_traceback=False,
    icon="assets/app.ico",
    manifest=MANIFEST,
)

# ---- 2) 绿色免安装版（目录） ----
exe_dir = EXE(
    pyz,
    a.scripts,
    [],
    exclude_binaries=True,
    name="IcoPick-Portable",
    debug=False,
    bootloader_ignore_signals=False,
    strip=False,
    upx=False,
    console=False,
    disable_windowed_traceback=False,
    icon="assets/app.ico",
    manifest=MANIFEST,
    contents_directory="App",
)

coll = COLLECT(
    exe_dir,
    a.binaries,
    a.datas,
    strip=False,
    upx=False,
    name=PORTABLE_NAME,
)

# ---- 收尾：绿色包压成 ZIP，dist 只留最终两个产物 ----
shutil.make_archive(os.path.join(DISTPATH, PORTABLE_NAME), "zip",
                    root_dir=DISTPATH, base_dir=PORTABLE_NAME)
shutil.rmtree(os.path.join(DISTPATH, PORTABLE_NAME))

_keep = {EXE_NAME + ".exe", PORTABLE_NAME + ".zip"}
for _entry in os.listdir(DISTPATH):
    if _entry not in _keep:
        _path = os.path.join(DISTPATH, _entry)
        if os.path.isdir(_path):
            shutil.rmtree(_path)
        else:
            os.remove(_path)

print(f"[dist] 最终产物: {EXE_NAME}.exe  {PORTABLE_NAME}.zip")
