# IcoPick · Icon Extractor/Generator · QR Code Scanner/Generator

[简体中文](README.md) | English

IcoPick is a small Windows desktop utility (Python + tkinter, custom-drawn borderless UI) for extracting icons from application packages, converting images into icons, and generating/scanning QR codes.

Project: <https://github.com/micowisp/IcoPick>

License: MIT

![Main window](docs/screenshot-main.png)

![Embedded QR panel](docs/screenshot-qr-panel.png)

![App info bar](docs/screenshot-appinfo.png)

## Features

- **Icon extraction**: apk / apks / xapk / apkm (resolves the manifest's icon resource ID through resources.arsc, so resource-obfuscated packages work too; adaptive-icon compositing and vector drawable rasterising included), ipa (CFBundleIcons, CgBI PNG supported), exe / dll (parses PE RT_GROUP_ICON directly, falls back to PrivateExtractIcons), msi (walks the Icon / Binary streams of the OLE compound file for an embedded ico or a program icon), ico (all frames)
- **Icon conversion**: png / jpg / webp / bmp / tif to png / ico (multi-size ICO ≤256), with rounded corners and size presets
- **App info**: after loading an APK / IPA / EXE / DLL / MSI, a panel docked to the bottom of the window shows package name, version, SDK, signature and other fields; click to copy
- **QR generation**: highly customizable generation with SVG export (size 50–500, error-correction level, margin, background color, transparency, center logo, live preview)
- **QR scanning**: import images or capture the screen to scan QR codes; content is copied automatically and links open automatically; batch scanning of multiple codes
- **Import methods**: drag & drop files, drag & drop image URLs, command-line arguments, file picker
- **Other**: single instance, Per-Monitor V2 DPI awareness (100%–200%; after changing system scaling, restart the app to re-layout at the new ratio with crisp fonts), no state kept across sessions (config and temporary extraction files are cleared on close; every launch starts fresh)

## Requirements

- Windows 10 1903+ / 11 (.NET Framework 4.8 included with the OS)
- Python 3.10 (with tkinter)

```bat
pip install -r requirements.txt
```

## Run

```bat
python app.py
```

## Build

Building uses Python 3.10 + PyInstaller 6.x.

```bat
python -m pip install -r requirements.txt
python -m PyInstaller --noconfirm --clean icons.spec
```

Or double-click `build.bat`. Outputs:

| Target | Description |
| --- | --- |
| `dist/IcoPick-<version>.exe` | Single-file portable build (currently `IcoPick-1.1.exe`), starts in ~0.8 s |
| `dist/IcoPick-Portable-<version>.zip` | Portable folder build, zipped (currently `IcoPick-Portable-1.1.zip`); unzip and run `IcoPick-Portable.exe`, dependencies live in the `App/` directory, starts in ~0.3 s |

After a build, `dist/` contains only these two artifacts; the version comes from `APP_VERSION` in `app.py`.

## Tests

The self-test scripts briefly open app windows and require a working Windows desktop session.

```bat
python tests/make_fixtures.py    rem generate test fixtures (demo_*.apk / demo.ipa / demo_bundle.xapk)
python tests/ui_v5.py            rem functional self-test, prints SELFTEST OK when all pass
python tests/bench_start.py      rem startup benchmark (optionally pass exe path and rounds)
python tests/dpi_v24.py 150      rem screenshot check at a given DPI (100 / 150)
python tests/live_v24.py         rem desktop screenshots in expanded / collapsed states
python tests/smoke_v24_exe.py    rem packaged-exe smoke test (requires a build; defaults to dist/IcoPick-*.exe)
```

The environment variable `ICON_EXTRACT_SCALE=1.5` forces the UI scale (useful when DPI detection misbehaves over remote desktop).

## Project layout

```
IcoPick/
├── app.py                  # main program: UI, interactions, QR panel, screen capture selection
├── icon_extract.py         # engine: icon extraction, package info parsing, QR scanning
├── arsc.py                 # resources.arsc parser: locate the real APK icon by resource ID
├── cfb.py                  # OLE compound file reader: pull Icon / Binary streams out of MSI
├── assets/                 # app icons (app.ico / app.png)
├── tools/
│   └── make_icon.py        # app icon generator (hand-written multi-size ICO)
├── tests/                  # self-test scripts and fixtures
├── docs/                   # README screenshots and donation QR images
├── icons.spec              # PyInstaller config (single-file + portable folder targets)
├── build.bat               # one-click build (Python 3.10 + PyInstaller 6)
├── requirements.txt
├── README.md               # Chinese README
├── README.en.md            # English README
└── LICENSE                 # MIT license
```

## Shortcuts

| Key | Action |
| --- | --- |
| Ctrl+O | Open an image or application package |
| Ctrl+C | Copy the image (PNG preferred, transparency preserved) |
| Ctrl+S | Save the image / QR code |
| Esc | Quit |

## Configuration

No state is kept across sessions: window position, always-on-top, size preset, corner radius, last directory, etc. reset to defaults on every launch (opens on the right side / always on top / original size / 0% radius). Legacy config files and temporary extraction files are cleared on exit.

## Support the author

If this little tool helped you, you can buy the author a coffee:

| <img src="docs/收款-微信.png" width="220" alt="WeChat QR"> | <img src="docs/收款-支付宝.png" width="220" alt="Alipay QR"> |
|:---:|:---:|
| WeChat | Alipay |

## License

This project is licensed under the [MIT License](LICENSE).

## Notes

- Single instance: launching again activates the existing window
- Scanning supports QR codes only; detected links open in the default browser
- Windows only (depends on Win32 APIs and tkinterdnd2)
