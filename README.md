# IcoPick · 图标提取/生成器 · 二维码识别/生成器

简体中文 | [English](README.en.md)

IcoPick 是一个 Windows 桌面小工具（Go 编写，纯 Win32 自绘界面，无边框窗口），用于从应用包中提取图标、转换图片格式为图标，以及生成/识别二维码。

当前版本：**v1.2**（单文件绿色便携，约 5.5 MB，启动约 0.1 s）

项目地址：<https://github.com/micowisp/IcoPick>

开源协议：MIT

![主界面](docs/screenshot-main.png)

![应用信息栏](docs/screenshot-appinfo.png)

![内嵌二维码面板](docs/screenshot-qr-panel.png)

## 功能

- **图标提取**：apk / apks / xapk / apkm（含 adaptive-icon 合成与矢量图标栅格化）、ipa（CFBundleIcons，支持 CgBI PNG）、exe / dll（直接解析 PE RT_GROUP_ICON，失败回退 PrivateExtractIcons）、msi（遍历 OLE 复合文档里的 Icon / Binary 流，取内嵌 ico 或带图标的程序）、ico（全帧）、svg / svgz（内嵌矢量渲染）
- **图标转换**：png / jpg / jpeg / webp / bmp / tif / tiff / jfif 转 png / ico（ICO 多尺寸 ≤256），支持圆角与尺寸档位
- **应用信息**：导入 APK / IPA / EXE / DLL / MSI 后在窗口底部吸附显示包名、版本、SDK、签名等字段，点击复制
- **二维码生成**：支持高度自定义生成二维码且支持导出 SVG 格式（尺寸 50~500、纠错级别、边缘空白、背景颜色、透明、中心 Logo，参数即时预览）
- **二维码识别**：支持导入图片、截屏框选识别二维码，内容自动复制，链接自动跳转；支持多码识别（同屏多个二维码内容以换行拼接）
- **导入方式**：拖拽文件、拖拽网络图片链接、命令行参数、点击选择
- **其他**：单实例运行、Per-Monitor V2 DPI 自适应（100%~200%，调整系统缩放后重启应用即按新比例重排版，字体不发糊）、不跨会话保留任何记录（关闭即清空配置与临时解包文件，每次启动都是全新状态）

## 环境要求

- Windows 10 1903+ / 11（64 位 x64；程序为纯 Go 静态编译，不依赖 .NET Framework、Python 或 VC++ 运行库）
- 自行构建需要 Go 1.26+

## 运行

直接运行构建产物即可：

```bat
go-build\dist\IcoPick.exe
```

## 构建

在 `go-build` 目录下使用 Go 工具链构建。`CGO_ENABLED=0` 静态编译，`-H windowsgui` 隐藏控制台窗口，图标、清单与版本资源通过预生成的 `.syso` 嵌入。

```bat
cd go-build
go generate ./cmd/icopick
set CGO_ENABLED=0
go build -trimpath -ldflags "-s -w -H windowsgui" -o dist\IcoPick.exe .\cmd\icopick
```

产物：

| 目标 | 说明 |
| --- | --- |
| `go-build/dist/IcoPick.exe` | 单文件便携版（v1.2），约 5.5 MB，启动约 0.1 s，内置 16~256 多尺寸图标、DPI 清单与版本信息 1.2.0.0 |

`go generate ./cmd/icopick` 会调用 `tools/genrsrc` 重新生成 `cmd/icopick/rsrc_windows_amd64.syso`（图标取自 `assets/app.ico`，清单取自 `assets/app.manifest`，版本号由 `-version` 指定）。界面显示的版本号位于 `internal/ui/layout.go` 的 `appVersion`。

## 测试

单元测试（纯 Go，无需桌面环境）：

```bat
cd go-build
go test ./...
```

覆盖图标提取/应用信息（APK / IPA / PE / ICO / SVG / JPEG）、SVGZ 与网络字节解码、二维码生成与识别（透明图、JPEG 压缩、小尺寸、反色、截图裁剪、多方向框选）、截屏选区计算与回退裁剪、文件对话框过滤器、文本换行等。

