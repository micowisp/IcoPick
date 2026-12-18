package ui

import (
	"encoding/binary"
	"image"
	"strings"
	"syscall"
	"unsafe"

	"icopick/internal/engine"
)

const gmemMoveable = 0x0002

func openClipboard() error {
	for i := 0; i < 6; i++ {
		r, _, _ := pOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		pSleep.Call(30)
	}
	return &engine.ExtractError{Msg: "剪贴板被其他程序占用，请稍后再试"}
}

func pngClipboardFormat() uintptr {
	r, _, _ := pRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(u16p("PNG"))))
	return r
}

func setClipboardBytes(fmt uintptr, data []byte) bool {
	h, _, _ := pGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if h == 0 {
		return false
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		pGlobalFree.Call(h)
		return false
	}
	dst := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), len(data))
	copy(dst, data)
	pGlobalUnlock.Call(h)
	if r, _, _ := pSetClipboardData.Call(fmt, h); r == 0 {
		pGlobalFree.Call(h)
		return false
	}
	return true
}

func copyImageToClipboard(img *image.NRGBA) error {
	if img == nil {
		return &engine.ExtractError{Msg: "没有可复制的图片"}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	png := engine.EncodePNG(img)

	pixels := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		srcY := h - 1 - y // bottom-up
		srcRow := (srcY+b.Min.Y-img.Rect.Min.Y)*img.Stride + (b.Min.X-img.Rect.Min.X)*4
		dstRow := y * w * 4
		for x := 0; x < w; x++ {
			s := srcRow + x*4
			d := dstRow + x*4
			pixels[d] = img.Pix[s+2]
			pixels[d+1] = img.Pix[s+1]
			pixels[d+2] = img.Pix[s]
			pixels[d+3] = img.Pix[s+3]
		}
	}

	// BITMAPV5HEADER (124 bytes) + pixels
	dibv5 := make([]byte, 124, 124+len(pixels))
	le := binary.LittleEndian
	le.PutUint32(dibv5[0:], 124)
	le.PutUint32(dibv5[4:], uint32(int32(w)))
	le.PutUint32(dibv5[8:], uint32(int32(h)))
	le.PutUint16(dibv5[12:], 1)
	le.PutUint16(dibv5[14:], 32)
	le.PutUint32(dibv5[16:], 3) // BI_BITFIELDS
	le.PutUint32(dibv5[20:], uint32(w*h*4))
	le.PutUint32(dibv5[40:], 0x00FF0000)
	le.PutUint32(dibv5[44:], 0x0000FF00)
	le.PutUint32(dibv5[48:], 0x000000FF)
	le.PutUint32(dibv5[52:], 0xFF000000)
	le.PutUint32(dibv5[56:], 0x73524742) // LCS_sRGB
	dibv5 = append(dibv5, pixels...)

	// BITMAPINFOHEADER (40 bytes) + pixels
	dib := make([]byte, 40, 40+len(pixels))
	le.PutUint32(dib[0:], 40)
	le.PutUint32(dib[4:], uint32(int32(w)))
	le.PutUint32(dib[8:], uint32(int32(h)))
	le.PutUint16(dib[12:], 1)
	le.PutUint16(dib[14:], 32)
	le.PutUint32(dib[16:], 0)
	le.PutUint32(dib[20:], uint32(w*h*4))
	dib = append(dib, pixels...)

	if err := openClipboard(); err != nil {
		return err
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	if f := pngClipboardFormat(); f != 0 {
		setClipboardBytes(f, png)
	}
	setClipboardBytes(CF_DIBV5, dibv5)
	setClipboardBytes(CF_DIB, dib)
	return nil
}

func copyTextToClipboard(text string) bool {
	if err := openClipboard(); err != nil {
		return false
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	ws := append(syscall.StringToUTF16(text), 0)
	data := make([]byte, len(ws)*2)
	for i, v := range ws {
		binary.LittleEndian.PutUint16(data[i*2:], v)
	}
	return setClipboardBytes(CF_UNICODETEXT, data)
}

func readClipboardText() string {
	r, _, _ := pIsClipboardFormatAvailable.Call(CF_UNICODETEXT)
	if r == 0 {
		return ""
	}
	if err := openClipboard(); err != nil {
		return ""
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboardData.Call(CF_UNICODETEXT)
	if h == 0 {
		return ""
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		return ""
	}
	defer pGlobalUnlock.Call(h)
	var out []uint16
	for i := uintptr(0); ; i++ {
		v := *(*uint16)(unsafe.Pointer(ptr + i*2))
		if v == 0 {
			break
		}
		out = append(out, v)
		if len(out) > 4<<20 {
			break
		}
	}
	return strings.TrimRight(syscall.UTF16ToString(out), "\x00")
}
