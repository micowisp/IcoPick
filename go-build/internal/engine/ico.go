package engine

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/binary"
	"image"
	"io"
	"sort"
)

func zlibDecompress(data []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err == nil {
		out, err2 := io.ReadAll(zr)
		_ = zr.Close()
		if err2 == nil {
			return out, nil
		}
	}
	fr := flate.NewReader(bytes.NewReader(data))
	defer fr.Close()
	out, err := io.ReadAll(fr)
	if err != nil && len(out) == 0 {
		return nil, err
	}
	return out, err
}

// EncodeICO encodes img as a single-entry ICO file (PNG for 256px, DIB otherwise).
func EncodeICO(img *image.NRGBA) []byte {
	img = PadSquare(img)
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	var payload []byte
	bpp := 32
	if maxInt(w, h) >= 256 {
		payload = EncodePNG(img)
	} else {
		payload = encodeICODIB(img)
	}
	out := make([]byte, 0, 22+len(payload))
	hdr := make([]byte, 6)
	binary.LittleEndian.PutUint16(hdr[0:], 0)
	binary.LittleEndian.PutUint16(hdr[2:], 1)
	binary.LittleEndian.PutUint16(hdr[4:], 1)
	out = append(out, hdr...)
	entry := make([]byte, 16)
	if w >= 256 {
		entry[0] = 0
	} else {
		entry[0] = uint8(w)
	}
	if h >= 256 {
		entry[1] = 0
	} else {
		entry[1] = uint8(h)
	}
	binary.LittleEndian.PutUint16(entry[4:], 1)
	binary.LittleEndian.PutUint16(entry[6:], uint16(bpp))
	binary.LittleEndian.PutUint32(entry[8:], uint32(len(payload)))
	binary.LittleEndian.PutUint32(entry[12:], 22)
	out = append(out, entry...)
	out = append(out, payload...)
	return out
}

func encodeICODIB(img *image.NRGBA) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	maskRow := ((w + 31) / 32) * 4
	xor := w * h * 4
	and := maskRow * h
	buf := make([]byte, 40+xor+and)
	// BITMAPINFOHEADER
	binary.LittleEndian.PutUint32(buf[0:], 40)
	binary.LittleEndian.PutUint32(buf[4:], uint32(w))
	binary.LittleEndian.PutUint32(buf[8:], uint32(h*2))
	binary.LittleEndian.PutUint16(buf[12:], 1)
	binary.LittleEndian.PutUint16(buf[14:], 32)
	binary.LittleEndian.PutUint32(buf[16:], 0)
	binary.LittleEndian.PutUint32(buf[20:], uint32(xor+and))
	off := 40
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			si := (y*w + x) * 4
			r, g, b, a := img.Pix[si], img.Pix[si+1], img.Pix[si+2], img.Pix[si+3]
			di := off + ((h-1-y)*w+x)*4
			buf[di], buf[di+1], buf[di+2], buf[di+3] = b, g, r, a
		}
	}
	// AND mask (bottom-up), zeroed => opaque. Transparent pixels set bit 1.
	base := off + xor
	for y := h - 1; y >= 0; y-- {
		row := base + (h-1-y)*maskRow
		for x := 0; x < w; x++ {
			if img.Pix[(y*w+x)*4+3] == 0 {
				buf[row+x/8] |= 1 << (7 - uint(x%8))
			}
		}
	}
	return buf
}

