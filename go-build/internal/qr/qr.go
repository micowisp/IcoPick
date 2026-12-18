package qr

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"math"
	"regexp"
	"strings"

	"github.com/liyue201/goqr"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	qrcodegen "github.com/skip2/go-qrcode"

	"icopick/internal/engine"
)

const (
	SizeMin       = 50
	SizeMax       = 500
	BorderMin     = 0
	BorderMax     = 20
	BorderDefault = 0

	Placeholder  = "填写文本和超链接"
	PlaceholderF = "#9aa0a8"
)

// ECCKeys / ECCLabels mirror the four error-correction choices in the original UI.
var ECCKeys = []string{"L", "M", "Q", "H"}
var ECCLabels = [][2]string{{"L", "L (7%)"}, {"M", "M (15%)"}, {"Q", "Q (25%)"}, {"H", "H (30%)"}}

// Options controls QR rendering.
type Options struct {
	Target      int
	Border      int
	ECC         string // L / M / Q / H
	Transparent bool
	BG          string // "#rrggbb"
	Logo        *image.NRGBA
}

func eccLevel(ecc string) qrcodegen.RecoveryLevel {
	switch strings.ToUpper(strings.TrimSpace(ecc)) {
	case "L":
		return qrcodegen.Low
	case "Q":
		return qrcodegen.High
	case "H":
		return qrcodegen.Highest
	default:
		return qrcodegen.Medium
	}
}

// Matrix returns the raw module matrix (no quiet zone); true means black.
func Matrix(text, ecc string) ([][]bool, error) {
	q, err := qrcodegen.New(text, eccLevel(ecc))
	if err != nil {
		return nil, err
	}
	q.DisableBorder = true
	m := q.Bitmap()
	out := make([][]bool, len(m))
	for y := range m {
		row := make([]bool, len(m[y]))
		for x, v := range m[y] {
			row[x] = v
		}
		out[y] = row
	}
	return out, nil
}

var bgHexRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func normBG(bg string, transparent bool) (string, color.NRGBA) {
	bg = strings.TrimSpace(bg)
	if bg == "" {
		bg = "#ffffff"
	}
	if !bgHexRe.MatchString(bg) {
		bg = "#ffffff"
	}
	r := hexPair(bg[1:3])
	g := hexPair(bg[3:5])
	b := hexPair(bg[5:7])
	a := uint8(255)
	if transparent {
		a = 0
	}
	return bg, color.NRGBA{R: r, G: g, B: b, A: a}
}

func hexPair(s string) uint8 {
	var v uint16
	for i := 0; i < len(s); i++ {
		v <<= 4
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			v |= uint16(c - '0')
		case c >= 'a' && c <= 'f':
			v |= uint16(c-'a') + 10
		case c >= 'A' && c <= 'F':
			v |= uint16(c-'A') + 10
		}
	}
	return uint8(v)
}

// Geometry clamps target/border and computes the module step.
func Geometry(n, target, border int) (int, int, float64, int) {
	if target < SizeMin {
		target = SizeMin
	}
	if target > SizeMax {
		target = SizeMax
	}
	if border < 0 {
		border = 0
	}
	if maxB := (target - 1) / 2; border > maxB {
		border = maxB
	}
	step := float64(target-border*2) / float64(n)
	return target, border, step, border
}

func edge(pos, step float64, i int) int {
	return int(math.RoundToEven(pos + float64(i)*step))
}

// MakeImage renders the QR code as an RGBA bitmap.
func MakeImage(text string, opt Options) (*image.NRGBA, error) {
	matrix, err := Matrix(text, opt.ECC)
	if err != nil {
		return nil, err
	}
	n := len(matrix)
	target, _, step, off := Geometry(n, opt.Target, opt.Border)
	_, bgc := normBG(opt.BG, opt.Transparent)
	ss := 1
	if step < 1.0 {
		ss = int(1.0/step) + 1
		if ss < 1 {
			ss = 1
		}
		if ss > 8 {
			ss = 8
		}
	}
	side := target * ss
	im := engine.NewRGBA(side, side)
	engine.FillRGBA(im, bgc.R, bgc.G, bgc.B, bgc.A)
	offS := float64(off * ss)
	stepS := step * float64(ss)
	for y, row := range matrix {
		y0 := edge(offS, stepS, y)
		y1 := edge(offS, stepS, y+1) - 1
		if y1 < y0 {
			y1 = y0
		}
		x := 0
		for x < n {
			if row[x] {
				x2 := x
				for x2 < n && row[x2] {
					x2++
				}
				x0 := edge(offS, stepS, x)
				xe := edge(offS, stepS, x2) - 1
				if xe < x0 {
					xe = x0
				}
				engine.FillRect(im, x0, y0, xe-x0+1, y1-y0+1, 0, 0, 0, 255)
				x = x2
			} else {
				x++
			}
		}
	}
	if ss > 1 {
		im = engine.ResizeNRGBA(im, target, target)
	}
	if opt.Logo != nil {
		im = ApplyLogo(im, opt.Logo)
	}
	return im, nil
}

