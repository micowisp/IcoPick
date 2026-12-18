package engine

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"sort"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// NewRGBA returns a fully transparent NRGBA canvas.
func NewRGBA(w, h int) *image.NRGBA {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return image.NewNRGBA(image.Rect(0, 0, w, h))
}

func CloneNRGBA(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	copy(dst.Pix, src.Pix)
	return dst
}

func ToNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
	return dst
}

// ResizeNRGBA scales src to (w, h) with a high quality kernel.
func ResizeNRGBA(src *image.NRGBA, w, h int) *image.NRGBA {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if src.Bounds().Dx() == w && src.Bounds().Dy() == h {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	return dst
}

// PasteOver draws src over dst at (dx, dy) with straight-alpha blending.
func PasteOver(dst *image.NRGBA, src *image.NRGBA, dx, dy int) {
	if src == nil {
		return
	}
	dw, dh := dst.Bounds().Dx(), dst.Bounds().Dy()
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	for y := 0; y < sh; y++ {
		ty := dy + y
		if ty < 0 || ty >= dh {
			continue
		}
		for x := 0; x < sw; x++ {
			tx := dx + x
			if tx < 0 || tx >= dw {
				continue
			}
			si := (y*sw + x) * 4
			sa := src.Pix[si+3]
			if sa == 0 {
				continue
			}
			di := (ty*dw + tx) * 4
			blendPixel(dst.Pix[di:di+4], src.Pix[si], src.Pix[si+1], src.Pix[si+2], sa)
		}
	}
}

// blendPixel composites a straight-alpha source pixel over dst (4 bytes, straight alpha).
func blendPixel(dst []uint8, sr, sg, sb, sa uint8) {
	if sa == 0 {
		return
	}
	if sa == 255 {
		dst[0], dst[1], dst[2], dst[3] = sr, sg, sb, 255
		return
	}
	da := int(dst[3])
	if da == 0 {
		dst[0], dst[1], dst[2], dst[3] = sr, sg, sb, sa
		return
	}
	saI := int(sa)
	inv := 255 - saI
	oa := saI*255 + da*inv // outA * 255
	oa /= 255
	if oa == 0 {
		return
	}
	d := 255 * oa
	dst[0] = uint8((int(sr)*saI*255 + int(dst[0])*da*inv) / d)
	dst[1] = uint8((int(sg)*saI*255 + int(dst[1])*da*inv) / d)
	dst[2] = uint8((int(sb)*saI*255 + int(dst[2])*da*inv) / d)
	dst[3] = uint8(oa)
}

// FillRGBA fills the whole canvas with a solid straight-alpha color.
func FillRGBA(dst *image.NRGBA, r, g, b, a uint8) {
	for i := 0; i < len(dst.Pix); i += 4 {
		dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = r, g, b, a
	}
}

// FillRect fills a rectangle of dst with a solid color.
func FillRect(dst *image.NRGBA, x, y, w, h int, r, g, b, a uint8) {
	W, H := dst.Bounds().Dx(), dst.Bounds().Dy()
	x0, y0 := maxInt(x, 0), maxInt(y, 0)
	x1, y1 := minInt(x+w, W), minInt(y+h, H)
	for yy := y0; yy < y1; yy++ {
		for xx := x0; xx < x1; xx++ {
			i := (yy*W + xx) * 4
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = r, g, b, a
		}
	}
}

// PadSquare centers a non-square image on a transparent square canvas.
func PadSquare(img *image.NRGBA) *image.NRGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w == h {
		return img
	}
	side := maxInt(w, h)
	canvas := NewRGBA(side, side)
	PasteOver(canvas, img, (side-w)/2, (side-h)/2)
	return canvas
}

// FitWithin scales img so its longer side equals side (keeping aspect).
func FitWithin(img *image.NRGBA, side int) *image.NRGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	var nw, nh int
	if w >= h {
		nw = side
		nh = maxInt(1, int(math.Round(float64(h)*float64(side)/float64(w))))
	} else {
		nh = side
		nw = maxInt(1, int(math.Round(float64(w)*float64(side)/float64(h))))
	}
	if nw == w && nh == h {
		return img
	}
	return ResizeNRGBA(img, nw, nh)
}