// DecodeICOFrames decodes every frame in an ICO/CUR container, largest area first.
func DecodeICOFrames(data []byte) ([]*image.NRGBA, error) {
	if len(data) < 6 {
		return nil, newErr("ICO 解析失败：文件过短")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count <= 0 {
		return nil, newErr("ICO 内没有可用的图像帧")
	}
	type frameRef struct {
		size int
		img  *image.NRGBA
	}
	var frames []frameRef
	for i := 0; i < count; i++ {
		off := 6 + i*16
		if off+16 > len(data) {
			break
		}
		bytesInRes := int(binary.LittleEndian.Uint32(data[off+8 : off+12]))
		imgOff := int(binary.LittleEndian.Uint32(data[off+12 : off+16]))
		if imgOff < 0 || bytesInRes <= 0 || imgOff+bytesInRes > len(data) {
			continue
		}
		payload := data[imgOff : imgOff+bytesInRes]
		var img *image.NRGBA
		if len(payload) >= 8 && bytes.Equal(payload[:8], []byte("\x89PNG\r\n\x1a\n")) {
			img = DecodeImage(payload)
		} else {
			img = decodeICODIB(payload)
		}
		if img == nil {
			continue
		}
		frames = append(frames, frameRef{size: img.Bounds().Dx() * img.Bounds().Dy(), img: img})
	}
	if len(frames) == 0 {
		return nil, newErr("ICO 内没有可用的图像帧")
	}
	sort.SliceStable(frames, func(a, b int) bool { return frames[a].size > frames[b].size })
	out := make([]*image.NRGBA, len(frames))
	for i, f := range frames {
		out[i] = f.img
	}
	return out, nil
}

func decodeICODIB(d []byte) *image.NRGBA {
	if len(d) < 40 {
		return nil
	}
	hdrSize := int(binary.LittleEndian.Uint32(d[0:4]))
	w := int(int32(binary.LittleEndian.Uint32(d[4:8])))
	h2 := int(int32(binary.LittleEndian.Uint32(d[8:12])))
	bits := int(binary.LittleEndian.Uint16(d[14:16]))
	compression := binary.LittleEndian.Uint32(d[16:20])
	clrUsed := int(binary.LittleEndian.Uint32(d[32:36]))
	if w <= 0 || w > 4096 {
		return nil
	}
	h := h2 / 2
	if h < 0 {
		h = -h
	}
	if h <= 0 || h > 4096 {
		return nil
	}
	if compression != 0 && compression != 3 {
		return nil
	}
	if bits != 1 && bits != 4 && bits != 8 && bits != 24 && bits != 32 {
		return nil
	}
	if hdrSize < 40 {
		hdrSize = 40
	}
	palCount := 0
	if bits <= 8 {
		palCount = clrUsed
		if palCount == 0 {
			palCount = 1 << bits
		}
	}
	pos := hdrSize
	if pos+palCount*4 > len(d) {
		return nil
	}
	pal := make([][4]uint8, palCount)
	for i := 0; i < palCount; i++ {
		pal[i] = [4]uint8{d[pos+i*4+2], d[pos+i*4+1], d[pos+i*4], 255}
	}
	pos += palCount * 4
	stride := ((w*bits + 31) / 32) * 4
	if pos+stride*h > len(d) {
		return nil
	}
	img := NewRGBA(w, h)
	anyAlpha := false
	for row := 0; row < h; row++ {
		srcY := h - 1 - row
		line := d[pos+row*stride : pos+(row+1)*stride]
		for x := 0; x < w; x++ {
			di := (srcY*w + x) * 4
			switch bits {
			case 32:
				si := x * 4
				img.Pix[di], img.Pix[di+1], img.Pix[di+2], img.Pix[di+3] = line[si+2], line[si+1], line[si], line[si+3]
				if line[si+3] != 0 {
					anyAlpha = true
				}
			case 24:
				si := x * 3
				img.Pix[di], img.Pix[di+1], img.Pix[di+2], img.Pix[di+3] = line[si+2], line[si+1], line[si], 255
			case 8:
				idx := int(line[x])
				if idx < len(pal) {
					img.Pix[di], img.Pix[di+1], img.Pix[di+2], img.Pix[di+3] = pal[idx][0], pal[idx][1], pal[idx][2], 255
				}
			case 4:
				b := line[x/2]
				idx := int(b >> 4)
				if x%2 == 1 {
					idx = int(b & 0x0F)
				}
				if idx < len(pal) {
					img.Pix[di], img.Pix[di+1], img.Pix[di+2], img.Pix[di+3] = pal[idx][0], pal[idx][1], pal[idx][2], 255
				}
			case 1:
				bit := (line[x/8] >> (7 - uint(x%8))) & 1
				if int(bit) < len(pal) {
					img.Pix[di], img.Pix[di+1], img.Pix[di+2], img.Pix[di+3] = pal[bit][0], pal[bit][1], pal[bit][2], 255
				}
			}
		}
	}
	// AND mask
	maskPos := pos + stride*h
	maskRow := ((w + 31) / 32) * 4
	useMask := bits != 32 || !anyAlpha
	if useMask && maskPos+maskRow*h <= len(d) {
		for row := 0; row < h; row++ {
			srcY := h - 1 - row
			line := d[maskPos+row*maskRow : maskPos+(row+1)*maskRow]
			for x := 0; x < w; x++ {
				transparent := (line[x/8]>>(7-uint(x%8)))&1 == 1
				di := (srcY*w + x) * 4
				if bits == 32 {
					if transparent {
						img.Pix[di], img.Pix[di+1], img.Pix[di+2], img.Pix[di+3] = 0, 0, 0, 0
					} else {
						img.Pix[di+3] = 255
					}
				} else if transparent {
					img.Pix[di], img.Pix[di+1], img.Pix[di+2], img.Pix[di+3] = 0, 0, 0, 0
				}
			}
		}
	}
	return img
}

// ExtractICO returns the largest frame plus all frames as variants.
func ExtractICO(path string) (*image.NRGBA, []*image.NRGBA, string, error) {
	data, err := readFileLimited(path, 64<<20)
	if err != nil {
		return nil, nil, "", newErr("ICO 解析失败：%v", err)
	}
	frames, err := DecodeICOFrames(data)
	if err != nil {
		return nil, nil, "", err
	}
	main := frames[0]
	for _, f := range frames[1:] {
		if f.Bounds().Dx()*f.Bounds().Dy() > main.Bounds().Dx()*main.Bounds().Dy() {
			main = f
		}
	}
	return main, frames, "ICO 最大帧 " + itoa(main.Bounds().Dx()) + "×" + itoa(main.Bounds().Dy()), nil
}
