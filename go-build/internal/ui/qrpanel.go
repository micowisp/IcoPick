package ui

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"icopick/internal/engine"
	"icopick/internal/qr"
)

type qrState struct {
	text        string
	size        int
	ecc         string
	border      int
	transparent bool
	bg          string
	logo        *image.NRGBA
	logoPNG     []byte
	logoName    string
}

var activeApp *App

func defaultQRState(a *App) *qrState {
	t := readClipboardText()
	if len([]rune(t)) > 400 {
		t = ""
	}
	return &qrState{text: t, size: 500, ecc: "M", border: 0, transparent: false, bg: "#ffffff"}
}

// ------------- geometry -------------

func (a *App) qrTextBox() rect {
	L := &a.l
	return rect{L.colX, L.chipRow1Y, L.colW, L.sliderY + L.sliderH - L.chipRow1Y}
}

func (a *App) qrEccRects() [4]rect {
	L := &a.l
	gap4 := a.px(6)
	eccLW := a.px(62)
	bx := L.exX + L.exPad + eccLW + gap4
	bw := (L.exCW - eccLW - gap4 - 3*gap4) / 4
	var out [4]rect
	for i := 0; i < 4; i++ {
		out[i] = rect{bx + i*(bw+gap4), L.qrRowY[0], bw, L.btnH}
	}
	return out
}

func (a *App) qrSliderGeom(row int) (label rect, value rect, slider rect) {
	L := &a.l
	y := L.qrRowY[row]
	label = rect{L.exX + L.exPad, y, a.px(64), L.btnH}
	value = rect{L.exX + L.exPad + L.exCW - a.px(72), y, a.px(72), L.btnH}
	sw := L.exCW - a.px(68) - a.px(72) - a.px(12)
	slider = rect{L.exX + L.exPad + a.px(68), y, sw, L.btnH}
	return
}

func (a *App) qrBgRect() rect {
	L := &a.l
	y := L.qrRowY[3]
	return rect{L.exX + L.exPad + a.px(64), y + a.px(4), a.px(92), L.btnH - a.px(8)}
}

func (a *App) qrToggleRect() rect {
	L := &a.l
	return rect{L.exX + L.exPad + L.exCW - a.px(46), L.qrRowY[3] + (L.btnH-a.px(24))/2, a.px(46), a.px(24)}
}

func (a *App) qrLogoGeom() (logo rect, clear rect, hasClear bool, fold rect) {
	L := &a.l
	y := L.qrRowY[4]
	fold = rect{L.exX + L.exPad + L.exCW - L.qrFoldW, y, L.qrFoldW, L.btnH}
	W := L.exCW - L.qrFoldW - L.qrFoldGap
	gap := a.px(8)
	if a.qr != nil && a.qr.logo != nil {
		wsel := evenRound(float64(W-gap) * 0.75)
		wclr := W - gap - wsel
		logo = rect{L.exX + L.exPad, y, wsel, L.btnH}
		clear = rect{L.exX + L.exPad + wsel + gap, y, wclr, L.btnH}
		return logo, clear, true, fold
	}
	logo = rect{L.exX + L.exPad, y, W, L.btnH}
	return logo, rect{}, false, fold
}

// ------------- drawing -------------