// RoundCorners applies rounded corners with radius = min(w,h)*percent/100.
func RoundCorners(img *image.NRGBA, percent float64) *image.NRGBA {
	if percent <= 0 {
		return img
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	r := float64(minInt(w, h)) * percent / 100.0
	if r < 0.5 {
		return img
	}
	ss := 4
	cw, ch := w*ss, h*ss
	// supersampled mask, then box-downsample to (w,h)
	mw, mh := cw, ch
	maskHi := make([]uint8, mw*mh)
	rr := r * float64(ss)
	halfW, halfH := float64(cw)/2.0, float64(ch)/2.0
	cx, cy := halfW-0.5, halfH-0.5
	for y := 0; y < ch; y++ {
		fy := math.Abs(float64(y) - cy)
		dy := fy - (halfH - 1 - rr)
		if dy < 0 {
			dy = 0
		}
		row := y * mw
		for x := 0; x < cw; x++ {
			fx := math.Abs(float64(x) - cx)
			dx := fx - (halfW - 1 - rr)
			if dx < 0 {
				dx = 0
			}
			if dx*dx+dy*dy <= rr*rr || dx == 0 && dy == 0 {
				maskHi[row+x] = 255
			}
		}
	}
	out := CloneNRGBA(img)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sum int
			for sy := 0; sy < ss; sy++ {
				base := (y*ss + sy) * mw
				for sx := 0; sx < ss; sx++ {
					sum += int(maskHi[base+x*ss+sx])
				}
			}
			m := uint8(sum / (ss * ss))
			i := (y*w + x) * 4
			out.Pix[i+3] = uint8(int(out.Pix[i+3]) * int(m) / 255)
		}
	}
	return out
}

// CompositeImage puts fg over a background image centered on a square canvas.
func CompositeImage(fg, bg *image.NRGBA) *image.NRGBA {
	side := maxInt(fg.Bounds().Dx(), fg.Bounds().Dy())
	canvas := NewRGBA(side, side)
	if bg != nil {
		bw, bh := bg.Bounds().Dx(), bg.Bounds().Dy()
		if bw > 0 && bh > 0 {
			bg2 := bg
			scale := float64(side) / float64(maxInt(bw, bh))
			if scale != 1 {
				bg2 = ResizeNRGBA(bg, maxInt(1, int(float64(bw)*scale)), maxInt(1, int(float64(bh)*scale)))
			}
			PasteOver(canvas, bg2, (side-bg2.Bounds().Dx())/2, (side-bg2.Bounds().Dy())/2)
		}
	}
	PasteOver(canvas, fg, (side-fg.Bounds().Dx())/2, (side-fg.Bounds().Dy())/2)
	return canvas
}

// CompositeColor puts fg over a solid background color on a square canvas.
func CompositeColor(fg *image.NRGBA, bg color.NRGBA) *image.NRGBA {
	side := maxInt(fg.Bounds().Dx(), fg.Bounds().Dy())
	canvas := NewRGBA(side, side)
	FillRGBA(canvas, bg.R, bg.G, bg.B, bg.A)
	PasteOver(canvas, fg, (side-fg.Bounds().Dx())/2, (side-fg.Bounds().Dy())/2)
	return canvas
}

