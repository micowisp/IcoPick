package ui

import (
	"image"
	"syscall"
	"unsafe"

	"icopick/assets"
	"icopick/internal/engine"
)

const helpURL = "https://github.com/micowisp/IcoPick"

var helpFeatures = []string{
	"提取图标：支持提取 apk / ipa / exe / dll / msi 应用格式的图标",
	"转换图标：支持转换 png / jpg / bmp / webp / tif 等图片格式为图标",
	"应用信息：导入应用包后在窗口底部吸附显示包名 / 版本 / SDK / 签名等",
	"生成二维码：支持高度自定义生成二维码且支持导出 SVG 格式",
	"识别二维码：支持导入图片、截屏识别二维码，内容自动复制，链接自动跳转",
}

var helpKeys = [][2]string{
	{"Ctrl+O", "打开图片或应用"},
	{"Ctrl+C", "复制图片"},
	{"Ctrl+S", "保存图片"},
	{"Esc", "退出程序"},
}

type helpFeatureRow struct {
	num   string
	lines []string
}

type helpKeyRow struct {
	parts [][2]string // text + bold flag
	desc  string
}

type helpDialog struct {
	a           *App
	hwnd        uintptr
	w, h        int
	featureRows []helpFeatureRow
	keyRows     []helpKeyRow
	payW        int
	pay1, pay2  *image.NRGBA
	keyW        int
	indent      int
	onClosed    func()
	brandY      int
	addrY       int
	coffeeY     int
	payY        int
	featHeadY   int
	keysHeadY   int
	keysY       int
	linkRect    rect
	closeRect   rect
	hoverClose  bool
	dragging    bool
	dragOffX    int
	dragOffY    int
	closed      bool
}

var liveHelp *helpDialog

func helpProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	d := liveHelp
	if d == nil || d.hwnd != hwnd {
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
		return r
	}
	switch msg {
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		var ps PAINTSTRUCT
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			d.paint(hdc)
			pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	case WM_MOUSEMOVE:
		mx, my := lparamXY(lp)
		if d.dragging {
			cx, cy := getCursorPos()
			setWindowPos(hwnd, 0, cx-d.dragOffX, cy-d.dragOffY, 0, 0, SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE)
			return 0
		}
		hv := d.closeRect.contains(int(mx), int(my))
		if hv != d.hoverClose {
			d.hoverClose = hv
			invalidate(hwnd)
		}
		trackLeave(hwnd)
		return 0
	case WM_MOUSELEAVE:
		if d.hoverClose {
			d.hoverClose = false
			invalidate(hwnd)
		}
		return 0
	case WM_LBUTTONDOWN:
		mx, my := lparamXY(lp)
		x, y := int(mx), int(my)
		if d.closeRect.contains(x, y) {
			d.close()
			return 0
		}
		if d.linkRect.contains(x, y) {
			openURL(helpURL)
			return 0
		}
		if y < d.a.px(34) && !d.closeRect.contains(x, y) {
			cx, cy := getCursorPos()
			d.dragOffX, d.dragOffY = cx-x, cy-y
			d.dragging = true
			pSetCapture.Call(hwnd)
		}
		return 0
	case WM_LBUTTONUP:
		if d.dragging {
			d.dragging = false
			pReleaseCapture.Call()
		}
		return 0
	case WM_RBUTTONDOWN:
		d.close()
		return 0
	case WM_KEYDOWN:
		if wp == VK_ESCAPE {
			d.close()
			return 0
		}
	case WM_CLOSE:
		d.close()
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

var helpProcCb = syscall.NewCallback(helpProc)

func keyParts(key string) [][2]string {
	var out [][2]string
	start := 0
	for i := 0; i <= len(key); i++ {
		if i == len(key) || key[i] == '+' {
			if i > start {
				out = append(out, [2]string{key[start:i], "1"})
			}
			if i < len(key) {
				out = append(out, [2]string{"+", "0"})
			}
			start = i + 1
		}
	}
	return out
}

func keyWidth(a *App, key string) int {
	normal := a.fs(9, false)
	bold := a.fs(9, true)
	total := 0
	for _, p := range keyParts(key) {
		f := normal
		if p[1] == "1" {
			f = bold
		}
		total += textWidth(f, p[0])
	}
	return total
}

func newHelpDialog(a *App, onClosed func()) *helpDialog {
	if liveHelp != nil {
		liveHelp.close()
	}
	d := &helpDialog{a: a}
	d.w = a.px(320)
	padX := a.px(16)
	W := d.w
	bodyW := W - 2*padX
	wrap := bodyW - a.px(26)
	fHead := a.fs(9, true)
	f9 := a.fs(9, false)
	f8 := a.fs(8, false)
	_ = bodyW
	headH := textHeight(fHead)
	smallH := textHeight(f8)
	lineH := textHeight(f9)

	y := a.px(42)
	// brand
	fBig := a.fs(13, true)
	d.brandY = y
	y += textHeight(fBig) + a.px(10)
	// address
	d.addrY = y
	wHead := textWidth(fHead, "项目地址：")
	wURL := textWidth(f9, helpURL)
	left := padX
	d.linkRect = rect{left + wHead, y, wURL, headH}
	y += headH + a.px(8)
	// coffee label
	d.coffeeY = y
	y += smallH + a.px(6)
	// pay row
	d.payW = (W - a.px(32) - a.px(12)) / 2
	d.payY = y
	y += d.payW + a.px(4) + smallH + a.px(12)
	// features
	d.featHeadY = y
	y += headH + a.px(6)
	numW := textWidth(f9, "1.") + a.px(6)
	for i, item := range helpFeatures {
		lines := wrapCJK(f9, item, wrap)
		if len(lines) == 0 {
			lines = []string{""}
		}
		d.featureRows = append(d.featureRows, helpFeatureRow{num: itoa(i+1) + ".", lines: lines})
		y += len(lines) * lineH
	}
	// keys
	y += a.px(14)
	d.keysHeadY = y
	y += headH + a.px(6)
	d.keysY = y
	maxKW := 0
	for _, k := range helpKeys {
		if kw := keyWidth(a, k[0]); kw > maxKW {
			maxKW = kw
		}
	}
	d.keyRows = make([]helpKeyRow, len(helpKeys))
	for i, k := range helpKeys {
		d.keyRows[i] = helpKeyRow{parts: keyParts(k[0]), desc: k[1]}
	}
	y += len(helpKeys) * a.px(18)
	d.h = y + a.px(14)
	d.keyW = maxKW + a.px(16)
	d.indent = a.px(16) + numW
	d.closeRect = rect{W - a.px(42), a.px(4), a.px(28), a.px(26)}
	d.onClosed = onClosed

	// pay images
	if im := engine.DecodeImage(assets.PayWechat); im != nil {
		d.pay1 = engine.ResizeNRGBA(im, d.payW, d.payW)
	}
	if im := engine.DecodeImage(assets.PayAlipay); im != nil {
		d.pay2 = engine.ResizeNRGBA(im, d.payW, d.payW)
	}

	registerWindowClass("IcoPickHelp", helpProcCb)
	liveHelp = d
	mx, my, mw, mh := a.clientRectScreen()
	x := mx + (mw-d.w)/2
	yy := my + (mh-d.h)/2
	d.hwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOPMOST|WS_EX_TOOLWINDOW, uintptr(unsafe.Pointer(u16p("IcoPickHelp"))), 0, WS_POPUP, uintptr(x), uintptr(yy), uintptr(d.w), uintptr(d.h), a.hwnd, 0, getHInstance(), 0)
	if d.hwnd == 0 {
		liveHelp = nil
		if onClosed != nil {
			onClosed()
		}
		return nil
	}
	roundWindow(d.hwnd)
	showWindow(d.hwnd, SW_SHOW)
	setTopmost(d.hwnd, true)
	pSetForegroundWindow.Call(d.hwnd)
	invalidate(d.hwnd)
	return d
}

