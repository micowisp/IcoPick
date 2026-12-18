package ui

import (
	"image"
	"math"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

type col struct{ r, g, b uint8 }

func rgb(v uint32) col {
	return col{uint8(v >> 16), uint8(v >> 8), uint8(v)}
}

func hexCol(s string) col {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) < 6 {
		return col{0, 0, 0}
	}
	var v uint32
	for _, ch := range s[:6] {
		v <<= 4
		switch {
		case ch >= '0' && ch <= '9':
			v |= uint32(ch - '0')
		case ch >= 'a' && ch <= 'f':
			v |= uint32(ch-'a') + 10
		case ch >= 'A' && ch <= 'F':
			v |= uint32(ch-'A') + 10
		}
	}
	return rgb(v)
}

type canvas struct {
	w, h    int
	pix     []byte
	memDC   uintptr
	hbm     uintptr
	old     uintptr
	bits    uintptr
	trackDC uintptr
}

func newCanvas(hdcRef uintptr, w, h int) *canvas {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	memDC, _, _ := pCreateCompatibleDC.Call(hdcRef)
	if memDC == 0 {
		return nil
	}
	bmi := BITMAPINFOHEADER{BiSize: 40, BiWidth: int32(w), BiHeight: -int32(h), BiPlanes: 1, BiBitCount: 32}
	var bits uintptr
	hbm, _, _ := pCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bmi)), DIB_RGB_COLORS, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == 0 {
		pDeleteDC.Call(memDC)
		return nil
	}
	old, _, _ := pSelectObject.Call(memDC, hbm)
	cv := &canvas{w: w, h: h, memDC: memDC, hbm: hbm, old: old, bits: bits}
	cv.pix = unsafe.Slice((*byte)(unsafe.Pointer(bits)), w*h*4)
	return cv
}

func (c *canvas) destroy() {
	if c == nil {
		return
	}
	if c.memDC != 0 {
		if c.old != 0 {
			pSelectObject.Call(c.memDC, c.old)
		}
		pDeleteDC.Call(c.memDC)
	}
	if c.hbm != 0 {
		pDeleteObject.Call(c.hbm)
	}
	c.memDC = 0
	c.hbm = 0
	c.pix = nil
}

func (c *canvas) clear(col col) {
	b := [4]byte{col.b, col.g, col.r, 255}
	p := c.pix
	for i := 0; i < len(p); i += 4 {
		p[i] = b[0]
		p[i+1] = b[1]
		p[i+2] = b[2]
		p[i+3] = 255
	}
}

func (c *canvas) blendPx(x, y int, col col, a uint32) {
	if a == 0 || x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	off := (y*c.w + x) * 4
	if a >= 255 {
		c.pix[off] = col.b
		c.pix[off+1] = col.g
		c.pix[off+2] = col.r
		c.pix[off+3] = 255
		return
	}
	ia := 255 - a
	c.pix[off] = uint8((uint32(col.b)*a + uint32(c.pix[off])*ia + 127) / 255)
	c.pix[off+1] = uint8((uint32(col.g)*a + uint32(c.pix[off+1])*ia + 127) / 255)
	c.pix[off+2] = uint8((uint32(col.r)*a + uint32(c.pix[off+2])*ia + 127) / 255)
	c.pix[off+3] = 255
}

func (c *canvas) fillRect(x, y, w, h int, col col) {
	if w <= 0 || h <= 0 {
		return
	}
	x0, y0, x1, y1 := clampInt(x, 0, c.w), clampInt(y, 0, c.h), clampInt(x+w, 0, c.w), clampInt(y+h, 0, c.h)
	for py := y0; py < y1; py++ {
		row := py * c.w * 4
		for px := x0; px < x1; px++ {
			off := row + px*4
			c.pix[off] = col.b
			c.pix[off+1] = col.g
			c.pix[off+2] = col.r
			c.pix[off+3] = 255
		}
	}
}