// ApplyLogo draws a white rounded pad plus the logo at the QR center.
func ApplyLogo(im *image.NRGBA, logo *image.NRGBA) *image.NRGBA {
	side := im.Bounds().Dx()
	ls := int(float64(side) * 0.18)
	if ls < 16 {
		ls = 16
	}
	lg := engine.CloneNRGBA(logo)
	lw, lh := lg.Bounds().Dx(), lg.Bounds().Dy()
	if maxInt(lw, lh) > ls {
		scale := float64(ls) / float64(maxInt(lw, lh))
		nw := int(float64(lw) * scale)
		nh := int(float64(lh) * scale)
		if nw < 1 {
			nw = 1
		}
		if nh < 1 {
			nh = 1
		}
		lg = engine.ResizeNRGBA(lg, nw, nh)
		lw, lh = nw, nh
	}
	pad := int(float64(side) * 0.045)
	if pad < 6 {
		pad = 6
	}
	cx, cy := side/2, side/2
	x0, y0 := cx-lw/2, cy-lh/2
	radius := float64(pad)
	if radius < 4 {
		radius = 4
	}
	overlay := engine.NewRGBA(side, side)
	drawRoundedRect(overlay, float64(x0-pad), float64(y0-pad), float64(x0+lw+pad)+1, float64(y0+lh+pad)+1, radius, 255, 255, 255, 255)
	engine.PasteOver(im, overlay, 0, 0)
	engine.PasteOver(im, lg, x0, y0)
	return im
}

func drawRoundedRect(dst *image.NRGBA, x0, y0, x1, y1, radius float64, r, g, b, a uint8) {
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	ix0, iy0 := maxInt(int(math.Floor(x0)), 0), maxInt(int(math.Floor(y0)), 0)
	ix1, iy1 := minInt(int(math.Ceil(x1)), w), minInt(int(math.Ceil(y1)), h)
	inside := func(px, py float64) bool {
		if px < x0 || px > x1 || py < y0 || py > y1 {
			return false
		}
		cx := math.Max(x0+radius, math.Min(px, x1-radius))
		cy := math.Max(y0+radius, math.Min(py, y1-radius))
		dx, dy := px-cx, py-cy
		return dx*dx+dy*dy <= radius*radius
	}
	const ss = 4
	for y := iy0; y < iy1; y++ {
		for x := ix0; x < ix1; x++ {
			cnt := 0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					px := float64(x) + (float64(sx)+0.5)/ss
					py := float64(y) + (float64(sy)+0.5)/ss
					if inside(px, py) {
						cnt++
					}
				}
			}
			if cnt == 0 {
				continue
			}
			aa := float64(a) * float64(cnt) / float64(ss*ss)
			di := y*dst.Stride + x*4
			sr := uint8(r)
			sg := uint8(g)
			sb := uint8(b)
			sa := uint8(math.Round(aa))
			if sa >= 255 {
				dst.Pix[di], dst.Pix[di+1], dst.Pix[di+2], dst.Pix[di+3] = sr, sg, sb, 255
			} else if sa > 0 {
				// straight-alpha over onto dst
				da := dst.Pix[di+3]
				fa := float64(sa) / 255
				outA := fa + float64(da)/255*(1-fa)
				if outA <= 0 {
					continue
				}
				mix := func(sc, dc uint8) uint8 {
					v := (float64(sc)*fa + float64(dc)*float64(da)/255*(1-fa)) / outA
					return uint8(math.Round(v))
				}
				dst.Pix[di] = mix(sr, dst.Pix[di])
				dst.Pix[di+1] = mix(sg, dst.Pix[di+1])
				dst.Pix[di+2] = mix(sb, dst.Pix[di+2])
				dst.Pix[di+3] = uint8(math.Round(outA * 255))
			}
		}
	}
}

