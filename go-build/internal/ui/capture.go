package ui

import (
	"image"
	"syscall"
	"unsafe"

	"icopick/internal/engine"
)

type captureWin struct {
	a         *App
	hwnd      uintptr
	hintHwnd  uintptr
	vx, vy    int
	vw, vh    int
	snap      *image.NRGBA
	bright    *canvas
	dim       *canvas
	back      *canvas
	drawn     rect
	hintW     int
	hintH     int
	anchorSet bool
	ax, ay    int
	rectSet   bool
	x1, y1    int
	x2, y2    int
	closed    bool
}

var liveCapture *captureWin

const captureHint = "拖拽框选 1:1 区域   ·   右键 / Esc 取消"

func captureWndProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	c := liveCapture
	if c == nil || c.closed || (c.hwnd != hwnd && c.hintHwnd != hwnd) {
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
		return r
	}
	switch msg {
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		if hwnd == c.hwnd {
			var ps PAINTSTRUCT
			hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			if hdc != 0 {
				c.paint(hdc, ps.RcPaint)
				pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			}
			return 0
		}
	case WM_LBUTTONDOWN:
		lx, ly := lparamXY(lp)
		c.mouseDownAt(c.vx+int(lx), c.vy+int(ly))
		return 0
	case WM_MOUSEMOVE:
		lx, ly := lparamXY(lp)
		c.mouseMoveAt(c.vx+int(lx), c.vy+int(ly))
		return 0
	case WM_LBUTTONUP:
		lx, ly := lparamXY(lp)
		c.mouseUpAt(c.vx+int(lx), c.vy+int(ly))
		return 0
	case WM_RBUTTONDOWN:
		c.cancel()
		return 0
	case WM_KEYDOWN:
		if wp == VK_ESCAPE {
			c.cancel()
			return 0
		}
	case WM_SETCURSOR:
		setCursor(loadCursor(IDC_CROSS))
		return 1
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

var captureProcCb = syscall.NewCallback(captureWndProc)

func unionRect(a, b rect) rect {
	if a.w <= 0 || a.h <= 0 {
		return b
	}
	if b.w <= 0 || b.h <= 0 {
		return a
	}
	x0, y0 := minInt(a.x, b.x), minInt(a.y, b.y)
	x1, y1 := maxInt(a.x+a.w, b.x+b.w), maxInt(a.y+a.h, b.y+b.h)
	return rect{x0, y0, x1 - x0, y1 - y0}
}

func clipToScreen(r rect, vw, vh int) rect {
	x0, y0 := maxInt(r.x, 0), maxInt(r.y, 0)
	x1, y1 := minInt(r.x+r.w, vw), minInt(r.y+r.h, vh)
	if x1 <= x0 || y1 <= y0 {
		return rect{}
	}
	return rect{x0, y0, x1 - x0, y1 - y0}
}

func intersectRect(a, b rect) rect {
	x0, y0 := maxInt(a.x, b.x), maxInt(a.y, b.y)
	x1, y1 := minInt(a.x+a.w, b.x+b.w), minInt(a.y+a.h, b.y+b.h)
	if x1 <= x0 || y1 <= y0 {
		return rect{}
	}
	return rect{x0, y0, x1 - x0, y1 - y0}
}

// computeCaptureRect turns a drag from (ax,ay) to (mx,my) into a square
// selection clamped to the virtual screen (vx,vy,vw,vh), in screen coords.
func computeCaptureRect(ax, ay, mx, my, vx, vy, vw, vh int) (int, int, int, int) {
	dx, dy := mx-ax, my-ay
	sx, sy := 1, 1
	if dx < 0 {
		sx = -1
	}
	if dy < 0 {
		sy = -1
	}
	adx, ady := dx, dy
	if adx < 0 {
		adx = -adx
	}
	if ady < 0 {
		ady = -ady
	}
	side := maxInt(adx, ady)
	maxX := vx + vw - ax
	if sx < 0 {
		maxX = ax - vx
	}
	maxY := vy + vh - ay
	if sy < 0 {
		maxY = ay - vy
	}
	if side > maxX {
		side = maxX
	}
	if side > maxY {
		side = maxY
	}
	if side < 0 {
		side = 0
	}
	x1 := ax
	if sx < 0 {
		x1 = ax - side
	}
	y1 := ay
	if sy < 0 {
		y1 = ay - side
	}
	return x1, y1, x1 + side, y1 + side
}

// cropNRGBA copies the (x,y,w,h) window out of src; out-of-range areas stay transparent.
func cropNRGBA(src *image.NRGBA, x, y, w, h int) *image.NRGBA {
	if src == nil || w <= 0 || h <= 0 {
		return nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	sb := src.Bounds()
	for row := 0; row < h; row++ {
		sy := y + row
		if sy < sb.Min.Y || sy >= sb.Max.Y {
			continue
		}
		x0, x1 := x, x+w
		if x0 < sb.Min.X {
			x0 = sb.Min.X
		}
		if x1 > sb.Max.X {
			x1 = sb.Max.X
		}
		if x1 <= x0 {
			continue
		}
		sOff := (sy-sb.Min.Y)*src.Stride + (x0-sb.Min.X)*4
		dOff := row*out.Stride + (x0-x)*4
		copy(out.Pix[dOff:dOff+(x1-x0)*4], src.Pix[sOff:sOff+(x1-x0)*4])
	}
	return out
}

func (c *captureWin) mouseDownAt(mx, my int) {
	c.ax, c.ay = mx, my
	c.anchorSet = true
	c.clearSelection()
}

func (c *captureWin) mouseMoveAt(mx, my int) {
	if !c.anchorSet || c.closed {
		return
	}
	x1, y1, x2, y2 := computeCaptureRect(c.ax, c.ay, mx, my, c.vx, c.vy, c.vw, c.vh)
	c.updateSelection(x1, y1, x2, y2)
}

func (c *captureWin) mouseUpAt(mx, my int) {
	if c.closed || !c.anchorSet {
		return
	}
	c.mouseMoveAt(mx, my)
	ok := c.rectSet && c.x2-c.x1 >= c.a.px(8) && c.y2-c.y1 >= c.a.px(8)
	if !ok {
		c.cancel()
		return
	}
	sel := rect{c.x1, c.y1, c.x2 - c.x1, c.y2 - c.y1}
	var img *image.NRGBA
	if c.snap != nil {
		img = cropNRGBA(c.snap, sel.x-c.vx, sel.y-c.vy, sel.w, sel.h)
	}
	c.closed = true
	c.destroy()
	liveCapture = nil
	c.a.captureRect = sel
	c.a.captureImg = img
	c.a.capturePending = true
	setTimer(c.a.hwnd, 5, 90)
}

func (c *captureWin) cancel() {
	if c.closed {
		return
	}
	c.closed = true
	c.destroy()
	liveCapture = nil
	c.a.onCaptureCancel()
}

func (c *captureWin) destroy() {
	if c.hwnd != 0 {
		pDestroyWindow.Call(c.hwnd)
		c.hwnd = 0
	}
	if c.hintHwnd != 0 {
		pDestroyWindow.Call(c.hintHwnd)
		c.hintHwnd = 0
	}
	if c.bright != nil {
		c.bright.destroy()
		c.bright = nil
	}
	if c.dim != nil {
		c.dim.destroy()
		c.dim = nil
	}
	if c.back != nil {
		c.back.destroy()
		c.back = nil
	}
	c.snap = nil
}

// copyBack blits a region of src onto the composed back buffer.
func (c *captureWin) copyBack(src *canvas, r rect) {
	if c.back == nil || src == nil || r.w <= 0 || r.h <= 0 {
		return
	}
	pBitBlt.Call(c.back.memDC, uintptr(r.x), uintptr(r.y), uintptr(r.w), uintptr(r.h), src.memDC, uintptr(r.x), uintptr(r.y), SRCCOPY)
}

// clearSelection removes the current overlay from the back buffer and repaints that area.
func (c *captureWin) clearSelection() {
	old := c.drawn
	c.drawn = rect{}
	c.rectSet = false
	if old.w > 0 && old.h > 0 {
		c.copyBack(c.dim, old)
		invalidateRect(c.hwnd, old, false)
	}
}

// updateSelection repaints only the affected regions of the composed back buffer.
func (c *captureWin) updateSelection(x1, y1, x2, y2 int) {
	old := c.drawn
	if c.back == nil {
		c.x1, c.y1, c.x2, c.y2 = x1, y1, x2, y2
		c.rectSet = true
		invalidate(c.hwnd)
		return
	}
	if old.w > 0 && old.h > 0 {
		c.copyBack(c.dim, old)
	}
	c.x1, c.y1, c.x2, c.y2 = x1, y1, x2, y2
	c.rectSet = true
	c.drawSelection()
	dirty := clipToScreen(unionRect(old, c.drawn), c.vw, c.vh)
	invalidateRect(c.hwnd, dirty, false)
}

// drawSelection renders bright region, frame and size label into the back buffer.
func (c *captureWin) drawSelection() {
	lx, ly := c.x1-c.vx, c.y1-c.vy
	rx, ry := c.x2-c.vx, c.y2-c.vy
	bw, bh := rx-lx, ry-ly
	if bw <= 2 || bh <= 2 {
		c.drawn = rect{}
		return
	}
	sel := rect{lx, ly, bw, bh}
	if c.bright != nil {
		if r := intersectRect(sel, rect{0, 0, c.vw, c.vh}); r.w > 0 && r.h > 0 && c.back != nil {
			pBitBlt.Call(c.back.memDC, uintptr(r.x), uintptr(r.y), uintptr(r.w), uintptr(r.h), c.bright.memDC, uintptr(r.x), uintptr(r.y), SRCCOPY)
		}
	}
	if c.back != nil {
		black := rgb(0x000000)
		c.back.fillRect(lx, ly, bw, 1, black)
		c.back.fillRect(lx, ry-1, bw, 1, black)
		c.back.fillRect(lx, ly, 1, bh, black)
		c.back.fillRect(rx-1, ly, 1, bh, black)
	}
	a := c.a
	f := a.fs(9, false)
	side := c.x2 - c.x1
	txt := itoa(side) + " × " + itoa(side)
	tw := textWidth(f, txt) + a.px(12)
	if tw < 1 {
		tw = 1
	}
	lh := a.px(18)
	ty := ly - a.px(24)
	if ly < a.px(28) {
		ty = ly + a.px(4)
	}
	tx := lx
	if tx+tw > c.vw {
		tx = c.vw - tw
	}
	if tx < 0 {
		tx = 0
	}
	if ty+lh > c.vh {
		ty = c.vh - lh
	}
	if ty < 0 {
		ty = 0
	}
	lbl := rect{tx, ty, tw, lh}
	if c.back != nil {
		c.back.fillRect(tx, ty, tw, lh, rgb(0x000000))
		c.back.drawTextW(tx+a.px(6), ty+lh/2, txt, f, rgb(0xffffff))
	}
	c.drawn = clipToScreen(unionRect(sel, lbl), c.vw, c.vh)
}

func (c *captureWin) paint(hdc uintptr, paint RECT) {
	w := int(paint.W())
	h := int(paint.H())
	x, y := int(paint.Left), int(paint.Top)
	if w <= 0 || h <= 0 {
		x, y, w, h = 0, 0, c.vw, c.vh
	}
	r := clipToScreen(rect{x, y, w, h}, c.vw, c.vh)
	if r.w <= 0 || r.h <= 0 {
		return
	}
	if c.back != nil {
		pBitBlt.Call(hdc, uintptr(r.x), uintptr(r.y), uintptr(r.w), uintptr(r.h), c.back.memDC, uintptr(r.x), uintptr(r.y), SRCCOPY)
		return
	}
	fillHDC(hdc, r.x, r.y, r.w, r.h, 0x000000)
}

func fillHDC(hdc uintptr, x, y, w, h int, colorref uint32) {
	brush, _, _ := pCreateSolidBrush.Call(uintptr(colorref))
	if brush == 0 {
		return
	}
	r := RECT{int32(x), int32(y), int32(x + w), int32(y + h)}
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), brush)
	pDeleteObject.Call(brush)
}

func hintWndProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	c := liveCapture
	if c == nil || c.closed || c.hintHwnd != hwnd {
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
			cv := newCanvas(hdc, c.hintW, c.hintH)
			if cv != nil {
				cv.fillRect(0, 0, c.hintW, c.hintH, rgb(0x141821))
				cv.drawTextCenter(c.hintW/2, c.hintH/2, captureHint, c.a.fs(11, true), rgb(0xffffff))
				blitCanvas(hdc, cv, 0, 0, c.hintW, c.hintH)
				cv.destroy()
			}
			pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	case WM_LBUTTONDOWN:
		mx, my := getCursorPos()
		c.mouseDownAt(mx, my)
		return 0
	case WM_MOUSEMOVE:
		mx, my := getCursorPos()
		c.mouseMoveAt(mx, my)
		return 0
	case WM_LBUTTONUP:
		mx, my := getCursorPos()
		c.mouseUpAt(mx, my)
		return 0
	case WM_RBUTTONDOWN:
		c.cancel()
		return 0
	case WM_KEYDOWN:
		if wp == VK_ESCAPE {
			c.cancel()
			return 0
		}
	case WM_SETCURSOR:
		setCursor(loadCursor(IDC_CROSS))
		return 1
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

var hintProcCb = syscall.NewCallback(hintWndProc)

func startCapture(a *App) {
	if liveCapture != nil {
		return
	}
	vx, vy := getSystemMetrics(SM_XVIRTUALSCREEN), getSystemMetrics(SM_YVIRTUALSCREEN)
	vw, vh := getSystemMetrics(SM_CXVIRTUALSCREEN), getSystemMetrics(SM_CYVIRTUALSCREEN)
	if vw <= 0 || vh <= 0 {
		vx, vy = 0, 0
		vw, vh = getSystemMetrics(SM_CXSCREEN), getSystemMetrics(SM_CYSCREEN)
	}
	if vw <= 0 || vh <= 0 {
		a.onCaptureCancel()
		return
	}
	c := &captureWin{a: a, vx: vx, vy: vy, vw: vw, vh: vh}
	snap := captureScreenRect(vx, vy, vw, vh)
	refDC, _, _ := pGetDC.Call(0)
	if refDC != 0 {
		if snap != nil {
			img := engine.NewRGBA(vw, vh)
			copy(img.Pix, snap)
			c.snap = img
			if bc := newCanvas(refDC, vw, vh); bc != nil {
				for i := 0; i < vw*vh; i++ {
					s := i * 4
					bc.pix[s] = uint8(float64(img.Pix[s+2])*0.22 + 0.5)
					bc.pix[s+1] = uint8(float64(img.Pix[s+1])*0.22 + 0.5)
					bc.pix[s+2] = uint8(float64(img.Pix[s])*0.22 + 0.5)
					bc.pix[s+3] = 255
				}
				c.dim = bc
			}
			if bc2 := newCanvas(refDC, vw, vh); bc2 != nil {
				bc2.blit(img, 0, 0)
				c.bright = bc2
			}
			if c.dim != nil {
				if bk := newCanvas(refDC, vw, vh); bk != nil {
					copy(bk.pix, c.dim.pix)
					c.back = bk
				}
			}
		}
	}
	hf := a.fs(11, true)
	c.hintW = textWidth(hf, captureHint) + 2*a.px(14)
	c.hintH = textHeight(hf) + 2*a.px(8)
	registerWindowClass("IcoPickCapture", captureProcCb)
	registerWindowClass("IcoPickCaptureHint", hintProcCb)
	liveCapture = c
	c.hwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOPMOST, uintptr(unsafe.Pointer(u16p("IcoPickCapture"))), 0, WS_POPUP, uintptr(vx), uintptr(vy), uintptr(vw), uintptr(vh), 0, 0, getHInstance(), 0)
	if c.hwnd == 0 {
		c.destroy()
		liveCapture = nil
		if refDC != 0 {
			pReleaseDC.Call(0, refDC)
		}
		a.onCaptureCancel()
		return
	}
	hx := vx + (vw-c.hintW)/2
	hy := vy + maxInt(64, a.px(64)) - c.hintH/2
	c.hintHwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOPMOST, uintptr(unsafe.Pointer(u16p("IcoPickCaptureHint"))), 0, WS_POPUP, uintptr(hx), uintptr(hy), uintptr(c.hintW), uintptr(c.hintH), 0, 0, getHInstance(), 0)
	if refDC != 0 {
		pReleaseDC.Call(0, refDC)
	}
	showWindow(c.hwnd, SW_SHOW)
	setTopmost(c.hwnd, true)
	pSetForegroundWindow.Call(c.hwnd)
	pSetFocus.Call(c.hwnd)
	if c.hintHwnd != 0 {
		showWindow(c.hintHwnd, SW_SHOW)
		setTopmost(c.hintHwnd, true)
	}
	invalidate(c.hwnd)
}

func (a *App) onCaptureCancel() {
	a.btnScanPrimary = false
	a.setStatus("已取消截屏识别", colStatusFg)
}

// grabRectImage grabs the selected virtual-screen rect and decodes it as NRGBA.
func grabRectImage(r rect) (*image.NRGBA, bool) {
	data := captureScreenRect(r.x, r.y, r.w, r.h)
	if data == nil || len(data) != r.w*r.h*4 {
		return nil, false
	}
	img := engine.NewRGBA(r.w, r.h)
	copy(img.Pix, data)
	return img, true
}
