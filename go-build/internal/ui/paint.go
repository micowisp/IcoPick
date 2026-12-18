package ui

import (
	"image"
	"math"

	"icopick/internal/engine"
)

type btnOpts struct {
	radius   int
	font     fontSpec
	chip     bool
	primary  bool
	selected bool
	accent   bool
	disabled bool
	ellipsis bool
}

func (a *App) btnDisplayText(text string, o btnOpts, w int) string {
	if !o.ellipsis {
		return text
	}
	limit := a.px(24)
	if lim := w - a.px(18); lim > limit {
		limit = lim
	}
	if textWidth(o.font, text) <= limit {
		return text
	}
	return ellipsize(o.font, text, limit)
}

func (a *App) drawRoundButton(cv *canvas, x, y, w, h int, text string, o btnOpts, hover, pressed bool) {
	if o.radius <= 0 {
		o.radius = a.l.btnR
	}
	if o.font.px == 0 {
		o.font = a.fs(9, false)
	}
	if o.disabled {
		hover, pressed = false, false
	}
	var fill, outline, fg col
	switch {
	case o.disabled:
		fill, outline, fg = rgb(0xf4f4f4), rgb(0xe6e6e6), rgb(0xb9bec6)
	case o.primary:
		fill = colAccent
		if pressed {
			fill = rgb(0x1f57c9)
		} else if hover {
			fill = rgb(0x1c5fe0)
		}
		outline = fill
		fg = rgb(0xffffff)
	case o.chip && o.selected:
		fill, outline, fg = colAccent, colAccent, rgb(0xffffff)
	case pressed:
		fill, outline, fg = rgb(0xe6eeff), colAccent, colAccent
	case hover:
		fill, outline = colCardHover, colCardLineHover
		if o.chip || o.accent {
			fg = colAccent
		} else {
			fg = colText
		}
	default:
		fill, outline = colCard, colLine
		if o.accent {
			fg = colAccent
		} else {
			fg = colText
		}
	}
	cv.fillRoundRect(x, y, w, h, o.radius, fill)
	cv.strokeRoundRect(x, y, w, h, o.radius, 1, outline)
	dy := 0
	if pressed && !o.disabled {
		dy = 1
	}
	cv.drawTextCenter(x+w/2, y+h/2+dy, a.btnDisplayText(text, o, w), o.font, fg)
}

func (a *App) drawIconButton(cv *canvas, x, y, w, h int, kind string, hover, active bool) {
	fg := colIconFg
	if active && kind == "pin" {
		fg = colAccent
	}
	if hover {
		bg := rgb(0xe6e6e6)
		if kind == "close" {
			bg = rgb(0xf4d3d0)
			fg = rgb(0xc0392b)
		}
		cv.fillRoundRect(x, y, w, h, a.px(4), bg)
	}
	cx, cy := float64(x)+float64(w)/2.0, float64(y)+float64(h)/2.0
	if fontIcon != "" {
		fsz := evenRound(19 * a.scale)
		if fsz < 9 {
			fsz = 9
		}
		f := fontSpec{face: fontIcon, px: fsz}
		cv.drawTextCenter(int(cx), int(cy), iconGlyphs[kind], f, fg)
		return
	}
	a.paintIconVector(cv, cx, cy, kind, fg, active)
}

func (a *App) paintIconVector(cv *canvas, cx, cy float64, kind string, c col, active bool) {
	px := func(v float64) float64 { return v * a.scale }
	switch kind {
	case "pin":
		top := cy - px(6)
		bot := cy + px(1.2)
		th := math.Max(2, px(1.8))
		cv.line(cx-px(4.6), top, cx+px(4.6), top, th, c)
		body := [][2]float64{
			{cx - px(3.4), top + px(1)},
			{cx + px(3.4), top + px(1)},
			{cx + px(1.8), bot},
			{cx - px(1.8), bot},
		}
		bw := math.Max(1, px(1.2))
		if active {
			cv.polygon(body, c)
		}
		for i := 0; i < 4; i++ {
			p1, p2 := body[i], body[(i+1)%4]
			cv.line(p1[0], p1[1], p2[0], p2[1], bw, c)
		}
		cv.line(cx, bot, cx, cy+px(6), math.Max(1, px(1.3)), c)
	case "min":
		cv.line(cx-px(5), cy, cx+px(5), cy, math.Max(2, px(1.6)), c)
	case "close":
		d := px(4.6)
		th := math.Max(2, px(1.6))
		cv.line(cx-d, cy-d, cx+d, cy+d, th, c)
		cv.line(cx-d, cy+d, cx+d, cy-d, th, c)
	case "help":
		r := px(6)
		cv.ring(cx, cy, r, math.Max(1, px(1.3)), c)
		f := fontSpec{face: fontUI, px: maxInt(8, int(math.Round(px(9))))}
		cv.drawTextCenter(int(cx), int(cy), "?", f, c)
	}
}

func (a *App) drawSlider(cv *canvas, x, y, w, h int, lo, hi, val float64, active bool) {
	troughH := a.px(8)
	cv.fillRoundRect(x, y+(h-troughH)/2, w, troughH, troughH/2, rgb(0xd5d7db))
	d := a.px(16)
	rad := float64(d) / 2
	t := 0.0
	if hi > lo {
		t = clampF((val-lo)/(hi-lo), 0, 1)
	}
	tcx := float64(x) + rad + (float64(w)-2*rad)*t
	tcy := float64(y) + float64(h)/2
	cv.fillCircle(tcx, tcy, rad, colBG)
	ringW := math.Max(2, float64(a.px(2)))
	fillCol := colAccent
	if active {
		fillCol = rgb(0x1f57c9)
	}
	cv.fillCircle(tcx, tcy, rad-ringW, fillCol)
}

