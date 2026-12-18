package ui

import (
	"fmt"
	"syscall"
	"unsafe"

	"icopick/internal/engine"
)

type infoBar struct {
	a          *App
	hwnd       uintptr
	w, h       int
	rows       int
	visible    bool
	iconic     bool
	posSet     bool
	px, py     int
	hoverMini  int // 0 copy-all, 1 collapse, -1 none
	hoverField int // index of hovered value, -1 none
}

var liveInfoBar *infoBar

func (b *infoBar) title() string {
	if b.a.info == nil {
		return ""
	}
	return fmt.Sprintf("应用信息 · %s    %s", b.a.info.Kind, b.a.info.Name)
}

func (b *infoBar) miniRect(idx int) rect {
	a := b.a
	w := a.px(54)
	h := a.px(26)
	x := a.l.winW - a.px(130)
	if idx == 1 {
		x = a.l.winW - a.px(70)
	}
	return rect{x, a.px(2), w, h}
}

func (b *infoBar) cellRect(i int) rect {
	a := b.a
	cw := (a.l.winW - a.px(28)) / 3
	r, c := i/3, i%3
	return rect{a.px(14) + c*cw, a.px(34) + r*a.px(38), cw - a.px(8), a.px(36)}
}

func (b *infoBar) valueRect(i int) rect {
	cr := b.cellRect(i)
	keyH := textHeight(b.a.fs(8, false))
	return rect{cr.x, cr.y + keyH, cr.w, cr.h - keyH}
}

func infoProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	b := liveInfoBar
	if b == nil || b.hwnd != hwnd {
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
			b.paint(hdc)
			pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	case WM_MOUSEMOVE:
		mx, my := lparamXY(lp)
		b.onMouseMove(int(mx), int(my))
		trackLeave(hwnd)
		return 0
	case WM_MOUSELEAVE:
		if b.hoverMini != -1 || b.hoverField != -1 {
			b.hoverMini, b.hoverField = -1, -1
			invalidate(hwnd)
		}
		return 0
	case WM_LBUTTONDOWN:
		mx, my := lparamXY(lp)
		b.onClick(int(mx), int(my))
		return 0
	case WM_TIMER:
		if wp == 1 {
			b.followTick()
		}
		return 0
	case WM_DESTROY:
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

var infoProcCb = syscall.NewCallback(infoProc)

func newInfoBar(a *App) *infoBar {
	b := &infoBar{a: a, hoverMini: -1, hoverField: -1, w: a.l.winW}
	b.h = a.px(34) + a.px(38) + a.px(10)
	registerWindowClass("IcoPickInfoBar", infoProcCb)
	liveInfoBar = b
	b.hwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOPMOST|WS_EX_TOOLWINDOW, uintptr(unsafe.Pointer(u16p("IcoPickInfoBar"))), 0, WS_POPUP, 0, 0, uintptr(b.w), uintptr(b.h), a.hwnd, 0, getHInstance(), 0)
	if b.hwnd != 0 {
		roundWindow(b.hwnd)
		setTimer(b.hwnd, 1, 180)
	}
	return b
}

func (b *infoBar) onMouseMove(mx, my int) {
	hm, hf := -1, -1
	for i := 0; i < 2; i++ {
		if b.miniRect(i).contains(mx, my) {
			hm = i
		}
	}
	if b.a.info != nil && hm == -1 {
		for i := range b.a.info.Fields {
			if b.valueRect(i).contains(mx, my) {
				hf = i
				break
			}
		}
	}
	if hm != b.hoverMini || hf != b.hoverField {
		b.hoverMini, b.hoverField = hm, hf
		invalidate(b.hwnd)
	}
}

func (b *infoBar) onClick(mx, my int) {
	if b.miniRect(0).contains(mx, my) {
		b.copyAll()
		return
	}
	if b.miniRect(1).contains(mx, my) {
		b.collapse()
		return
	}
	if b.a.info != nil {
		for i, f := range b.a.info.Fields {
			if b.valueRect(i).contains(mx, my) {
				copyTextToClipboard(f.Value)
				b.a.setStatus("已复制应用信息字段", colStatusFg)
				return
			}
		}
	}
}

func (b *infoBar) copyAll() {
	if b.a.info == nil {
		return
	}
	info := b.a.info
	lines := fmt.Sprintf("%s  %s", info.Kind, info.Name)
	for _, f := range info.Fields {
		lines += fmt.Sprintf("\n%s: %s", f.Label, f.Value)
	}
	copyTextToClipboard(lines)
	b.a.setStatus("已复制全部应用信息", colStatusFg)
}