// MakeSVG builds the vector export with the same geometry as MakeImage.
func MakeSVG(text string, opt Options, logoPNG []byte) (string, error) {
	matrix, err := Matrix(text, opt.ECC)
	if err != nil {
		return "", err
	}
	n := len(matrix)
	target, _, step, off := Geometry(n, opt.Target, opt.Border)
	bgHex, _ := normBG(opt.BG, opt.Transparent)
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="%d" height="%d" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, target, target, target, target)
	if !opt.Transparent {
		fmt.Fprintf(&sb, `<rect width="%d" height="%d" fill="%s"/>`, target, target, bgHex)
	}
	for y, row := range matrix {
		x := 0
		for x < n {
			if row[x] {
				x2 := x
				for x2 < n && row[x2] {
					x2++
				}
				fmt.Fprintf(&sb, `<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" fill="#000000"/>`,
					float64(off)+float64(x)*step, float64(off)+float64(y)*step, float64(x2-x)*step, step)
				x = x2
			} else {
				x++
			}
		}
	}
	if len(logoPNG) > 0 {
		b64 := base64.StdEncoding.EncodeToString(logoPNG)
		ls, pad, c := float64(target)*0.18, float64(target)*0.045, float64(target)/2.0
		fmt.Fprintf(&sb, `<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" rx="%.3f" fill="#ffffff"/>`,
			c-ls/2-pad, c-ls/2-pad, ls+pad*2, ls+pad*2, pad)
		fmt.Fprintf(&sb, `<image x="%.3f" y="%.3f" width="%.3f" height="%.3f" xlink:href="data:image/png;base64,%s"/>`,
			c-ls/2, c-ls/2, ls, ls, b64)
	}
	sb.WriteString(`</svg>`)
	return sb.String(), nil
}

// Detected is one decoded barcode.
type Detected struct {
	Text   string
	Format string
}

// Decode finds QR codes in img (any image type).
// flattenOnWhite composites img over a white background with a quiet zone,
// so transparent backgrounds or border=0 codes stay readable for the decoder.
func flattenOnWhite(img image.Image) *image.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	pad := w / 8
	if pad < 8 {
		pad = 8
	}
	out := image.NewNRGBA(image.Rect(0, 0, w+2*pad, h+2*pad))
	for i := 0; i < len(out.Pix); i += 4 {
		out.Pix[i] = 255
		out.Pix[i+1] = 255
		out.Pix[i+2] = 255
		out.Pix[i+3] = 255
	}
	switch src := img.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			srow := src.PixOffset(b.Min.X, b.Min.Y+y)
			drow := (y+pad)*out.Stride + pad*4
			for x := 0; x < w; x++ {
				s, d := srow+x*4, drow+x*4
				a := uint32(src.Pix[s+3])
				ia := 255 - a
				out.Pix[d] = uint8((uint32(src.Pix[s])*a + 255*ia + 127) / 255)
				out.Pix[d+1] = uint8((uint32(src.Pix[s+1])*a + 255*ia + 127) / 255)
				out.Pix[d+2] = uint8((uint32(src.Pix[s+2])*a + 255*ia + 127) / 255)
			}
		}
		return out
	case *image.RGBA:
		for y := 0; y < h; y++ {
			srow := src.PixOffset(b.Min.X, b.Min.Y+y)
			drow := (y+pad)*out.Stride + pad*4
			for x := 0; x < w; x++ {
				s, d := srow+x*4, drow+x*4
				ia := uint32(255 - src.Pix[s+3])
				out.Pix[d] = uint8(minInt(255, int(src.Pix[s])+int(ia)))
				out.Pix[d+1] = uint8(minInt(255, int(src.Pix[s+1])+int(ia)))
				out.Pix[d+2] = uint8(minInt(255, int(src.Pix[s+2])+int(ia)))
			}
		}
		return out
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			inv := 0xffff - a
			o := (y+pad)*out.Stride + (x+pad)*4
			out.Pix[o] = uint8((r + inv) >> 8)
			out.Pix[o+1] = uint8((g + inv) >> 8)
			out.Pix[o+2] = uint8((bl + inv) >> 8)
			out.Pix[o+3] = 255
		}
	}
	return out
}