GUI 冒烟测试（需可交互的 1920×1080 桌面、100% 缩放）：

```bat
cd go-build
powershell -NoProfile -ExecutionPolicy Bypass -File tests\ui_smoke.ps1
```

冒烟脚本会校验 exe 版本资源、启动主窗口、通过系统文件对话框导入 ICO 并导出 PNG、弹出测试二维码窗口后截屏框选识别并校验剪贴板、打开不支持文件时的提示浮层以及单实例行为；全部通过输出 `ALL GUI SMOKE TESTS PASSED`。

环境变量 `ICON_EXTRACT_SCALE=1.5` 可强制界面缩放比例（远程桌面 DPI 读取异常时使用）。

## 目录结构

```
IcoPick/
├── go-build/                       # Go 工程（当前版本）
│   ├── cmd/icopick/
│   │   ├── main.go                 # 程序入口
│   │   ├── gen.go                  # go:generate 指令
│   │   └── rsrc_windows_amd64.syso # 嵌入资源：图标 / 清单 / 版本信息
│   ├── internal/engine/            # 提取与解析引擎：APK/IPA/PE/MSI/ICO/SVG、ARSC、AXML、CFB、图像处理、应用信息
│   ├── internal/qr/                # 二维码生成（PNG / SVG）与识别（多解码器回退、缩放/反色变体）
│   ├── internal/ui/                # 纯 Win32 自绘界面：主窗口、二维码面板、截屏选区、对话框、信息栏、Toast
│   ├── assets/                     # 程序图标、应用清单、收款码图片
│   ├── tools/genrsrc/              # 生成 Windows .rsrc 资源对象（图标组 / 清单 / VS_VERSION_INFO）
│   ├── tests/                      # GUI 冒烟脚本、二维码测试窗脚本与测试夹具
│   ├── dist/IcoPick.exe            # 构建产物
│   └── go.mod / go.sum
├── py-build/                       # Python + tkinter 版本源码
│   ├── app.py                      # 主程序：界面、交互、二维码面板、截屏选区
│   ├── icon_extract.py             # 引擎：图标提取、应用包信息解析、二维码识别
│   ├── arsc.py                     # resources.arsc 解析
│   ├── cfb.py                      # OLE 复合文档读取
│   ├── svg_extract.py              # SVG 解析与渲染
│   ├── assets/                     # 程序图标与资源
│   ├── tools/make_icon.py          # 程序图标生成脚本
│   ├── tests/                      # 自测脚本与测试夹具
│   ├── icons.spec / build.bat      # PyInstaller 配置与一键构建
│   ├── requirements.txt / app.manifest
│   └── build/ / dist/              # Python 版构建产物
├── docs/                           # README 截图与收款码图片
├── README.md                       # 中文说明
├── README.en.md                    # English README
└── LICENSE                         # MIT 开源协议
```

## 快捷键

| 按键 | 功能 |
| --- | --- |
| Ctrl+O | 打开图片或应用包 |
| Ctrl+C | 复制图片（PNG 优先，保留透明通道） |
| Ctrl+S | 保存图片 / 二维码 |
| Esc | 退出程序（截屏选区中为取消框选） |

## 配置

不跨会话保留任何状态：窗口位置、置顶、尺寸档位、圆角、上次目录等每次启动恢复默认（右侧打开 / 置顶 / 原始尺寸 / 0% 圆角），退出时清空配置与临时解包文件。

## 支持作者

如果这个小工具帮到了你，可以请作者喝杯咖啡：

| <img src="docs/收款-微信.png" width="220" alt="微信收款码"> | <img src="docs/收款-支付宝.png" width="220" alt="支付宝收款码"> |
|:---:|:---:|
| 微信 | 支付宝 |

## 开源协议

本项目基于 [MIT License](LICENSE) 开源。

## 已知说明

- 单实例：重复启动会激活已打开窗口
- 识别仅支持二维码；命中链接时自动用默认浏览器打开
- 仅支持 Windows（直接调用 Win32 API 自绘界面）