func (d *helpDialog) paint(hdc uintptr) {
	a := d.a
	cv := newCanvas(hdc, d.w, d.h)
	if cv == nil {
		return
	}
	defer cv.destroy()
	cv.fillRect(0, 0, d.w, d.h, colBorder)
	cv.fillRect(1, 1, d.w-2, d.h-2, colBG)
	ft := a.fs(10, false)
	cv.drawTextW(a.px(14), a.px(17), "使用说明", ft, colText)
	a.drawIconButton(cv, d.closeRect.x, d.closeRect.y, d.closeRect.w, d.closeRect.h, "close", d.hoverClose, false)

	padX := a.px(16)
	W := d.w
	// brand
	fBig := a.fs(13, true)
	f9 := a.fs(9, false)
	f8 := a.fs(8, false)
	fHead := a.fs(9, true)
	hBig, h9, h8 := textHeight(fBig), textHeight(f9), textHeight(f8)
	wBig := textWidth(fBig, appName)
	wVer := textWidth(f9, " v"+appVersion)
	bx := (W - (wBig + wVer)) / 2
	cv.drawTextTop(bx, d.brandY, appName, fBig, colText)
	cv.drawTextTop(bx+wBig, d.brandY+(hBig-h9), " v"+appVersion, f9, colStatusFg)
	// address
	wHead := textWidth(fHead, "项目地址：")
	left := padX
	cv.drawTextTop(left, d.addrY, "项目地址：", fHead, colText)
	cv.drawTextTop(left+wHead, d.addrY+(h9-h9), helpURL, f9, colAccent)
	// coffee label
	cv.drawTextTop(padX, d.coffeeY, "给作者点杯咖啡：", f8, colStatusFg)
	// pay images
	payW := d.payW
	cx1 := padX
	cx2 := padX + payW + a.px(12)
	if d.pay1 != nil {
		cv.blit(d.pay1, cx1, d.payY)
	}
	if d.pay2 != nil {
		cv.blit(d.pay2, cx2, d.payY)
	}
	nameY := d.payY + payW + a.px(4)
	cv.drawTextCenter(cx1+payW/2, nameY+h8/2, "微信", f8, colStatusFg)
	cv.drawTextCenter(cx2+payW/2, nameY+h8/2, "支付宝", f8, colStatusFg)
	// features
	hHead := textHeight(fHead)
	cv.drawTextTop(padX, d.featHeadY, "功能介绍", fHead, colText)
	numW := textWidth(f9, "1.") + a.px(6)
	y := d.featHeadY + hHead + a.px(6)
	for _, row := range d.featureRows {
		cv.drawTextTop(padX, y, row.num, f9, colStatusFg)
		for _, ln := range row.lines {
			cv.drawTextTop(padX+numW, y, ln, f9, colStatusFg)
			y += h9
		}
	}
	// keys
	cv.drawTextTop(padX, d.keysHeadY, "快捷键", fHead, colText)
	bold := a.fs(9, true)
	ky := d.keysY
	for _, k := range d.keyRows {
		cy := ky + a.px(18)/2
		x := d.indent
		for _, p := range k.parts {
			f := f9
			c := colStatusFg
			if p[1] == "1" {
				f = bold
				c = colText
			}
			x += cv.drawTextW(x, cy, p[0], f, c)
		}
		cv.drawTextW(d.indent+d.keyW, cy, k.desc, f9, colStatusFg)
		ky += a.px(18)
	}
	blitCanvas(hdc, cv, 0, 0, d.w, d.h)
}

func (d *helpDialog) close() {
	if d == nil || d.closed {
		return
	}
	d.closed = true
	if d.hwnd != 0 {
		pDestroyWindow.Call(d.hwnd)
		d.hwnd = 0
	}
	if liveHelp == d {
		liveHelp = nil
	}
	if d.onClosed != nil {
		d.onClosed()
	}
}
