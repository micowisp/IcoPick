# -*- coding: utf-8 -*-
"""v5 功能自测：布局 / 滑条 / 蓝色档位 / 内嵌二维码面板 / 保存策略 / 仅二维码 / 截屏 / 应用信息"""
import sys, time, os, types, re, io
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import app as A
from PIL import Image

def pump(root, s=0.25):
    end = time.time() + s
    while time.time() < end:
        root.update(); time.sleep(0.015)

root = A._create_root()
ui = A.IconExtractorApp(root)
pump(root, 0.6)

print("== 布局")
print("win", root.winfo_width(), root.winfo_height(), "scale", A.SCALE)
print("pin/help/min/close x", ui.btn_pin.winfo_x(), ui.btn_help.winfo_x(),
      ui.btn_min.winfo_x(), ui.btn_close.winfo_x())
print("icon font", A.ICON_FONT, "help glyph", repr(A.G_HELP))
print("slider", ui.slider.winfo_class(), ui.slider.winfo_width(), ui.slider.winfo_height())

print("== 蓝色档位")
ui.load("tests/demo_legacy.apk")
for _ in range(60):
    root.update(); time.sleep(0.03)
    if not ui._busy:
        break
print("apk", ui.current.kind, "native", ui.current.native_sizes)
print("chips accent", [(k, c._accent) for k, c in ui.chips])
print("stem", ui._save_stem)

print("== 复制（PNG 优先）")
ui._pick_size("96")
ui.on_copy()
pump(root, 0.2)
print("status", ui.status.cget("text"))