// AlphaBBox returns the bounding box of non-transparent pixels.
func AlphaBBox(img *image.NRGBA) (image.Rectangle, bool) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	minX, minY, maxX, maxY := w, h, -1, -1
	for y := 0; y < h; y++ {
		row := y * w * 4
		for x := 0; x < w; x++ {
			if img.Pix[row+x*4+3] != 0 {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX < minX || maxY < minY {
		return image.Rectangle{}, false
	}
	return image.Rect(minX, minY, maxX+1, maxY+1), true
}

// CropToContent trims adaptive-icon padding based on the foreground's visible bounds.
func CropToContent(canvas, fg *image.NRGBA, padRatio float64) *image.NRGBA {
	box, ok := AlphaBBox(fg)
	if !ok {
		return canvas
	}
	w, h := canvas.Bounds().Dx(), canvas.Bounds().Dy()
	bw := box.Dx()
	bh := box.Dy()
	if bw <= 0 || bh <= 0 {
		return canvas
	}
	side := int(math.Round(float64(maxInt(bw, bh)) * (1 + padRatio*2)))
	side = maxInt(1, minInt(side, minInt(w, h)))
	cx := float64(box.Min.X+box.Max.X) / 2.0
	cy := float64(box.Min.Y+box.Max.Y) / 2.0
	left := int(math.Round(cx - float64(side)/2.0))
	top := int(math.Round(cy - float64(side)/2.0))
	left = maxInt(0, minInt(left, w-side))
	top = maxInt(0, minInt(top, h-side))
	if float64(side) >= float64(minInt(w, h))*0.95 {
		return canvas
	}
	dst := NewRGBA(side, side)
	for y := 0; y < side; y++ {
		copy(dst.Pix[y*side*4:(y+1)*side*4], canvas.Pix[((top+y)*w+left)*4:((top+y)*w+left+side)*4])
	}
	return dst
}

// ---------------------------------------------------------------------------
// Decoding
// ---------------------------------------------------------------------------

// DecodeImage decodes PNG / JPEG / WebP / BMP / TIFF bytes (plus Apple CgBI PNG).
// Returns nil when the data cannot be decoded.
func DecodeImage(data []byte) *image.NRGBA {
	if len(data) == 0 {
		return nil
	}
	if img, _, err := image.Decode(bytes.NewReader(data)); err == nil {
		return ToNRGBA(img)
	}
	if img := decodeCgbiPNG(data); img != nil {
		return img
	}
	return nil
}

// DecodeImageFile decodes an image file (applies EXIF orientation for JPEG).
func DecodeImageFile(data []byte) *image.NRGBA {
	img := DecodeImage(data)
	if img == nil {
		return nil
	}
	orient := exifOrientation(data)
	if orient > 1 {
		img = applyOrientation(img, orient)
	}
	return img
}

// DecodeImageSize returns the pixel dimensions without full decoding when possible.
func DecodeImageSize(data []byte) (int, int, bool) {
	if len(data) == 0 {
		return 0, 0, false
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		return cfg.Width, cfg.Height, true
	}
	if img := decodeCgbiPNG(data); img != nil {
		return img.Bounds().Dx(), img.Bounds().Dy(), true
	}
	return 0, 0, false
}

func EncodePNG(img *image.NRGBA) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// ---------------------------------------------------------------------------
// Apple CgBI PNG
// ---------------------------------------------------------------------------

func paeth(a, b, c int) int {
	p := a + b - c
	pa, pb, pc := absInt(p-a), absInt(p-b), absInt(p-c)
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func decodeCgbiPNG(data []byte) *image.NRGBA {
	defer func() { _ = recover() }()
	if len(data) < 8 || !bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return nil
	}
	head := data
	if len(head) > 64 {
		head = head[:64]
	}
	if !bytes.Contains(head, []byte("CgBI")) {
		return nil
	}
	pos := 8
	width, height, bitDepth, colorType := 0, 0, 0, 0
	var idat []byte
	for pos+8 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		ctype := string(data[pos+4 : pos+8])
		end := pos + 8 + length
		if end > len(data) || length < 0 {
			break
		}
		body := data[pos+8 : end]
		pos = end + 4
		switch ctype {
		case "IHDR":
			if len(body) >= 10 {
				width = int(binary.BigEndian.Uint32(body[0:4]))
				height = int(binary.BigEndian.Uint32(body[4:8]))
				bitDepth = int(body[8])
				colorType = int(body[9])
			}
		case "IDAT":
			idat = append(idat, body...)
		case "IEND":
			pos = len(data)
		}
	}
	if width <= 0 || height <= 0 || bitDepth != 8 || (colorType != 2 && colorType != 6) {
		return nil
	}
	bpp := 4
	if colorType == 2 {
		bpp = 3
	}
	raw, err := zlibDecompress(idat)
	if err != nil || raw == nil {
		return nil
	}
	stride := width * bpp
	if len(raw) < height*(stride+1) {
		return nil
	}
	out := make([]byte, height*stride)
	prev := make([]byte, stride)
	for y := 0; y < height; y++ {
		p := y * (stride + 1)
		filt := raw[p]
		line := make([]byte, stride)
		copy(line, raw[p+1:p+1+stride])
		switch filt {
		case 1:
			for i := bpp; i < stride; i++ {
				line[i] += line[i-bpp]
			}
		case 2:
			for i := 0; i < stride; i++ {
				line[i] += prev[i]
			}
		case 3:
			for i := 0; i < stride; i++ {
				a := 0
				if i >= bpp {
					a = int(line[i-bpp])
				}
				line[i] += uint8((a + int(prev[i])) >> 1)
			}
		case 4:
			for i := 0; i < stride; i++ {
				a, c := 0, 0
				if i >= bpp {
					a = int(line[i-bpp])
					c = int(prev[i-bpp])
				}
				line[i] += uint8(paeth(a, int(prev[i]), c))
			}
		}
		copy(out[y*stride:(y+1)*stride], line)
		prev = line
	}
	img := NewRGBA(width, height)
	if bpp == 4 {
		unpremultiply := width*height <= 512*512
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				si := y*stride + x*4
				di := (y*width + x) * 4
				b, g, r, a := out[si], out[si+1], out[si+2], out[si+3]
				if unpremultiply && a > 0 && a < 255 {
					r = uint8(minInt(255, int(r)*255/int(a)))
					g = uint8(minInt(255, int(g)*255/int(a)))
					b = uint8(minInt(255, int(b)*255/int(a)))
				}
				img.Pix[di], img.Pix[di+1], img.Pix[di+2], img.Pix[di+3] = r, g, b, a
			}
		}
	} else {
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				si := y*stride + x*3
				di := (y*width + x) * 4
				img.Pix[di], img.Pix[di+1], img.Pix[di+2], img.Pix[di+3] = out[si+2], out[si+1], out[si], 255
			}
		}
	}
	return img
}

