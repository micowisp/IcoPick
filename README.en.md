# IcoPick · Icon Extractor/Generator · QR Code Scanner/Generator

[简体中文](README.md) | English

IcoPick is a small Windows desktop utility (written in Go, pure Win32 custom-drawn borderless UI) for extracting icons from application packages, converting images into icons, and generating/scanning QR codes.

Current version: **v1.2** (single portable exe, ~5.5 MB, starts in ~0.1 s)

Project: <https://github.com/micowisp/IcoPick>

License: MIT

![Main window](docs/screenshot-main.png)

![App info bar](docs/screenshot-appinfo.png)

![Embedded QR panel](docs/screenshot-qr-panel.png)

## Features

- **Icon extraction**: apk / apks / xapk / apkm (resolves the manifest's icon resource ID through resources.arsc, including adaptive-icon compositing and vector drawable rasterising), ipa (CFBundleIcons, CgBI PNG supported), exe / dll (parses PE RT_GROUP_ICON directly, falls back to PrivateExtractIcons), msi (walks the Icon / Binary streams of the OLE compound file for an embedded ico or a program icon), ico (all frames), svg / svgz (built-in vector rendering)
- **Icon conversion**: png / jpg / jpeg / webp / bmp / tif / tiff / jfif to png / ico (multi-size ICO ≤256), with rounded corners and size presets
- **App info**: after loading an APK / IPA / EXE / DLL / MSI, a panel docked to the bottom of the window shows package name, version, SDK, signature and other fields; click to copy
- **QR generation**: highly customizable generation with SVG export (size 50–500, error-correction level, margin, background color, transparency, center logo, live preview)
- **QR scanning**: import images or capture a screen region to scan QR codes; content is copied automatically and links open automatically; multiple codes are joined with newlines
- **Import methods**: drag & drop files, drag & drop image URLs, command-line arguments, file picker
- **Other**: single instance, Per-Monitor V2 DPI awareness (100%–200%; after changing system scaling, restart the app to re-layout at the new ratio with crisp fonts), no state kept across sessions (config and temporary extraction files are cleared on close; every launch starts fresh)

## Requirements

- Windows 10 1903+ / 11 (64-bit x64; statically linked Go binary; no .NET Framework, Python or VC++ runtime required)
- Go 1.26+ to build from source

## Run

Just run the built artifact:

```bat
go-build\dist\IcoPick.exe
```

## Build

Build from the `go-build` directory with the Go toolchain. `CGO_ENABLED=0` produces a static binary, `-H windowsgui` hides the console window, and the icon, manifest and version resources are embedded via the pre-generated `.syso`.

```bat
cd go-build
go generate ./cmd/icopick
set CGO_ENABLED=0
go build -trimpath -ldflags "-s -w -H windowsgui" -o dist\IcoPick.exe .\cmd\icopick
```

Output:

| Target | Description |
| --- | --- |
| `go-build/dist/IcoPick.exe` | Single portable build (v1.2), ~5.5 MB, starts in ~0.1 s, embeds 16–256 multi-size icon, DPI manifest and version info 1.2.0.0 |

`go generate ./cmd/icopick` invokes `tools/genrsrc` to regenerate `cmd/icopick/rsrc_windows_amd64.syso` (icon from `assets/app.ico`, manifest from `assets/app.manifest`, version from `-version`). The version shown in the UI lives in `appVersion` in `internal/ui/layout.go`.

## Tests

Unit tests (pure Go, no desktop session required):

```bat
cd go-build
go test ./...
```

Coverage includes icon extraction / app info (APK / IPA / PE / ICO / SVG / JPEG), SVGZ and network byte decoding, QR generation and scanning (transparent images, JPEG compression, small sizes, inverted colors, screenshot cropping, drag directions), capture selection math and fallback cropping, file dialog filters, text wrapping, and more.

GUI smoke test (requires an interactive 1920×1080 desktop at 100% scaling):

```bat
cd go-build
powershell -NoProfile -ExecutionPolicy Bypass -File tests\ui_smoke.ps1
```

The smoke script checks the exe version resource, window startup, importing an ICO through the system file dialog and exporting PNG, showing a test QR window then capturing a screen region and verifying the clipboard, the toast for unsupported files, and single-instance behaviour; it prints `ALL GUI SMOKE TESTS PASSED` when everything passes.

The environment variable `ICON_EXTRACT_SCALE=1.5` forces the UI scale (useful when DPI detection misbehaves over remote desktop).

## Project layout

```
IcoPick/
├── go-build/                       # Go project (current version)
│   ├── cmd/icopick/
│   │   ├── main.go                 # entry point
│   │   ├── gen.go                  # go:generate directive
│   │   └── rsrc_windows_amd64.syso # embedded resources: icon / manifest / version info
│   ├── internal/engine/            # extraction engine: APK/IPA/PE/MSI/ICO/SVG, ARSC, AXML, CFB, image ops, app info
│   ├── internal/qr/                # QR generation (PNG / SVG) and scanning (multi-decoder fallback, scale/invert variants)
│   ├── internal/ui/                # pure Win32 custom-drawn UI: main window, QR panel, capture selection, dialogs, info bar, toast
│   ├── assets/                     # app icons, application manifest, donation QR images
│   ├── tools/genrsrc/              # generates the Windows .rsrc object (icon group / manifest / VS_VERSION_INFO)
│   ├── tests/                      # GUI smoke script, QR test-window script and fixtures
│   ├── dist/IcoPick.exe            # build output
│   └── go.mod / go.sum
├── py-build/                       # Python + tkinter version source
│   ├── app.py                      # main program: UI, interactions, QR panel, screen capture selection
│   ├── icon_extract.py             # engine: icon extraction, package info parsing, QR scanning
│   ├── arsc.py                     # resources.arsc parser
│   ├── cfb.py                      # OLE compound file reader
│   ├── svg_extract.py              # SVG parser and renderer
│   ├── assets/                     # app icons and resources
│   ├── tools/make_icon.py          # app icon generator
│   ├── tests/                      # self-test scripts and fixtures
│   ├── icons.spec / build.bat      # PyInstaller config and one-click build
│   ├── requirements.txt / app.manifest
│   └── build/ / dist/              # Python build outputs
├── docs/                           # README screenshots and donation QR images
├── README.md                       # Chinese README
├── README.en.md                    # English README
└── LICENSE                         # MIT license
```

## Shortcuts

| Key | Action |
| --- | --- |
| Ctrl+O | Open an image or application package |
| Ctrl+C | Copy the image (PNG preferred, transparency preserved) |
| Ctrl+S | Save the image / QR code |
| Esc | Quit (cancels capture selection while selecting) |

## Configuration

No state is kept across sessions: window position, always-on-top, size preset, corner radius, last directory, etc. reset to defaults on every launch (opens on the right side / always on top / original size / 0% radius). Config files and temporary extraction files are cleared on exit.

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
- Windows only (draws its UI directly through Win32 APIs)
