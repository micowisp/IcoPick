package ui

import (
	"math"
	"syscall"
	"unsafe"
)

type toastWin struct {
	a       *App
	hwnd    uintptr
	w, h    int
	title   string
	lines   []string
	warn    bool
	alpha   float64
	fading  bool
	created bool
}

var liveToast *toastWin

func toastWndProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	t := liveToast
	if t == nil || t.hwnd != hwnd {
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
			t.paint(hdc)
			pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	case WM_LBUTTONDOWN:
		t.close()
		return 0
	case WM_TIMER:
		if wp == 1 {
			killTimer(hwnd, 1)
			t.fading = true
			t.alpha = 1.0
			setTimer(hwnd, 2, 18)
		} else if wp == 2 {
			t.alpha -= 0.09
			if t.alpha <= 0.05 {
				t.close()
				return 0
			}
			pSetLayeredWindowAttributes.Call(hwnd, 0, uintptr(uint8(math.Round(t.alpha*255))), LWA_ALPHA)
		}
		return 0
	case WM_DESTROY:
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

var toastProcCb = syscall.NewCallback(toastWndProc)

func truncateRunes(s string, max int) string {
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	if max < 1 {
		return ""
	}
	return string(rs[:max-1]) + "…"
}

func toastHeight(a *App, title string, lines []string) int {
	ft := a.fs(9, true)
	fb := a.fs(9, false)
	h := a.px(9) + textHeight(ft) + a.px(2)
	n := len(lines)
	if n < 1 {
		n = 1
	}
	h += n*textHeight(fb) + a.px(9)
	if mn := a.px(54); h < mn {
		h = mn
	}
	return h
}

func showToast(a *App, title, body string, warn bool) {
	if liveToast != nil {
		liveToast.close()
	}
	registerWindowClass("IcoPickToast", toastProcCb)
	shown := truncateRunes(body, 300)
	fb := a.fs(9, false)
	lines := wrapCJK(fb, shown, a.px(262))
	if len(lines) == 0 {
		lines = []string{""}
	}
	w := a.px(300)
	h := toastHeight(a, title, lines)
	t := &toastWin{a: a, w: w, h: h, title: title, lines: lines, warn: warn, alpha: 1}
	ex := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED)
	t.hwnd, _, _ = pCreateWindowExW.Call(ex, uintptr(unsafe.Pointer(u16p("IcoPickToast"))), 0, WS_POPUP, 0, 0, uintptr(w), uintptr(h), a.hwnd, 0, getHInstance(), 0)
	if t.hwnd == 0 {
		return
	}
	liveToast = t
	t.created = true
	t.w, t.h = w, h
	t.reposition()
	pSetLayeredWindowAttributes.Call(t.hwnd, 0, 255, LWA_ALPHA)
	roundWindow(t.hwnd)
	showWindow(t.hwnd, SW_SHOWNOACTIVATE)
	invalidate(t.hwnd)
	setTimer(t.hwnd, 1, 5000)
}

func (t *toastWin) reposition() {
	if t == nil || t.hwnd == 0 {
		return
	}
	a := t.a
	r := getWindowRect(a.hwnd)
	mx, my, mw, mh := int(r.Left), int(r.Top), int(r.W()), int(r.H())
	x := maxInt(0, mx+mw-t.w-a.px(10))
	y := maxInt(0, my+mh-t.h-a.px(10))
	setWindowPos(t.hwnd, 0, x, y, t.w, t.h, SWP_NOZORDER|SWP_NOACTIVATE)
}

func (t *toastWin) paint(hdc uintptr) {
	if t == nil {
		return
	}
	a := t.a
	cv := newCanvas(hdc, t.w, t.h)
	if cv == nil {
		return
	}
	defer cv.destroy()
	cv.fillRect(0, 0, t.w, t.h, colBorder)
	cv.fillRect(1, 1, t.w-2, t.h-2, colCard)
	ft := a.fs(9, true)
	fb := a.fs(9, false)
	titleCol := colAccent
	if t.warn {
		titleCol = colErr
	}
	padX := a.px(12)
	y := a.px(9)
	cv.drawTextTop(padX, y, t.title, ft, titleCol)
	y += textHeight(ft) + a.px(2)
	lh := textHeight(fb)
	for _, ln := range t.lines {
		cv.drawTextTop(padX, y, ln, fb, colText)
		y += lh
	}
	blitCanvas(hdc, cv, 0, 0, t.w, t.h)
}

func (t *toastWin) close() {
	if t == nil {
		return
	}
	if t.hwnd != 0 {
		killTimer(t.hwnd, 1)
		killTimer(t.hwnd, 2)
		h := t.hwnd
		t.hwnd = 0
		if liveToast == t {
			liveToast = nil
		}
		pDestroyWindow.Call(h)
		return
	}
	if liveToast == t {
		liveToast = nil
	}
}

func blitCanvas(hdc uintptr, cv *canvas, x, y, w, h int) {
	if cv == nil || cv.memDC == 0 {
		return
	}
	pBitBlt.Call(hdc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), cv.memDC, 0, 0, SRCCOPY)
}