func (c *canvas) blendRect(x, y, w, h int, col col, alpha uint8) {
	if alpha == 0 || w <= 0 || h <= 0 {
		return
	}
	for py := y; py < y+h; py++ {
		for px := x; px < x+w; px++ {
			c.blendPx(px, py, col, uint32(alpha))
		}
	}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sdRoundRect(px, py, x, y, w, h, r float64) float64 {
	cx := x + w/2
	cy := y + h/2
	hw := w/2 - r
	hh := h/2 - r
	if hw < 0 {
		hw = 0
	}
	if hh < 0 {
		hh = 0
	}
	qx := math.Abs(px-cx) - hw
	qy := math.Abs(py-cy) - hh
	ox := math.Max(qx, 0)
	oy := math.Max(qy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - r
}

// fillRoundRect draws an anti-aliased rounded rectangle (x,y,w,h in pixels).
func (c *canvas) fillRoundRect(x, y, w, h, r int, col col) {
	if w <= 0 || h <= 0 {
		return
	}
	if r <= 0 {
		c.fillRect(x, y, w, h, col)
		return
	}
	if r > w/2 {
		r = w / 2
	}
	if r > h/2 {
		r = h / 2
	}
	fx, fy, fw, fh, fr := float64(x), float64(y), float64(w), float64(h), float64(r)
	for py := y; py < y+h; py++ {
		ccy := float64(py) + 0.5
		for px := x; px < x+w; px++ {
			d := sdRoundRect(float64(px)+0.5, ccy, fx, fy, fw, fh, fr)
			cov := clampF(0.5-d, 0, 1)
			if cov > 0 {
				c.blendPx(px, py, col, uint32(cov*255+0.5))
			}
		}
	}
}

// strokeRoundRect draws an anti-aliased rounded-rect outline of thickness t inside bounds.
func (c *canvas) strokeRoundRect(x, y, w, h, r, t int, col col) {
	if w <= 0 || h <= 0 || t <= 0 {
		return
	}
	if r <= 0 {
		c.fillRect(x, y, w, t, col)
		c.fillRect(x, y+h-t, w, t, col)
		c.fillRect(x, y, t, h, col)
		c.fillRect(x+w-t, y, t, h, col)
		return
	}
	half := float64(t) / 2
	// centerline rect inset by half thickness
	fx, fy := float64(x)+half, float64(y)+half
	fw, fh := float64(w)-float64(t), float64(h)-float64(t)
	fr := float64(r) - half
	if fr < 0 {
		fr = 0
	}
	for py := y; py < y+h; py++ {
		ccy := float64(py) + 0.5
		for px := x; px < x+w; px++ {
			d := math.Abs(sdRoundRect(float64(px)+0.5, ccy, fx, fy, fw, fh, fr))
			cov := clampF(half+0.5-d, 0, 1)
			if cov > 0 {
				c.blendPx(px, py, col, uint32(cov*255+0.5))
			}
		}
	}
}

func (c *canvas) fillCircle(cx, cy, r float64, col col) {
	x0, y0 := int(math.Floor(cx-r-1)), int(math.Floor(cy-r-1))
	x1, y1 := int(math.Ceil(cx+r+1)), int(math.Ceil(cy+r+1))
	for py := y0; py <= y1; py++ {
		for px := x0; px <= x1; px++ {
			d := math.Hypot(float64(px)+0.5-cx, float64(py)+0.5-cy) - r
			cov := clampF(0.5-d, 0, 1)
			if cov > 0 {
				c.blendPx(px, py, col, uint32(cov*255+0.5))
			}
		}
	}
}

func (c *canvas) ring(cx, cy, r, thick float64, col col) {
	x0, y0 := int(math.Floor(cx-r-thick-1)), int(math.Floor(cy-r-thick-1))
	x1, y1 := int(math.Ceil(cx+r+thick+1)), int(math.Ceil(cy+r+thick+1))
	half := thick / 2
	for py := y0; py <= y1; py++ {
		for px := x0; px <= x1; px++ {
			dist := math.Abs(math.Hypot(float64(px)+0.5-cx, float64(py)+0.5-cy) - r)
			cov := clampF(half+0.5-dist, 0, 1)
			if cov > 0 {
				c.blendPx(px, py, col, uint32(cov*255+0.5))
			}
		}
	}
}

func distSeg(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = clampF(((px-x1)*dx+(py-y1)*dy)/l2, 0, 1)
	}
	return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
}

func (c *canvas) line(x1, y1, x2, y2, thick float64, col col) {
	minX := math.Min(x1, x2) - thick - 1
	maxX := math.Max(x1, x2) + thick + 1
	minY := math.Min(y1, y2) - thick - 1
	maxY := math.Max(y1, y2) + thick + 1
	half := thick / 2
	for py := int(math.Floor(minY)); py <= int(math.Ceil(maxY)); py++ {
		for px := int(math.Floor(minX)); px <= int(math.Ceil(maxX)); px++ {
			d := distSeg(float64(px)+0.5, float64(py)+0.5, x1, y1, x2, y2)
			cov := clampF(half+0.5-d, 0, 1)
			if cov > 0 {
				c.blendPx(px, py, col, uint32(cov*255+0.5))
			}
		}
	}
}

func (c *canvas) polygon(pts [][2]float64, col col) {
	if len(pts) < 3 {
		return
	}
	minX, maxX, minY, maxY := pts[0][0], pts[0][0], pts[0][1], pts[0][1]
	for _, p := range pts {
		minX, maxX = math.Min(minX, p[0]), math.Max(maxX, p[0])
		minY, maxY = math.Min(minY, p[1]), math.Max(maxY, p[1])
	}
	const ss = 4
	for py := int(math.Floor(minY)); py <= int(math.Ceil(maxY)); py++ {
		for px := int(math.Floor(minX)); px <= int(math.Ceil(maxX)); px++ {
			hits := 0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := float64(px) + (float64(sx)+0.5)/ss
					y := float64(py) + (float64(sy)+0.5)/ss
					if pointInPoly(x, y, pts) {
						hits++
					}
				}
			}
			if hits > 0 {
				c.blendPx(px, py, col, uint32(hits*255/16))
			}
		}
	}
}