func (b *infoBar) paint(hdc uintptr) {
	a := b.a
	cv := newCanvas(hdc, b.w, b.h)
	if cv == nil {
		return
	}
	defer cv.destroy()
	cv.fillRect(0, 0, b.w, b.h, colBorder)
	cv.fillRect(1, 1, b.w-2, b.h-2, colBG)

	ft := a.fs(9, true)
	tf := a.fs(8, false)
	fk := a.fs(8, false)
	fv := a.fs(9, false)
	// header
	tw := a.l.winW - a.px(160)
	cv.drawTextW(a.px(14), a.px(15), ellipsisPrefix(ft, b.title(), tw), ft, colText)
	for i, label := range []string{"复制信息", "收起"} {
		r := b.miniRect(i)
		if b.hoverMini == i {
			cv.fillRoundRect(r.x, r.y, r.w, r.h, a.px(4), colCardHover)
		}
		cv.drawTextCenter(r.x+r.w/2, r.y+r.h/2, label, tf, colMuted)
	}
	// fields
	if a.info != nil {
		cw := (a.l.winW - a.px(28)) / 3
		for i, f := range a.info.Fields {
			cr := b.cellRect(i)
			cv.drawTextW(cr.x, cr.y+textHeight(fk)/2, ellipsisPrefix(fk, f.Label, cr.w), fk, colMuted)
			vy := cr.y + textHeight(fk) + textHeight(fv)/2
			col := colText
			if b.hoverField == i {
				col = colAccent
			}
			cv.drawTextW(cr.x, vy, ellipsisPrefix(fv, f.Value, cw-a.px(16)), fv, col)
		}
	}
	blitCanvas(hdc, cv, 0, 0, b.w, b.h)
}

func (b *infoBar) show(info *engine.AppInfo) {
	if info == nil {
		b.clear()
		return
	}
	a := b.a
	a.info = info
	a.infoCollapsed = false
	rows := (len(info.Fields) + 2) / 3
	if rows < 1 {
		rows = 1
	}
	b.rows = rows
	b.h = a.px(34) + rows*a.px(38) + a.px(10)
	b.visible = true
	b.posSet = false
	if b.hwnd != 0 {
		showWindow(b.hwnd, SW_SHOWNOACTIVATE)
	}
	b.ensureFit()
	b.followPos()
	invalidate(b.hwnd)
	invalidate(a.hwnd)
}

func (b *infoBar) hide() {
	b.visible = false
	if b.hwnd != 0 {
		showWindow(b.hwnd, SW_HIDE)
	}
}

func (b *infoBar) clear() {
	b.hide()
	b.a.info = nil
	b.a.infoCollapsed = false
	b.hoverMini, b.hoverField = -1, -1
	invalidate(b.a.hwnd)
}

func (b *infoBar) collapse() {
	if b.a.info == nil {
		b.clear()
		return
	}
	b.hide()
	b.a.infoCollapsed = true
	b.a.setStatus("应用信息已收起", colStatusFg)
}

func (b *infoBar) expand() {
	if b.a.info == nil {
		return
	}
	b.show(b.a.info)
	b.a.setStatus("应用信息已展开", colStatusFg)
}

func (b *infoBar) syncTopmost(on bool) {
	if b.hwnd != 0 {
		setTopmost(b.hwnd, on)
	}
}

func (b *infoBar) targetPos() (int, int) {
	a := b.a
	r := getWindowRect(a.hwnd)
	sh := getSystemMetrics(SM_CYSCREEN)
	x := int(r.Left)
	y := int(r.Bottom)
	if y+b.h > sh && int(r.Top) >= b.h {
		y = int(r.Top) - b.h
	}
	return x, y
}

func (b *infoBar) ensureFit() {
	a := b.a
	r := getWindowRect(a.hwnd)
	sh := getSystemMetrics(SM_CYSCREEN)
	y := int(r.Top)
	need := y + int(r.H()) + b.h
	if need > sh {
		newY := maxInt(0, int(y-(need-sh)-a.px(8)))
		setWindowPos(a.hwnd, 0, int(r.Left), newY, 0, 0, SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE)
	}
}

func (b *infoBar) followPos() {
	if b.hwnd == 0 || !b.visible {
		return
	}
	x, y := b.targetPos()
	if !b.posSet || x != b.px || y != b.py {
		b.posSet = true
		b.px, b.py = x, y
		setWindowPos(b.hwnd, 0, x, y, b.w, b.h, SWP_NOZORDER|SWP_NOACTIVATE)
	}
}

func (b *infoBar) followTick() {
	a := b.a
	iconic, _, _ := pIsIconic.Call(a.hwnd)
	ic := iconic != 0
	if ic != b.iconic {
		b.iconic = ic
		if ic {
			if b.hwnd != 0 {
				showWindow(b.hwnd, SW_HIDE)
			}
		} else if b.visible {
			if b.hwnd != 0 {
				showWindow(b.hwnd, SW_SHOWNOACTIVATE)
			}
		}
	}
	if b.visible && !ic {
		b.followPos()
	}
}

func trackLeave(hwnd uintptr) {
	type trackMouseEvent struct {
		cbSize      uint32
		dwFlags     uint32
		hwndTrack   uintptr
		dwHoverTime uint32
	}
	tme := trackMouseEvent{cbSize: uint32(unsafe.Sizeof(trackMouseEvent{})), dwFlags: 2, hwndTrack: hwnd}
	pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
}
