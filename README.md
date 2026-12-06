# IcoPick · 图标提取/生成器 · 二维码识别/生成器

简体中文 | [English](README.en.md)

IcoPick 是一个 Windows 桌面小工具（Python + tkinter，无边框自绘界面），用于从应用包中提取图标、转换图片格式为图标，以及生成/识别二维码。

项目地址：<https://github.com/micowisp/IcoPick>

开源协议：MIT

![主界面](docs/screenshot-main.png)

![内嵌二维码面板](docs/screenshot-qr-panel.png)

![应用信息栏](docs/screenshot-appinfo.png)

## 功能

- **图标提取**：apk / apks / xapk / apkm（含 adaptive-icon 合成与矢量图标栅格化）、ipa（CFBundleIcons，支持 CgBI PNG）、exe / dll（直接解析 PE RT_GROUP_ICON，失败回退 PrivateExtractIcons）、msi（遍历 OLE 复合文档里的 Icon / Binary 流，取内嵌 ico 或带图标的程序）、ico（全帧）
- **图标转换**：png / jpg / webp / bmp / tif 转 png / ico（ICO 多尺寸 ≤256），支持圆角与尺寸档位
- **应用信息**：导入 APK / IPA / EXE / DLL / MSI 后在窗口底部吸附显示包名、版本、SDK、签名等字段，点击复制
- **二维码生成**：支持高度自定义生成二维码且支持导出 SVG 格式（尺寸 50~500、纠错级别、边缘空白、背景颜色、透明、中心 Logo，参数即时预览）
- **二维码识别**：支持导入图片、截屏识别二维码，内容自动复制，链接自动跳转；多码批量
- **导入方式**：拖拽文件、拖拽网络图片链接、命令行参数、点击选择
- **其他**：单实例运行、Per-Monitor V2 DPI 自适应（100%~200%，调整系统缩放后重启应用即按新比例重排版，字体不发糊）、不跨会话保留任何记录（关闭即清空配置与临时解包文件，每次启动都是全新状态）

## 环境要求

- Windows 10 1903+ / 11（系统预装 .NET Framework 4.8）
- Python 3.10（自带 tkinter）

```bat
pip install -r requirements.txt
```

## 运行

```bat
python app.py
```

## 构建

构建使用 Python 3.10 + PyInstaller 6.x。

```bat
python -m pip install -r requirements.txt
python -m PyInstaller --noconfirm --clean icons.spec
```

或直接双击 `build.bat`。产物：

| 目标 | 说明 |
| --- | --- |
| `dist/IcoPick-<版本>.exe` | 单文件便携版（当前为 `IcoPick-1.1.exe`），启动约 0.8 s |
| `dist/IcoPick-Portable-<版本>.zip` | 绿色免安装版压缩包（当前为 `IcoPick-Portable-1.1.zip`），解压后运行 `IcoPick-Portable.exe`，依赖在 `App/` 目录，启动约 0.3 s |

构建完成后 `dist/` 只保留以上两个产物；版本号取自 `app.py` 的 `APP_VERSION`。

## 测试

自测脚本会短暂弹出程序窗口，需要可用的 Windows 桌面环境。

```bat
python tests/make_fixtures.py    rem 生成测试夹具（demo_*.apk / demo.ipa / demo_bundle.xapk）
python tests/ui_v5.py            rem 功能自测，全部通过输出 SELFTEST OK
python tests/bench_start.py      rem 启动耗时基准（可传 exe 路径与轮数）
python tests/dpi_v24.py 150      rem 指定 DPI 截图核对（100 / 150）
python tests/live_v24.py         rem 展开 / 收起状态桌面实拍
python tests/smoke_v24_exe.py    rem 打包版冒烟（需先构建，默认取 dist/IcoPick-*.exe）
```

环境变量 `ICON_EXTRACT_SCALE=1.5` 可强制界面缩放比例（远程桌面 DPI 读取异常时使用）。

## 目录结构

```
IcoPick/
├── app.py                  # 主程序：界面、交互、二维码面板、截屏选区
├── icon_extract.py         # 引擎：图标提取、应用包信息解析、二维码识别
├── arsc.py                 # resources.arsc 解析：按资源 ID 定位 APK 真实图标
├── cfb.py                  # OLE 复合文档读取：从 MSI 里取出 Icon / Binary 流
├── assets/                 # 程序图标（app.ico / app.png）
├── tools/
│   └── make_icon.py        # 程序图标生成脚本（多尺寸手写 ICO）
├── tests/                  # 自测脚本与测试夹具
├── docs/                   # README 截图与收款码图片
├── icons.spec              # PyInstaller 配置（单文件 + 绿色免安装版双目标）
├── build.bat               # 一键构建（Python 3.10 + PyInstaller 6）
├── requirements.txt
├── README.md               # 中文说明
├── README.en.md            # English README
└── LICENSE                 # MIT 开源协议
```

## 快捷键

| 按键 | 功能 |
| --- | --- |
| Ctrl+O | 打开图片或应用包 |
| Ctrl+C | 复制图片（PNG 优先，保留透明通道） |
| Ctrl+S | 保存图片 / 二维码 |
| Esc | 退出程序 |

## 配置

不跨会话保留任何状态：窗口位置、置顶、尺寸档位、圆角、上次目录等每次启动恢复默认（右侧打开 / 置顶 / 原始尺寸 / 0% 圆角），退出时清空旧版配置与临时解包文件。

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
- 仅支持 Windows（依赖 Win32 API 与 tkinterdnd2）