func pointInPoly(x, y float64, pts [][2]float64) bool {
	inside := false
	n := len(pts)
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		xi, yi := pts[i][0], pts[i][1]
		xj, yj := pts[j][0], pts[j][1]
		if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
			inside = !inside
		}
	}
	return inside
}

// blit blends a straight-alpha NRGBA image onto the canvas at (x,y).
func (c *canvas) blit(img *image.NRGBA, x, y int) {
	if img == nil {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	for iy := 0; iy < h; iy++ {
		dy := y + iy
		if dy < 0 || dy >= c.h {
			continue
		}
		srcRow := (iy+b.Min.Y-img.Rect.Min.Y)*img.Stride + (b.Min.X-img.Rect.Min.X)*4
		dstRow := dy * c.w * 4
		for ix := 0; ix < w; ix++ {
			dx := x + ix
			if dx < 0 || dx >= c.w {
				continue
			}
			s := srcRow + ix*4
			a := img.Pix[s+3]
			if a == 0 {
				continue
			}
			off := dstRow + dx*4
			if a == 255 {
				c.pix[off] = img.Pix[s+2]
				c.pix[off+1] = img.Pix[s+1]
				c.pix[off+2] = img.Pix[s]
				c.pix[off+3] = 255
				continue
			}
			ia := 255 - uint32(a)
			c.pix[off] = uint8((uint32(img.Pix[s+2])*uint32(a) + uint32(c.pix[off])*ia + 127) / 255)
			c.pix[off+1] = uint8((uint32(img.Pix[s+1])*uint32(a) + uint32(c.pix[off+1])*ia + 127) / 255)
			c.pix[off+2] = uint8((uint32(img.Pix[s])*uint32(a) + uint32(c.pix[off+2])*ia + 127) / 255)
			c.pix[off+3] = 255
		}
	}
}

// ---------------- GDI text ----------------

type fontSpec struct {
	face string
	px   int
	bold bool
}

var (
	fontCache  = map[fontSpec]uintptr{}
	fontUI     = "Microsoft YaHei UI"
	fontIcon   = ""
	scratchDC  uintptr
	iconGlyphs = map[string]string{}
)

func getFont(f fontSpec) uintptr {
	if h, ok := fontCache[f]; ok {
		return h
	}
	if f.face == "" {
		f.face = fontUI
	}
	weight := uintptr(400)
	if f.bold {
		weight = 700
	}
	h, _, _ := pCreateFontW.Call(
		uintptr(int32(-f.px)), 0, 0, 0, weight,
		0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(u16p(f.face))),
	)
	fontCache[f] = h
	return h
}