// upscaleNearest enlarges img by an integer factor, keeping module edges crisp.
func upscaleNearest(src *image.NRGBA, f int) *image.NRGBA {
	if f <= 1 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w*f, h*f))
	for y := 0; y < h*f; y++ {
		sy := b.Min.Y + y/f
		srow := (sy-b.Min.Y)*src.Stride + (b.Min.X-src.Rect.Min.X)*4
		drow := y * dst.Stride
		for x := 0; x < w*f; x++ {
			s := srow + (x/f)*4
			d := drow + x*4
			dst.Pix[d] = src.Pix[s]
			dst.Pix[d+1] = src.Pix[s+1]
			dst.Pix[d+2] = src.Pix[s+2]
			dst.Pix[d+3] = src.Pix[s+3]
		}
	}
	return dst
}

// scanVariants returns the base image plus scale variants that help different decoders.
// Large images are tried downscaled first so a normal QR photo decodes quickly.
func scanVariants(base *image.NRGBA) []*image.NRGBA {
	b := base.Bounds()
	w, h := b.Dx(), b.Dy()
	maxSide := maxInt(w, h)
	var out []*image.NRGBA
	if maxSide < 300 {
		f := 2
		if maxSide < 140 {
			f = 3
		}
		return []*image.NRGBA{base, upscaleNearest(base, f)}
	}
	if maxSide > 1400 {
		for _, target := range []int{1000, 1600} {
			if maxSide <= target {
				continue
			}
			scale := float64(target) / float64(maxSide)
			nw, nh := int(float64(w)*scale), int(float64(h)*scale)
			if nw < 1 {
				nw = 1
			}
			if nh < 1 {
				nh = 1
			}
			out = append(out, engine.ResizeNRGBA(base, nw, nh))
		}
		if maxSide > 2400 {
			// Skip the multi-megapixel original: downscaled variants are much faster.
			return out
		}
	}
	return append(out, base)
}

// invertNRGBA swaps black and white so decoders that do not support color
// inversion can still read an inverted QR code.
func invertNRGBA(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		srow := y * src.Stride
		drow := y * dst.Stride
		for x := 0; x < w; x++ {
			s := srow + x*4
			d := drow + x*4
			dst.Pix[d] = 255 - src.Pix[s]
			dst.Pix[d+1] = 255 - src.Pix[s+1]
			dst.Pix[d+2] = 255 - src.Pix[s+2]
			dst.Pix[d+3] = 255
		}
	}
	return dst
}

func Decode(img image.Image) ([]Detected, error) {
	if img == nil {
		return nil, nil
	}
	base := flattenOnWhite(img)
	variants := scanVariants(base)
	seen := map[string]bool{}
	var out []Detected
	add := func(text string) {
		if text == "" || seen[text] {
			return
		}
		seen[text] = true
		out = append(out, Detected{Text: text, Format: "QR Code"})
	}
	// Fast path: goqr finds multiple codes and is cheap on clean images.
	for _, v := range variants {
		codes, err := goqr.Recognize(v)
		if err != nil {
			continue
		}
		for _, c := range codes {
			if len(c.Payload) > 0 {
				add(string(c.Payload))
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	// Fallback: gozxing with TRY_HARDER handles screenshots, JPEG noise and skew.
	reader := qrcode.NewQRCodeReader()
	hints := map[gozxing.DecodeHintType]interface{}{gozxing.DecodeHintType_TRY_HARDER: true}
	tryGZXing := func(vs []*image.NRGBA) bool {
		for _, v := range vs {
			bmp, err := gozxing.NewBinaryBitmapFromImage(v)
			if err != nil {
				continue
			}
			res, err := reader.Decode(bmp, hints)
			if err == nil && res != nil {
				add(res.GetText())
			}
		}
		return len(out) > 0
	}
	if tryGZXing(variants) {
		return out, nil
	}
	if tryGZXing(scanVariants(invertNRGBA(base))) {
		return out, nil
	}
	return out, nil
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