print("== 生成二维码：内嵌面板展开 / 收起 / 按钮激活态")
ui.on_make_qr(); pump(root, 0.6)
assert ui._qr_expanded and ui._qr_panel is not None
assert root.winfo_width() == A.QR_W
assert ui.btn_qr_make._primary, "展开时生成二维码按钮应蓝底白字"
assert ui._qr_text_host.winfo_manager() == "place"
assert ui._qr_ext_host.winfo_manager() == "place"
assert ui.slider.winfo_manager() == "place"     # ico 控件仍在，被盖板遮住
_hit = root.winfo_containing(
    ui.btn_close.winfo_rootx() + ui.btn_close.winfo_width() // 2,
    ui.btn_close.winfo_rooty() + ui.btn_close.winfo_height() // 2)
_w = _hit
while _w is not None and _w is not root and _w is not ui.btn_close:
    _w = _w.master
assert _w is ui.btn_close, "展开后标题栏按钮被扩展面板遮挡"
panel = ui._qr_panel
assert panel.size_var.get() == 500 and panel.ecc_var.get() == "M"
assert panel.border_var.get() == 0
assert not panel.trans_var.get()
assert A.QR_BORDER_MAX == 20 and A.QR_BORDER_MIN == 0
assert A.QR_SIZE_MIN == 50 and A.QR_SIZE_MAX == 500
# 右侧配置区与中间配置区等高（二维码按钮行 → 滑条底边）
assert A.QR_ROW_Y[0] == A.QR_Y
assert A.QR_ROW_Y[4] + A.BTN_H == A.SLIDER_Y + A.SLIDER_H
# 纠错能力：左侧文字标签 + 右侧四个压缩按钮吃满
assert panel.ecc_btns["L"].winfo_x() >= A.EX_PAD + A.px(60)
assert (panel.ecc_btns["H"].winfo_x() + panel.ecc_btns["H"].winfo_width()
        <= A.EX_PAD + A.EX_CW)
# 新布局：仅二维码；收起在 Logo 行右侧；Logo 行与 75% / 25% 规则
assert not hasattr(panel, "btn_ok") and not hasattr(panel, "hint")
assert not hasattr(panel, "sym_sel") and not hasattr(panel, "sym_var")
assert panel.btn_fold.winfo_manager() == "place"
assert panel.btn_fold.winfo_y() == A.QR_ROW_Y[4]
assert panel.btn_fold.winfo_x() + panel.btn_fold.winfo_width() == A.EX_PAD + A.EX_CW
logo_w = A.EX_CW - A.QR_FOLD_W - A.QR_FOLD_GAP
assert panel.logo_btn.winfo_width() == logo_w
assert panel.btn_fold.winfo_x() - (panel.logo_btn.winfo_x()
                                   + panel.logo_btn.winfo_width()) == A.QR_FOLD_GAP
assert panel.logo_clear.winfo_manager() == ""
print("expanded", root.winfo_width(), "defaults",
      panel.size_var.get(), panel.ecc_var.get(), panel.border_var.get(),
      "fold@", panel.btn_fold.winfo_x(), panel.btn_fold.winfo_y())
ui._qr_collapse(); pump(root, 0.6)
assert not ui._qr_expanded and ui._qr_panel is None
assert root.winfo_width() == A.WIN_W
assert not ui.btn_qr_make._primary
assert ui._qr_text_host.winfo_manager() == ""
assert ui._qr_ext_host.winfo_manager() == ""
print("collapsed", root.winfo_width(), "ico options restored")

print("== 再次点击生成二维码即收起 / 再点展开")
ui.on_make_qr(); pump(root, 0.5)
assert ui._qr_expanded
ui.on_make_qr(); pump(root, 0.5)
assert not ui._qr_expanded and ui._qr_panel is None
assert root.winfo_width() == A.WIN_W
print("toggle collapse ok")

print("== 实时代理 + 参数化 + 会话内配置保留（无生成按钮）")
ui.on_make_qr(); pump(root, 0.6)
p = ui._qr_panel
p.text.delete("1.0", "end")
p.text.insert("1.0", "https://www.example.com/v5")
p.size_var.set(96)
p.ecc_var.set("Q")
p.border_var.set(7)
p.trans_var.set(True)
p._ok(); pump(root, 0.45)
assert ui.current.width == 96 and ui.current.height == 96
assert "Q 级纠错" in ui.status.cget("text")
assert ui.current.image.getpixel((0, 0))[3] == 0        # 透明背景
assert ui._qr_svg and ui._qr_svg.startswith("<svg")
assert ui._qr_expanded and ui._qr_panel is p, "参数变化不应关闭 / 收起面板"
p._sync_slider()
assert "7 px" in p._sliders["border"][1].cget("text"), "边缘空白应以像素为单位显示"
print("rendered", ui.current.width, ui.current.height, ui.status.cget("text"))
p.text.delete("1.0", "end")
p.text.insert("1.0", "live-preview")
p.size_var.set(128)
p._changed(); pump(root, 0.5)
assert ui.current.width == 128 and ui.current.height == 128
assert "已生成" in ui.status.cget("text")
print("live preview", ui.current.width, ui.status.cget("text"))
ui._qr_collapse(); pump(root, 0.6)
st = ui._qr_state
assert st["size"] == 128 and st["ecc"] == "Q" and st["border"] == 7
assert st["transparent"] is True and st["text"] == "live-preview"
ui.on_make_qr(); pump(root, 0.6)
p2 = ui._qr_panel
assert p2.size_var.get() == 128 and p2.ecc_var.get() == "Q"
assert p2.border_var.get() == 7 and p2.trans_var.get() is True
assert p2.text_value() == "live-preview"
print("state restored", p2.size_var.get(), p2.ecc_var.get(),
      p2.border_var.get(), p2.trans_var.get())
ui._qr_collapse(); pump(root, 0.6)

print("== 帮助弹窗重复开关")
ui.on_help(); pump(root, 0.25)
ui._help_dlg.close(); pump(root, 0.2)
ui.on_help(); pump(root, 0.25)
print("help reopened", ui._help_dlg is not None)
ui._help_dlg.close(); pump(root, 0.2)

print("== 网络图片拖拽（本地 http 服务）")
import http.server, socketserver, threading, functools

class H(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *a): pass

os.makedirs("tests/www", exist_ok=True)
Image.new("RGBA", (300, 180), (40, 160, 90, 160)).save("tests/www/pic.png")
handler = functools.partial(H, directory="tests/www")
srv = socketserver.TCPServer(("127.0.0.1", 8931), handler)
threading.Thread(target=srv.serve_forever, daemon=True).start()
pump(root, 0.2)

ev = types.SimpleNamespace(data="http://127.0.0.1:8931/pic.png")
ui._on_drop(ev)
for _ in range(80):
    root.update(); time.sleep(0.03)
    if not ui._busy:
        break
print("net", None if ui.current is None else (ui.current.width, ui.current.height),
      "stem", ui._save_stem, "status", ui.status.cget("text"))
srv.shutdown()

print("== 保存文件名")
names = {}
def fake_save(**kw):
    names.update(kw)
    return ""
A.filedialog.asksaveasfilename = fake_save
ui.current = A.extract_icon("tests/demo_legacy.apk")
ui._sync_states(); ui._save_stem = "demo_legacy"
ui.on_save(); print("initialfile(apk)", names.get("initialfile"))
ui._qr_done("hello-world")
ui.on_save(); print("initialfile(qr)", names.get("initialfile"))

print("== 二维码保存默认 PNG + 时间戳 / 可选 SVG / 无 ICO，被覆盖后恢复 ICO+PNG")
assert names["defaultextension"] == ".png"
assert "PNG" in names["filetypes"][0][0]
assert any("SVG" in t for t, _p in names["filetypes"])
assert not any("ICO" in t for t, _p in names["filetypes"])
assert re.fullmatch(r"qrcode_\d{8}_\d{6}", names["initialfile"])
ui._finish_load(A.extract_icon("tests/demo_legacy.apk"), "导入", "demo_legacy")
names.clear(); ui.on_save()
print("restored ext", names["defaultextension"], "initialfile", names["initialfile"])
assert names["defaultextension"] == ".ico"
assert "ICO" in names["filetypes"][0][0]
assert any("PNG" in t for t, _p in names["filetypes"])
assert names["initialfile"] == "demo_legacy"

print("== 圆角滑条联动")
ui.current = A.extract_icon("tests/photo.jpg")
ui._pick_size("256")
ui.slider.set(40); pump(root, 0.3)
print("pct", ui._round_pct, "label", ui.round_value.cget("text"))
img, _ = ui._compose(256, for_ico=False)
print("corner alpha", img.getpixel((0, 0))[3], "center", img.getpixel((128, 128))[3])

print("== 识别二维码兜底：1:1 截屏 + 识别按钮激活态")
calls = []
class FakeCap:
    def __init__(self, master, on_done, on_cancel=None):
        calls.append(1)
orig_cap = A.ScreenCaptureQR
A.ScreenCaptureQR = FakeCap
ui.current = None; ui._sync_states()
assert ui.btn_qr_scan._enabled
ui.on_scan_qr()
assert len(calls) == 1 and ui.btn_qr_scan._primary, "截屏期间识别按钮应蓝底白字"
ui._capture_cancel()
assert not ui.btn_qr_scan._primary, "识别结束应恢复"
print("no-image -> capture", len(calls))
ui.current = A.extract_icon("tests/photo.jpg"); ui._sync_states()
calls.clear(); ui.on_scan_qr(); assert len(calls) == 1
ui._capture_cancel()
print("no-qr image -> capture", len(calls))
A.ScreenCaptureQR = orig_cap
qr = A.make_qr_image("v5-scan-text", 512)
ui.current = A.IconResult(qr, "IMAGE", "qr", [qr]); ui._sync_states()
A.ScreenCaptureQR = FakeCap; calls.clear(); ui.on_scan_qr()
stt = ui.status.cget("text")
assert "已复制" in stt and "内容" in stt and "二维码" in stt and not calls
print("qr image -> direct decode", stt)
A.ScreenCaptureQR = orig_cap
ui._capture_done(qr)
assert "已复制" in ui.status.cget("text") and "内容" in ui.status.cget("text")

print("== 1:1 选区与右键取消")
cap = A.ScreenCaptureQR(root, on_done=lambda im: None,
                         on_cancel=lambda: calls.append("cancel"))
pump(root, 0.2)
cap._start(types.SimpleNamespace(x_root=200, y_root=200))
cap._move(types.SimpleNamespace(x_root=400, y_root=350))
assert cap._rect[2] - cap._rect[0] == cap._rect[3] - cap._rect[1]
cap.canvas.event_generate("<Button-3>", x=250, y=250)
pump(root, 0.1)
assert cap._closed
print("square", cap._rect, "cancelled", cap._closed)

print("== SVG 导出真实写盘")
names.clear()
A.filedialog.asksaveasfilename = lambda **kw: (names.update(kw), "tests/qr_out.svg")[1]
ui._qr_done("svg-export-test", {"size": 128, "ecc": "M", "border": 2,
                                 "transparent": False, "bg": "#ffffff",
                                 "logo": None, "logo_png": None})
ui.on_save()
svg_text = open("tests/qr_out.svg", encoding="utf-8").read()
assert svg_text.startswith("<svg") and "shape-rendering" in svg_text
os.remove("tests/qr_out.svg")
print("svg bytes", len(svg_text), "default", names["defaultextension"])

print("== 仅支持二维码：格式归一化与结果过滤")
fmt_cases = {"QR_CODE": "QR Code", "EAN_13": "EAN-13",
             "CODE_128": "Code128"}
for raw, want in fmt_cases.items():
    assert A._norm_fmt(raw) == want, (raw, A._norm_fmt(raw))
hits = A.decode_barcodes(A.make_qr_image("multi-format-probe", 256))
assert hits and hits[0][0] == "multi-format-probe" and hits[0][1] == "QR Code"
assert A.IconExtractorApp._qr_only(
    [("x", "QR Code"), ("y", "EAN-13")]) == [("x", "QR Code")]
print("decode ->", hits[0][1])

print("== 仅二维码：导出尺寸生效 / 边缘空白 0~20 / 整 10 吸附")
ui._qr_state = None
ui.on_make_qr(); pump(root, 0.3)
d2 = ui._qr_panel
assert d2.size_var.get() == 500 and d2.border_var.get() == 0
assert [b._text for b in d2.ecc_btns.values()] == [
    "L (7%)", "M (15%)", "Q (25%)", "H (30%)"]
d2.text.delete("1.0", "end"); d2.text.insert("1.0", "IcoPick-QR")
d2.size_var.set(113)
d2._on_slide()
assert d2.size_var.get() == 110, "导出尺寸应吸附到整 10"
assert d2._sliders["size"][1].cget("text") == "110 px"
d2.size_var.set(256); d2.border_var.set(20)
d2._sync_slider()
d2._changed(); pump(root, 0.4)
assert ui.current.image.size == (256, 256)
assert d2._sliders["border"][1].cget("text") == "20 px"
hits = A.decode_barcodes(ui.current.image.convert("RGB"))
assert hits and hits[0][0] == "IcoPick-QR" and hits[0][1] == "QR Code", hits
assert "已生成二维码" in ui.status.cget("text")
print("qr params ok ->", ui.current.image.size, hits[0][1])

print("== 仅二维码：边缘空白为真实像素（112 px / 20 px）")
im_b = A.make_qr_image("border-probe", 112, 20)
assert im_b.size == (112, 112)
assert im_b.getpixel((19, 56))[:3] == (255, 255, 255)
assert im_b.getpixel((111, 56))[:3] == (255, 255, 255)
assert im_b.getpixel((20, 20))[:3] == (0, 0, 0)
t_b, bd_b, _step, off_b = A._qr_geometry(25, 112, 20)
assert (t_b, bd_b, off_b) == (112, 20, 20)
im_b0 = A.make_qr_image("border-probe", 112, 0)
assert im_b0.getpixel((0, 0))[:3] == (0, 0, 0)
print("border exact 20 px ok")
print("== 仅二维码：边缘空白只占导出尺寸内边距，不改变内容")
probe = "https://www.example.com/IcoPick"
im0 = A.make_qr_image(probe, 500, 0, ecc="H")
im20 = A.make_qr_image(probe, 500, 20, ecc="H")
assert im0.size == im20.size == (500, 500), "边距不应改变导出尺寸"
h0 = A.decode_barcodes(im0.convert("RGB"))
h20 = A.decode_barcodes(im20.convert("RGB"))
assert h0 and h20, "两种边距都应可解码"
assert h0[0][0] == h20[0][0] == probe, "边距不应改变二维码内容"
assert im20.getpixel((19, 250))[:3] == (255, 255, 255)
assert im20.getpixel((480, 250))[:3] == (255, 255, 255)
im_x = A.make_qr_image("extreme-border", 50, 20, ecc="H")
assert im_x.size == (50, 50), "边距不应缩小导出尺寸"
assert A._qr_geometry(21, 50, 20)[1] == 20, "极端组合下边距仍应精确生效"
assert im_x.getpixel((0, 25))[:3] == (255, 255, 255)
assert im_x.getpixel((49, 25))[:3] == (255, 255, 255)
print("border keeps size/content:", im0.size, im20.getpixel((19, 250)))

ui._qr_collapse(); pump(root, 0.2)

print("== Logo 选择：文件名入按钮 / 75% 宽度 / 自动 H 级纠错 / 可识别")
ui.on_make_qr(); pump(root, 0.6)
pl = ui._qr_panel
pl.text.delete("1.0", "end"); pl.text.insert("1.0", "logo-decode-probe")
Image.new("RGBA", (64, 64), (210, 40, 40, 255)).save("tests/logo_probe.png")
A.filedialog.askopenfilename = lambda **kw: "tests/logo_probe.png"
pl._pick_logo(); pump(root, 0.8)
assert pl.ecc_var.get() == "H", "选 Logo 应自动升级 H 级纠错"
assert pl.logo_btn._primary and pl.logo_btn._text == "logo_probe.png"
logo_w = A.EX_CW - A.QR_FOLD_W - A.QR_FOLD_GAP
wsel = int(round((logo_w - A.px(8)) * 0.75))
assert pl.logo_btn.winfo_width() == wsel, pl.logo_btn.winfo_width()
assert pl.logo_clear.winfo_manager() == "place"
assert pl.logo_clear.winfo_width() == logo_w - A.px(8) - wsel
assert pl.btn_fold.winfo_x() - (pl.logo_clear.winfo_x()
                                + pl.logo_clear.winfo_width()) == A.QR_FOLD_GAP
hits = A.decode_barcodes(ui.current.image.convert("RGB"))
assert hits and hits[0][0] == "logo-decode-probe" and hits[0][1] == "QR Code", hits
print("logo", pl._logo_name, pl.ecc_var.get(),
      pl.logo_btn.winfo_width(), pl.logo_clear.winfo_width(), hits[0][1])
pl._clear_logo(); pump(root, 0.5)
assert pl._logo_png is None and not pl.logo_btn._primary
assert pl.logo_btn.winfo_width() == logo_w and pl.logo_clear.winfo_manager() == ""
print("logo cleared, button full width", pl.logo_btn.winfo_width())
ui._qr_collapse(); pump(root, 0.2)

print("== 拖动窗口保持面板；拖入文件 / 导入对话框收起")
ui.on_make_qr(); pump(root, 0.3)
assert ui._qr_expanded
x0 = root.winfo_x()
ui._drag = (0, 0)
ui._drag_move(types.SimpleNamespace(x_root=x0 + 6,
                                    y_root=root.winfo_y() + 6))
pump(root, 0.3)
assert ui._qr_expanded and ui._qr_panel is not None, "拖拽窗口不应收起面板"
assert root.winfo_width() == A.QR_W and root.winfo_x() == x0 + 6
ui._drag = None
print("drag keeps panel expanded")
ui._on_drop(types.SimpleNamespace(data=os.path.abspath("tests/demo_legacy.apk")))
for _ in range(100):
    root.update(); time.sleep(0.03)
    if not ui._busy:
        break
assert not ui._qr_expanded and ui._qr_panel is None
print("drop collapsed, loaded", None if ui.current is None else ui.current.kind)
ui.on_make_qr(); pump(root, 0.6)
orig_ask = A.filedialog.askopenfilename
A.filedialog.askopenfilename = lambda **kw: ""
ui.on_import(); pump(root, 0.3)
A.filedialog.askopenfilename = orig_ask
assert not ui._qr_expanded and ui._qr_panel is None
print("import dialog collapsed")

print("== 仅二维码：旧条码参数被忽略，边缘空白超界被钳制")
ui._qr_done("中文内容", {"sym": "Code128", "size": 512, "ecc": "M",
                        "border": 99, "transparent": False, "bg": "#ffffff"})
assert "已生成二维码" in ui.status.cget("text")
hits = A.decode_barcodes(ui.current.image.convert("RGB"))
assert hits and hits[0][0] == "中文内容" and hits[0][1] == "QR Code", hits
print("sym ignored, border clamped ->", ui.current.image.size)

print("== 中心 Logo 与二维码主体留白")
logo = Image.new("RGBA", (64, 64), (220, 30, 30, 255))
buf = io.BytesIO(); logo.save(buf, "PNG")
im = A.make_qr_image("logo-gap", 500, logo=logo)
assert im.size == (500, 500)
svg = A.make_qr_svg("logo-gap", 500, logo_png=buf.getvalue())
m_rect = re.search(r'<rect x="[^"]+" y="[^"]+" width="([\d.]+)" '
                   r'height="[\d.]+" rx="[\d.]+" fill="#ffffff"', svg)
m_img = re.search(r'<image x="[^"]+" y="[^"]+" width="([\d.]+)"', svg)
assert m_rect and m_img and float(m_rect.group(1)) > float(m_img.group(1))
print("logo pad", float(m_rect.group(1)) - float(m_img.group(1)))

print("== 应用包信息面板（底部吸附）")
import icon_extract
info = icon_extract.read_app_info("tests/demo_full.apk")
assert info["kind"] == "APK"
by_key = dict(info["fields"])
assert by_key["包名"] == "com.acme.pick" and by_key["版本"] == "1.2.3"
assert by_key["最低 SDK"] == "24" and by_key["入口 Activity"] == "MainActivity"
ui._on_ok(os.path.abspath("tests/demo_full.apk"),
          A.extract_icon("tests/demo_full.apk"), info)
pump(root, 0.25)
bar = ui._app_info
assert bar._visible and bar.W == A.WIN_W and bar.H > 0
assert callable(getattr(bar, "_on_root_configure", None)), "拖拽应事件驱动跟随"
print("bar", bar.W, bar.H, "fields", len(info["fields"]), bar.title.cget("text"))
exe_fields, _exe_name = icon_extract._exe_info(sys.executable)
assert "子系统" not in dict(exe_fields)
print("exe fields (no 子系统)", [k for k, _v in exe_fields])
ui._finish_load(A.extract_icon("tests/photo.jpg"), "导入", "photo")
assert not bar._visible
print("hide on non-app ok")

print("== 截屏：纯色加深遮罩 / 无颗粒 / 细框线 / 选区无遮罩")
cap = A.ScreenCaptureQR(root, on_done=lambda im: None, on_cancel=lambda: None)
pump(root, 0.25)
assert cap.FRAME_W == 1 and cap.MASK_FILL == "#000000"
assert cap.OVERLAY_ALPHA >= 0.7
cap._start(types.SimpleNamespace(x_root=cap._vx + 300, y_root=cap._vy + 240))
cap._move(types.SimpleNamespace(x_root=cap._vx + 520, y_root=cap._vy + 400))
pump(root, 0.1)
frames = [i for i in cap.canvas.find_withtag("sel")
          if cap.canvas.type(i) == "rectangle"]
outlines = [cap.canvas.itemcget(i, "outline") for i in frames]
print("frame outlines", outlines, "width",
      [cap.canvas.itemcget(i, "width") for i in frames])
assert any(o.lower() == "#000000" for o in outlines if o)
assert A.ACCENT.lower() not in [o.lower() for o in outlines if o]
assert float(cap.canvas.itemcget(frames[0], "width")) == 1.0
rects = [i for i in cap.canvas.find_all()
         if cap.canvas.type(i) == "rectangle"]
for r in rects:
    assert cap.canvas.itemcget(r, "stipple") in ("", None), "遮罩不应有颗粒感"
lx, ly = cap._rect[0] - cap._vx, cap._rect[1] - cap._vy
rx, ry = cap._rect[2] - cap._vx, cap._rect[3] - cap._vy
masks = [i for i in rects if "sel" not in cap.canvas.gettags(i)]
for m in masks:
    x0, y0, x1, y1 = cap.canvas.coords(m)
    assert not (x0 < rx and x1 > lx and y0 < ry and y1 > ly), "遮罩覆盖选区内部"
print("masks outside selection", len(masks), "has_bg", cap._has_bg)
cap._cancel()
pump(root, 0.15)

print("== 网络图片：系统 WinHTTP 下载（无 OpenSSL）")
import http.server
import socketserver
import threading
png_buf = io.BytesIO()
A.make_qr_image("net-http", 96).save(png_buf, "PNG")
img_bytes = png_buf.getvalue()

class _Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/img":
            self.send_response(200)
            self.send_header("Content-Length", str(len(img_bytes)))
            self.end_headers()
            self.wfile.write(img_bytes)
        elif self.path == "/redir":
            self.send_response(302)
            self.send_header("Location", "/img")
            self.end_headers()
        elif self.path == "/big":
            self.send_response(200)
            self.end_headers()
            try:
                for _ in range(26):
                    self.wfile.write(b"x" * (1 << 20))
            except Exception:
                pass
        else:
            self.send_response(404)
            self.end_headers()

    def log_message(self, *args):
        pass

_srv = socketserver.TCPServer(("127.0.0.1", 0), _Handler)
threading.Thread(target=_srv.serve_forever, daemon=True).start()
_port = _srv.server_address[1]
try:
    assert A.fetch_image_bytes(f"http://127.0.0.1:{_port}/img") == img_bytes
    assert A.fetch_image_bytes(f"127.0.0.1:{_port}/redir") == img_bytes
    try:
        A.fetch_image_bytes(f"http://127.0.0.1:{_port}/missing")
        raise AssertionError("404 应报错")
    except A.ExtractError as exc:
        assert "404" in str(exc), exc
    try:
        A.fetch_image_bytes(f"http://127.0.0.1:{_port}/big")
        raise AssertionError("超限应报错")
    except A.ExtractError as exc:
        assert "24 MB" in str(exc), exc
finally:
    _srv.shutdown()
    _srv.server_close()
print("winhttp ok", len(img_bytes), "bytes, redirect/404/size-cap ok")

print("== DPI：Per-Monitor V2 / 启动缩放探测")
if sys.platform == "win32":
    import ctypes
    _ctx = ctypes.windll.user32.GetThreadDpiAwarenessContext()
    _aw = ctypes.windll.user32.GetAwarenessFromDpiAwarenessContext(_ctx)
    assert _aw >= 2, f"进程应为 Per-Monitor DPI aware，实际 {_aw}"
    _dpi = int(ctypes.windll.user32.GetDpiForSystem())
    assert 96 <= _dpi <= 480, _dpi
    assert 1.0 <= A.SCALE <= 2.0, A.SCALE
    assert abs(A._detect_scale() - A.SCALE) < 1e-6, (A._detect_scale(), A.SCALE)
    print("awareness", _aw, "scale", A.SCALE, "system dpi", _dpi)

root.destroy()
print("SELFTEST OK")