func ensureScratch() uintptr {
	if scratchDC == 0 {
		scratchDC, _, _ = pCreateCompatibleDC.Call(0)
	}
	return scratchDC
}

func faceAvailable(face string) bool {
	dc := ensureScratch()
	if dc == 0 {
		return false
	}
	hf := getFont(fontSpec{face: face, px: 16})
	old, _, _ := pSelectObject.Call(dc, hf)
	buf := make([]uint16, 128)
	n, _, _ := pGetTextFaceW.Call(dc, 128, uintptr(unsafe.Pointer(&buf[0])))
	pSelectObject.Call(dc, old)
	if n == 0 {
		return false
	}
	name := syscall.UTF16ToString(buf[:n])
	return strings.EqualFold(strings.TrimSpace(name), face)
}

// detectIconFont picks the system icon font, or "" when neither is installed.
func detectIconFont() string {
	for _, cand := range []string{"Segoe Fluent Icons", "Segoe MDL2 Assets"} {
		if faceAvailable(cand) {
			return cand
		}
	}
	return ""
}

func measureText(f fontSpec, s string) (int, int) {
	dc := ensureScratch()
	if dc == 0 || s == "" {
		return 0, f.px
	}
	hf := getFont(f)
	old, _, _ := pSelectObject.Call(dc, hf)
	ws := utf16.Encode([]rune(s))
	var sz SIZE
	pGetTextExtentPoint32W.Call(dc, uintptr(unsafe.Pointer(&ws[0])), uintptr(len(ws)), uintptr(unsafe.Pointer(&sz)))
	pSelectObject.Call(dc, old)
	return int(sz.CX), int(sz.CY)
}

func textWidth(f fontSpec, s string) int {
	w, _ := measureText(f, s)
	return w
}

func textHeight(f fontSpec) int {
	_, h := measureText(f, "A")
	if h <= 0 {
		return f.px
	}
	return h
}

func (c *canvas) drawTextRaw(x, y int, s string, f fontSpec, col col) {
	if s == "" || c == nil || c.memDC == 0 {
		return
	}
	hf := getFont(f)
	ws := utf16.Encode([]rune(s))
	pSetBkMode.Call(c.memDC, 1)
	pSetTextColor.Call(c.memDC, uintptr(uint32(col.r)|uint32(col.g)<<8|uint32(col.b)<<16))
	old, _, _ := pSelectObject.Call(c.memDC, hf)
	pTextOutW.Call(c.memDC, uintptr(int32(x)), uintptr(int32(y)), uintptr(unsafe.Pointer(&ws[0])), uintptr(len(ws)))
	pSelectObject.Call(c.memDC, old)
}

// drawTextW draws left-aligned text with its vertical center at cy.
func (c *canvas) drawTextW(x, cy int, s string, f fontSpec, col col) int {
	w, h := measureText(f, s)
	c.drawTextRaw(x, cy-h/2, s, f, col)
	return w
}