func (a *App) drawQRPanel(cv *canvas) {
	L := &a.l
	q := a.qr
	if q == nil {
		return
	}
	// text box
	tb := a.qrTextBox()
	cv.fillRoundRect(tb.x, tb.y, tb.w, tb.h, L.btnR, colCard)
	cv.strokeRoundRect(tb.x, tb.y, tb.w, tb.h, L.btnR, 1, colLine)
	if a.editHwnd == 0 || a.editValue() == "" && getFocus() != a.editHwnd {
		f := a.fs(10, false)
		cv.drawTextTop(tb.x+a.px(18), tb.y+a.px(14), qr.Placeholder, f, hexCol(qr.PlaceholderF))
	}
	// row 1: ECC
	f9 := a.fs(9, false)
	lbl := rect{L.exX + L.exPad, L.qrRowY[0], a.px(62), L.btnH}
	cv.drawTextW(lbl.x, lbl.y+lbl.h/2, "纠错能力", f9, colStatusFg)
	rects := a.qrEccRects()
	for i, pair := range qr.ECCLabels {
		key := pair[0]
		label := pair[1]
		o := btnOpts{radius: L.btnR, font: a.fs(8, false), chip: true, selected: q.ecc == key}
		a.drawRoundButton(cv, rects[i].x, rects[i].y, rects[i].w, rects[i].h, label, o,
			a.hoverID == "qr_ecc_"+key, a.pressedID == "qr_ecc_"+key)
	}
	// rows 2,3: sliders
	a.drawQRDaSlider(cv, 1, "导出尺寸", float64(q.size), 50, 500, qr.SizeMin, qr.SizeMax, " px", itoa(q.size)+" px", "qr_size")
	a.drawQRDaSlider(cv, 2, "边缘空白", float64(q.border), 0, 20, qr.BorderMin, qr.BorderMax, " px", itoa(q.border)+" px", "qr_border")
	// row 4: bg color + transparent toggle
	y := L.qrRowY[3]
	cv.drawTextW(L.exX+L.exPad, y+L.btnH/2, "背景颜色", f9, colStatusFg)
	bg := a.qrBgRect()
	if q.transparent {
		cv.fillRoundRect(bg.x, bg.y, bg.w, bg.h, 0, rgb(0xf4f4f4))
		cv.strokeRoundRect(bg.x, bg.y, bg.w, bg.h, 0, 1, rgb(0xe6e6e6))
		cv.drawTextCenter(bg.x+bg.w/2, bg.y+bg.h/2, "透明", f9, colMuted)
	} else {
		c := hexCol(q.bg)
		if !bgHexValid(q.bg) {
			c = colCard
		}
		cv.fillRoundRect(bg.x, bg.y, bg.w, bg.h, 0, c)
		cv.strokeRoundRect(bg.x, bg.y, bg.w, bg.h, 0, 1, colLine)
		fg := colText
		if int(c.r)*299+int(c.g)*587+int(c.b)*114 < 128000 {
			fg = rgb(0xffffff)
		}
		cv.drawTextCenter(bg.x+bg.w/2, bg.y+bg.h/2, strings.ToUpper(q.bg), f9, fg)
	}
	tl := rect{L.exX + L.exPad + L.exCW - a.px(46) - a.px(8) - a.px(66), y, a.px(66), L.btnH}
	cv.drawTextE(tl.x+tl.w, y+L.btnH/2, "透明背景", f9, colStatusFg)
	tr := a.qrToggleRect()
	a.drawToggle(cv, tr.x, tr.y, tr.w, tr.h, q.transparent, true)
	// row 5: logo + clear + fold
	logoR, clearR, hasClear, foldR := a.qrLogoGeom()
	logoText := "选择中心 Logo"
	primary := false
	if q.logo != nil {
		primary = true
		logoText = q.logoName
		if logoText == "" {
			logoText = "已选择 Logo"
		}
	}
	a.drawRoundButton(cv, logoR.x, logoR.y, logoR.w, logoR.h, logoText,
		btnOpts{radius: L.btnR, font: f9, primary: primary, ellipsis: true},
		a.hoverID == "qr_logo", a.pressedID == "qr_logo")
	if hasClear {
		a.drawRoundButton(cv, clearR.x, clearR.y, clearR.w, clearR.h, "清除",
			btnOpts{radius: L.btnR, font: f9},
			a.hoverID == "qr_logo_clear", a.pressedID == "qr_logo_clear")
	}
	a.drawRoundButton(cv, foldR.x, foldR.y, foldR.w, foldR.h, "收起",
		btnOpts{radius: L.btnR, font: f9},
		a.hoverID == "qr_fold", a.pressedID == "qr_fold")
}