// ---------------------------------------------------------------------------
// EXIF orientation (JPEG)
// ---------------------------------------------------------------------------

func exifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			break
		}
		marker := data[pos+1]
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			pos += 2
			continue
		}
		if marker == 0xDA || marker == 0xD9 {
			break
		}
		if pos+4 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if segLen < 2 || pos+2+segLen > len(data) {
			break
		}
		seg := data[pos+4 : pos+2+segLen]
		if marker == 0xE1 && len(seg) > 14 && bytes.Equal(seg[:6], []byte("Exif\x00\x00")) {
			if o := tiffOrientation(seg[6:]); o > 0 {
				return o
			}
		}
		pos += 2 + segLen
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 0
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	if bo.Uint16(t[2:4]) != 42 {
		return 0
	}
	ifd := int(bo.Uint32(t[4:8]))
	if ifd < 0 || ifd+2 > len(t) {
		return 0
	}
	n := int(bo.Uint16(t[ifd : ifd+2]))
	for i := 0; i < n; i++ {
		off := ifd + 2 + i*12
		if off+12 > len(t) {
			break
		}
		tag := bo.Uint16(t[off : off+2])
		if tag == 0x0112 {
			typ := bo.Uint16(t[off+2 : off+4])
			if typ == 3 {
				return int(bo.Uint16(t[off+8 : off+10]))
			}
		}
	}
	return 1
}