func (c *canvas) drawTextCenter(cx, cy int, s string, f fontSpec, col col) {
	w, h := measureText(f, s)
	c.drawTextRaw(cx-w/2, cy-h/2, s, f, col)
}

func (c *canvas) drawTextE(right, cy int, s string, f fontSpec, col col) {
	w, h := measureText(f, s)
	c.drawTextRaw(right-w, cy-h/2, s, f, col)
}

// drawTextTop draws left-aligned text with the top of its cell at y.
func (c *canvas) drawTextTop(x, y int, s string, f fontSpec, col col) {
	c.drawTextRaw(x, y, s, f, col)
}

func ellipsize(f fontSpec, s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if textWidth(f, s) <= maxW {
		return s
	}
	rs := []rune(s)
	lo, hi := 0, len(rs)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		cand := strings.TrimRight(string(rs[:mid]), " ") + "…"
		if textWidth(f, cand) <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return strings.TrimRight(string(rs[:lo]), " ") + "…"
}

// ellipsisPrefix mirrors AppInfoBar._ellipsis (no rstrip, stops when overflow).
func ellipsisPrefix(f fontSpec, s string, maxW int) string {
	if textWidth(f, s) <= maxW {
		return s
	}
	out := ""
	for _, ch := range s {
		if textWidth(f, out+string(ch)+"…") > maxW {
			break
		}
		out += string(ch)
	}
	return out + "…"
}

const (
	noLineStart = "，。、；：？！）】｝」』”’,.;:?!)]}%"
	noLineEnd   = "（【｛「『“‘([{"
)

func wrapTokens(text string) []string {
	var out []string
	var buf strings.Builder
	for _, ch := range text {
		if ch < 128 && !unicode.IsSpace(ch) {
			buf.WriteRune(ch)
			continue
		}
		if buf.Len() > 0 {
			out = append(out, buf.String())
			buf.Reset()
		}
		out = append(out, string(ch))
	}
	if buf.Len() > 0 {
		out = append(out, buf.String())
	}
	return out
}

func wrapCJK(f fontSpec, text string, width int) []string {
	return wrapTextLines(text, width, func(s string) int { return textWidth(f, s) })
}

func wrapTextLines(text string, width int, meas func(string) int) []string {
	var lines []string
	cur := ""
	flush := func(extra string) {
		lines = append(lines, strings.TrimRight(cur+extra, " "))
		cur = ""
	}
	for _, tk := range wrapTokens(text) {
		if tk == "\n" {
			flush("")
			continue
		}
		if tk == " " {
			if cur != "" {
				cur += tk
			}
			continue
		}
		if meas(cur+tk) <= width {
			cur += tk
			continue
		}
		if strings.Contains(noLineStart, tk) && cur != "" {
			flush(tk)
			continue
		}
		if lr, sz := utf8.DecodeLastRuneInString(cur); cur != "" && sz > 0 && strings.ContainsRune(noLineEnd, lr) {
			hold := cur[len(cur)-sz:]
			cur = cur[:len(cur)-sz]
			flush("")
			cur = strings.TrimLeft(hold+tk, " ")
			continue
		}
		if cur != "" {
			flush("")
		}
		if meas(tk) > width {
			for _, ch := range tk {
				if meas(cur+string(ch)) <= width {
					cur += string(ch)
				} else {
					flush("")
					cur = string(ch)
				}
			}
		} else {
			cur = tk
		}
	}
	if cur != "" {
		lines = append(lines, strings.TrimRight(cur, " "))
	}
	var out []string
	for _, ln := range lines {
		if ln != "" {
			out = append(out, ln)
		}
	}
	if len(out) >= 2 {
		last := []rune(out[len(out)-1])
		prev := []rune(out[len(out)-2])
		if len(last) == 1 && len(prev) > 2 {
			out[len(out)-2] = strings.TrimRight(string(prev[:len(prev)-1]), " ")
			out[len(out)-1] = string(prev[len(prev)-1]) + out[len(out)-1]
		}
	}
	return out
}