func bgHexValid(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func (a *App) drawQRDaSlider(cv *canvas, row int, label string, val, lo, hi float64, minV, maxV int, unit, valText, id string) {
	f9 := a.fs(9, false)
	lr, vr, sr := a.qrSliderGeom(row)
	cv.drawTextW(lr.x, lr.y+lr.h/2, label, f9, colStatusFg)
	cv.drawTextE(vr.x+vr.w, vr.y+vr.h/2, valText, f9, colText)
	a.drawSlider(cv, sr.x, sr.y, sr.w, sr.h, lo, hi, val, a.sliderActive == id)
}

// ------------- edit control -------------

func editWndProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	a := activeApp
	if a == nil || a.editHwnd != hwnd {
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
		return r
	}
	switch msg {
	case WM_KEYDOWN:
		if ctrlDown() {
			switch wp {
			case VK_RETURN:
				a.qrCtrlEnter()
				return 0
			case VK_O:
				a.onImport()
				return 0
			case VK_S:
				a.onSave()
				return 0
			case VK_C:
				sel := sendMessage(hwnd, 0x00B0, 0, 0) // EM_GETSEL
				if sel&0xFFFF == (sel>>16)&0xFFFF {
					a.onCopy()
					return 0
				}
			}
		}
		if wp == VK_ESCAPE {
			a.onClose()
			return 0
		}
	case WM_CHAR:
		if wp == 13 && ctrlDown() {
			return 0
		}
		if wp < 32 && wp != 8 && wp != 9 && wp != 13 {
			return 0
		}
	}
	r, _, _ := pCallWindowProcW.Call(a.editOldProc, hwnd, uintptr(msg), wp, lp)
	return r
}

var editProcCb = syscall.NewCallback(editWndProc)

func (a *App) qrCreateEdit() {
	if a.editHwnd != 0 || a.qr == nil {
		return
	}
	tb := a.qrTextBox()
	x, y := tb.x+a.px(8), tb.y+a.px(6)
	w, h := tb.w-a.px(16), tb.h-a.px(12)-a.px(0)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	style := uintptr(WS_CHILD | WS_VISIBLE | ES_MULTILINE | ES_AUTOVSCROLL | ES_WANTRETURN | ES_NOHIDESEL)
	hwnd, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(u16p("EDIT"))), 0, style,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), a.hwnd, 101, getHInstance(), 0)
	if hwnd == 0 {
		return
	}
	a.editHwnd = hwnd
	sendMessage(hwnd, WM_SETFONT, getFont(a.fs(10, false)), 1)
	sendMessage(hwnd, EM_SETLIMITTEXT, 0x7FFFFFFE, 0)
	lm := uintptr(a.px(10))
	rm := uintptr(a.px(4))
	sendMessage(hwnd, EM_SETMARGINS, EC_LEFTMARGIN|EC_RIGHTMARGIN, lm|(rm<<16))
	old, _, _ := pSetWindowLongPtrW.Call(hwnd, GWLP_WNDPROC, editProcCb)
	a.editOldProc = old
	if a.qr != nil && a.qr.text != "" {
		a.editSetText(a.qr.text)
	}
	a.updateEditVisibility()
}

func (a *App) qrDestroyEdit() {
	if a.editHwnd != 0 {
		h := a.editHwnd
		a.editHwnd = 0
		a.editOldProc = 0
		pDestroyWindow.Call(h)
	}
}