func (a *App) sliderValueAt(x, y, w, h int, lo, hi float64, mx int) float64 {
	d := float64(a.px(16))
	rad := d / 2
	inner := float64(w) - 2*rad
	t := 0.0
	if inner > 0 {
		t = clampF((float64(mx)-float64(x)-rad)/inner, 0, 1)
	}
	return lo + t*(hi-lo)
}

func (a *App) drawToggle(cv *canvas, x, y, w, h int, on, enabled bool) {
	track := rgb(0xd5d7db)
	if on {
		track = colAccent
	}
	if !enabled {
		track = rgb(0xe6e6e6)
	}
	cv.fillRoundRect(x+1, y+1, w-2, h-2, (h-2)/2, track)
	r := h - a.px(8)
	var cx int
	if on {
		cx = w - a.px(4) - r/2
	} else {
		cx = a.px(4) + r/2
	}
	cy := h / 2
	cv.fillCircle(float64(x+cx), float64(y+cy), float64(r)/2, rgb(0xffffff))
}

func (a *App) appInfoToggleX() int {
	f := a.fs(8, false)
	tw := textWidth(f, a.statusText)
	span := a.px(258) - a.px(66)
	off := tw + a.px(6)
	if off > span {
		off = span
	}
	if off < 0 {
		off = 0
	}
	return a.l.previewX + off
}

// statusMaxWidth returns the available width for the status text.
func (a *App) statusMaxWidth() int {
	if a.infoCollapsed && a.info != nil {
		w := a.appInfoToggleX() - a.l.previewX
		if mn := a.px(48); w < mn {
			w = mn
		}
		return w
	}
	return a.px(258)
}

func (a *App) drawPreview(cv *canvas) {
	L := &a.l
	// outer box
	cv.fillRect(L.previewX, L.previewY, L.previewW, L.previewH, rgb(0xececec))
	cv.strokeRoundRect(L.previewX, L.previewY, L.previewW, L.previewH, 0, 1, rgb(0xb8b8b8))
	if a.dropHover {
		cv.strokeRoundRect(L.previewX, L.previewY, L.previewW, L.previewH, 0, 2, colAccent)
	}
	rx, ry, rw, rh := L.previewX+1, L.previewY+1, L.previewW-2, L.previewH-2
	if a.current == nil {
		a.drawDropHint(cv, rx, ry, rw, rh)
		return
	}
	w := maxInt(rw, a.px(40))
	h := maxInt(rh, a.px(40))
	img := a.current.Image
	if img == nil {
		a.drawDropHint(cv, rx, ry, rw, rh)
		return
	}
	iw, ih := img.Bounds().Dx(), img.Bounds().Dy()
	pad := a.px(14)
	scale := math.Min(float64(w-2*pad)/float64(iw), float64(h-2*pad)/float64(ih))
	if iw <= 128 && !a.current.IsAppPackage() {
		scale = math.Min(scale, 4.0)
	}
	nw := maxInt(1, int(float64(iw)*scale))
	nh := maxInt(1, int(float64(ih)*scale))
	var shown *image.NRGBA
	if nw == iw && nh == ih {
		shown = img
	} else {
		shown = engine.ResizeNRGBA(img, nw, nh)
	}
	if a.roundPct > 0 {
		shown = engine.RoundCorners(shown, float64(a.roundPct))
	}
	x0 := rx + (w-nw)/2
	y0 := ry + (h-nh)/2
	cv.fillRect(x0, y0, nw, nh, rgb(0xffffff))
	cell := a.px(8)
	if cell < 4 {
		cell = 4
	}
	for gy := 0; gy < nh; gy += cell {
		for gx := 0; gx < nw; gx += cell {
			if ((gx/cell)+(gy/cell))%2 == 0 {
				cw := minInt(cell, nw-gx)
				ch := minInt(cell, nh-gy)
				cv.fillRect(x0+gx, y0+gy, cw, ch, rgb(0xe4e4e4))
			}
		}
	}
	cv.blit(shown, x0, y0)
}

func (a *App) drawDropHint(cv *canvas, rx, ry, rw, rh int) {
	w, h := maxInt(rw, a.px(40)), maxInt(rh, a.px(40))
	cx, cy := float64(w)/2.0, float64(h)/2.0
	cv.drawTextCenter(rx+int(cx), ry+int(cy-float64(a.px(42))), "拖拽文件到此处", a.fs(11, false), colHintMain)
	cv.drawTextCenter(rx+int(cx), ry+int(cy-float64(a.px(20))), "或点击选择文件", a.fs(10, false), colHintSub)
	f := a.fs(8, false)
	label := "支持： "
	line1, line2 := engine.AppFormatsText, engine.ImageFormatsText
	wLabel := textWidth(f, label)
	blockW := maxInt(wLabel+textWidth(f, line1), textWidth(f, line2))
	left := float64(cx - float64(blockW)/2.0)
	y := cy + float64(a.px(16))
	step := a.px(18)
	cv.drawTextW(rx+int(left), ry+int(y), label, f, colHintMain)
	cv.drawTextW(rx+int(left)+wLabel, ry+int(y), line1, f, colHintList)
	cv.drawTextW(rx+int(left), ry+int(y)+step, line2, f, colHintList)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