func applyOrientation(src *image.NRGBA, orient int) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if orient < 2 || orient > 8 {
		return src
	}
	nw, nh := w, h
	if orient >= 5 {
		nw, nh = h, w
	}
	dst := NewRGBA(nw, nh)
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			var sx, sy int
			switch orient {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = h-1-y, w-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			si := (sy*w + sx) * 4
			di := (y*nw + x) * 4
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

// ---------------------------------------------------------------------------
// Polygon fill helpers (used by VectorDrawable / SVG rasterizers)
// ---------------------------------------------------------------------------

type point struct{ x, y float64 }
type polygon []point

// scanlineFill calls fn for every pixel whose center is inside poly.
func scanlineFill(poly polygon, w, h int, fn func(idx int)) {
	n := len(poly)
	if n < 3 {
		return
	}
	minY, maxY := poly[0].y, poly[0].y
	for _, p := range poly[1:] {
		if p.y < minY {
			minY = p.y
		}
		if p.y > maxY {
			maxY = p.y
		}
	}
	y0 := int(math.Floor(minY))
	y1 := int(math.Ceil(maxY))
	if y0 < 0 {
		y0 = 0
	}
	if y1 > h-1 {
		y1 = h - 1
	}
	var xs []float64
	for y := y0; y <= y1; y++ {
		cy := float64(y) + 0.5
		xs = xs[:0]
		for i := 0; i < n; i++ {
			p1 := poly[i]
			p2 := poly[(i+1)%n]
			if (p1.y > cy) != (p2.y > cy) {
				xt := p1.x + (cy-p1.y)*(p2.x-p1.x)/(p2.y-p1.y)
				xs = append(xs, xt)
			}
		}
		if len(xs) < 2 {
			continue
		}
		sort.Float64s(xs)
		for k := 0; k+1 < len(xs); k += 2 {
			xa, xb := xs[k], xs[k+1]
			px := int(math.Ceil(xa - 0.5))
			if px < 0 {
				px = 0
			}
			row := y * w
			for ; float64(px)+0.5 < xb && px < w; px++ {
				fn(row + px)
			}
		}
	}
}

// fillPolyMask rasterizes poly into mask. overwrite=true replaces pixel values,
// otherwise pixels are OR-ed (max).
func fillPolyMask(mask []uint8, w, h int, poly polygon, val uint8, overwrite bool) {
	scanlineFill(poly, w, h, func(idx int) {
		if overwrite {
			mask[idx] = val
		} else if val > mask[idx] {
			mask[idx] = val
		}
	})
}

func pointInPoly(x, y float64, poly polygon) bool {
	inside := false
	n := len(poly)
	for i := 0; i < n; i++ {
		p1 := poly[i]
		p2 := poly[(i+1)%n]
		if (p1.y > y) != (p2.y > y) {
			xt := p1.x + (y-p1.y)*(p2.x-p1.x)/(p2.y-p1.y)
			if xt > x {
				inside = !inside
			}
		}
	}
	return inside
}

// fillMaskDepth fills polygons using nested-depth even-odd semantics:
// outer polygons are filled, enclosed ones are erased, etc.
func fillMaskDepth(w, h int, polys []polygon, alpha uint8) []uint8 {
	mask := make([]uint8, w*h)
	depths := make([]int, len(polys))
	order := make([]int, len(polys))
	for i, poly := range polys {
		order[i] = i
		if len(poly) < 3 {
			continue
		}
		px, py := poly[0].x, poly[0].y
		d := 0
		for j, other := range polys {
			if j != i && len(other) >= 3 && pointInPoly(px, py, other) {
				d++
			}
		}
		depths[i] = d
	}
	sort.SliceStable(order, func(a, b int) bool { return depths[order[a]] < depths[order[b]] })
	for _, i := range order {
		if len(polys[i]) < 3 {
			continue
		}
		val := alpha
		if depths[i]%2 != 0 {
			val = 0
		}
		fillPolyMask(mask, w, h, polys[i], val, true)
	}
	return mask
}

// pasteSolidMask composites a solid color onto canvas through an alpha mask.
func pasteSolidMask(canvas *image.NRGBA, r, g, b uint8, mask []uint8, w, h int, alphaScale float64) {
	cw, ch := canvas.Bounds().Dx(), canvas.Bounds().Dy()
	if w > cw {
		w = cw
	}
	if h > ch {
		h = ch
	}
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			m := mask[row+x]
			if m == 0 {
				continue
			}
			a := int(math.Round(float64(m) * alphaScale))
			if a <= 0 {
				continue
			}
			if a > 255 {
				a = 255
			}
			di := (y*cw + x) * 4
			blendPixel(canvas.Pix[di:di+4], r, g, b, uint8(a))
		}
	}
}

// strokeMask draws polylines of the given width into a union mask.
func strokeMask(w, h int, polys []polygon, width int, closed bool) []uint8 {
	mask := make([]uint8, w*h)
	if width < 1 {
		width = 1
	}
	hw := float64(width) / 2.0
	for _, poly := range polys {
		n := len(poly)
		if n < 2 {
			continue
		}
		segCount := n - 1
		if closed && n >= 3 {
			segCount = n
		}
		for i := 0; i < segCount; i++ {
			a := poly[i]
			b := poly[(i+1)%n]
			dx, dy := b.x-a.x, b.y-a.y
			ln := math.Hypot(dx, dy)
			if ln > 1e-9 {
				nx, ny := -dy/ln*hw, dx/ln*hw
				quad := polygon{{a.x + nx, a.y + ny}, {b.x + nx, b.y + ny}, {b.x - nx, b.y - ny}, {a.x - nx, a.y - ny}}
				fillPolyMask(mask, w, h, quad, 255, false)
			}
			// round joint
			circle := circlePoly(a.x, a.y, hw, 12)
			fillPolyMask(mask, w, h, circle, 255, false)
		}
		last := poly[n-1]
		fillPolyMask(mask, w, h, circlePoly(last.x, last.y, hw, 12), 255, false)
	}
	return mask
}

func circlePoly(cx, cy, r float64, seg int) polygon {
	pts := make(polygon, 0, seg)
	for i := 0; i < seg; i++ {
		a := 2 * math.Pi * float64(i) / float64(seg)
		pts = append(pts, point{cx + r*math.Cos(a), cy + r*math.Sin(a)})
	}
	return pts
}