func (a *App) editRawText() string {
	if a.editHwnd == 0 {
		return ""
	}
	n := sendMessage(a.editHwnd, WM_GETTEXTLENGTH, 0, 0)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	sendMessage(a.editHwnd, WM_GETTEXT, n+1, uintptr(unsafe.Pointer(&buf[0])))
	s := syscall.UTF16ToString(buf[:n])
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

func (a *App) editValue() string {
	return strings.TrimSpace(a.editRawText())
}

func (a *App) editSetText(s string) {
	if a.editHwnd == 0 {
		return
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\n", "\r\n")
	ws := append(utf16.Encode([]rune(s)), 0)
	sendMessage(a.editHwnd, WM_SETTEXT, 0, uintptr(unsafe.Pointer(&ws[0])))
	sendMessage(a.editHwnd, 0x00B1, ^uintptr(0), ^uintptr(0)) // EM_SETSEL end
	sendMessage(a.editHwnd, 0x00B7, 0, 0)                     // EM_SCROLLCARET
}

func (a *App) updateEditVisibility() {
	if a.editHwnd == 0 {
		return
	}
	empty := a.editValue() == ""
	focused := getFocus() == a.editHwnd
	if !empty || focused {
		showWindow(a.editHwnd, SW_SHOW)
	} else {
		showWindow(a.editHwnd, SW_HIDE)
	}
}

func getFocus() uintptr {
	r, _, _ := pGetFocus.Call()
	return r
}

// ------------- panel actions -------------

func (a *App) onMakeQR() {
	if a.qrExpanded {
		a.qrCollapse()
		return
	}
	a.qrExpand()
}

func (a *App) qrExpand() {
	if a.qrExpanded {
		return
	}
	a.qrExpanded = true
	r := getWindowRect(a.hwnd)
	x, y := int(r.Left), int(r.Top)
	sw := getSystemMetrics(SM_CXSCREEN)
	if x+a.l.qrW > sw {
		x = maxInt(0, sw-a.l.qrW)
	}
	if a.qr == nil {
		a.qr = defaultQRState(a)
	}
	a.btnMakePrimary = true
	setWindowPos(a.hwnd, 0, x, y, a.l.qrW, a.l.winH, SWP_NOZORDER|SWP_NOACTIVATE)
	a.qrCreateEdit()
	if a.editHwnd != 0 {
		sendMessage(a.editHwnd, 0x00B7, 0, 0)
		pSetFocus.Call(a.editHwnd)
	}
	if a.qr.text != "" {
		a.scheduleQRLive()
	}
	a.setStatus("二维码配置：参数即时预览", colStatusFg)
	a.infoBar.followPos()
	if liveToast != nil {
		liveToast.reposition()
	}
	invalidate(a.hwnd)
}

func (a *App) qrCollapse() {
	if !a.qrExpanded {
		return
	}
	a.qrExpanded = false
	if a.qr != nil && a.editHwnd != 0 {
		a.qr.text = a.editValue()
	}
	killTimer(a.hwnd, 1)
	a.qrDestroyEdit()
	r := getWindowRect(a.hwnd)
	setWindowPos(a.hwnd, 0, int(r.Left), int(r.Top), a.l.winW, a.l.winH, SWP_NOZORDER|SWP_NOACTIVATE)
	a.btnMakePrimary = false
	a.setStatus("已收起二维码配置", colStatusFg)
	a.infoBar.followPos()
	if liveToast != nil {
		liveToast.reposition()
	}
	invalidate(a.hwnd)
}

func (a *App) scheduleQRLive() {
	killTimer(a.hwnd, 1)
	setTimer(a.hwnd, 1, 140)
}

func (a *App) qrCtrlEnter() {
	if !a.qrExpanded || a.qr == nil {
		return
	}
	v := a.editValue()
	if v == "" {
		if a.editHwnd != 0 {
			pSetFocus.Call(a.editHwnd)
		}
		return
	}
	a.qr.text = v
	a.qrDone(v, false)
}

func (a *App) qrChanged() {
	a.scheduleQRLive()
	invalidate(a.hwnd)
}

func (a *App) qrParams() (int, int, string, bool, string, *image.NRGBA, []byte) {
	q := a.qr
	size := clampInt(q.size, qr.SizeMin, qr.SizeMax)
	border := clampInt(q.border, qr.BorderMin, qr.BorderMax)
	ecc := q.ecc
	if ecc != "L" && ecc != "M" && ecc != "Q" && ecc != "H" {
		ecc = "M"
	}
	bg := q.bg
	if bg == "" {
		bg = "#ffffff"
	}
	return size, border, ecc, q.transparent, bg, q.logo, q.logoPNG
}

func (a *App) qrLive() {
	if !a.qrExpanded || a.qr == nil {
		return
	}
	v := a.editValue()
	if v == "" {
		return
	}
	a.qr.text = v
	a.qrDone(v, true)
}

func (a *App) qrFail(msg string, live bool) {
	if msg == "" {
		msg = "生成失败"
	}
	first := strings.SplitN(msg, "\n", 2)[0]
	a.setStatus(first, colErr)
	if !live {
		showToast(a, "无法生成二维码", msg, true)
	}
}

func (a *App) qrDone(text string, live bool) {
	if a.qr == nil {
		return
	}
	size, border, ecc, transparent, bg, logo, logoPNG := a.qrParams()
	opt := qr.Options{Target: size, Border: border, ECC: ecc, Transparent: transparent, BG: bg, Logo: logo}
	img, err := qr.MakeImage(text, opt)
	if err != nil {
		a.qrFail(err.Error(), live)
		return
	}
	svg, err := qr.MakeSVG(text, opt, logoPNG)
	if err != nil {
		a.qrFail(err.Error(), live)
		return
	}
	a.infoBar.clear()
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	cur := &engine.IconResult{Image: img, Kind: "IMAGE", Source: "生成的二维码", Width: w, Height: h,
		Variants: map[int]*image.NRGBA{w: img}}
	a.current = cur
	a.currentPath = ""
	a.saveStem = "qrcode"
	a.qrSaveToken = cur
	a.qrSVG = svg
	a.refreshStates()
	extra := "   " + ecc + " 级纠错"
	if transparent {
		extra += " · 透明背景"
	}
	if logo != nil {
		extra += " · 中心 Logo"
	}
	a.setStatus("已生成二维码   "+itoa(w)+"×"+itoa(h)+extra+"   "+itoa(utf8Len(text))+" 字符", colStatusFg)
	invalidate(a.hwnd)
}

func utf8Len(s string) int {
	return len([]rune(s))
}

func (a *App) qrPickECC(key string) {
	if a.qr == nil {
		return
	}
	a.qr.ecc = key
	a.qrChanged()
}

func (a *App) qrPickColor() {
	if a.qr == nil || a.qr.transparent {
		return
	}
	picked, ok := chooseColor(a.hwnd, a.qr.bg)
	if !ok || picked == "" {
		return
	}
	a.qr.bg = picked
	a.qrChanged()
}

func (a *App) qrToggleTransparent() {
	if a.qr == nil {
		return
	}
	a.qr.transparent = !a.qr.transparent
	a.qrChanged()
}

func (a *App) qrPickLogo() {
	if a.qr == nil {
		return
	}
	p := openFileDialog(a.hwnd, "选择中心 Logo", "", [][2]string{
		{"图片", "*.png *.jpg *.jpeg *.webp *.bmp"},
		{"全部文件", "*.*"},
	})
	if p == "" {
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		showToast(a, "Logo 读取失败", err.Error(), true)
		return
	}
	img := engine.DecodeImage(data)
	if img == nil {
		showToast(a, "Logo 读取失败", "无法解码图片："+filepath.Base(p), true)
		return
	}
	a.qr.logo = img
	a.qr.logoPNG = engine.EncodePNG(img)
	a.qr.logoName = filepath.Base(p)
	if a.qr.ecc != "H" {
		a.qr.ecc = "H"
	}
	a.qrChanged()
}

func (a *App) qrClearLogo() {
	if a.qr == nil {
		return
	}
	a.qr.logo = nil
	a.qr.logoPNG = nil
	a.qr.logoName = ""
	a.qrChanged()
}

// ------------- slider handling for the panel -------------

func (a *App) qrSliderMove(id string, mx int) {
	if a.qr == nil {
		return
	}
	if id == "qr_size" {
		_, _, sr := a.qrSliderGeom(1)
		raw := a.sliderValueAt(sr.x, sr.y, sr.w, sr.h, qr.SizeMin, qr.SizeMax, mx)
		v := evenRound(raw)
		snapped := clampInt(evenRound(float64(v)/10.0)*10, qr.SizeMin, qr.SizeMax)
		if snapped != a.qr.size {
			a.qr.size = snapped
		}
		a.qrChanged()
		return
	}
	if id == "qr_border" {
		_, _, sr := a.qrSliderGeom(2)
		raw := a.sliderValueAt(sr.x, sr.y, sr.w, sr.h, qr.BorderMin, qr.BorderMax, mx)
		v := clampInt(evenRound(raw), qr.BorderMin, qr.BorderMax)
		if v != a.qr.border {
			a.qr.border = v
		}
		a.qrChanged()
	}
}
