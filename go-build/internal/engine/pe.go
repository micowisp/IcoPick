package engine

import (
	"encoding/binary"
	"image"
	"runtime"
	"sort"
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32DLL = syscall.NewLazyDLL("kernel32.dll")
	user32DLL   = syscall.NewLazyDLL("user32.dll")
	gdi32DLL    = syscall.NewLazyDLL("gdi32.dll")

	procLoadLibraryExW       = kernel32DLL.NewProc("LoadLibraryExW")
	procFreeLibrary          = kernel32DLL.NewProc("FreeLibrary")
	procFindResourceW        = kernel32DLL.NewProc("FindResourceW")
	procSizeofResource       = kernel32DLL.NewProc("SizeofResource")
	procLoadResource         = kernel32DLL.NewProc("LoadResource")
	procLockResource         = kernel32DLL.NewProc("LockResource")
	procEnumResourceNamesW   = kernel32DLL.NewProc("EnumResourceNamesW")
	procPrivateExtractIconsW = user32DLL.NewProc("PrivateExtractIconsW")
	procDestroyIcon          = user32DLL.NewProc("DestroyIcon")
	procGetIconInfo          = user32DLL.NewProc("GetIconInfo")
	procGetDC                = user32DLL.NewProc("GetDC")
	procReleaseDC            = user32DLL.NewProc("ReleaseDC")
	procGetObjectW           = gdi32DLL.NewProc("GetObjectW")
	procGetDIBits            = gdi32DLL.NewProc("GetDIBits")
	procDeleteObject         = gdi32DLL.NewProc("DeleteObject")
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
)

func wstringAt(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	var u []uint16
	for i := uintptr(0); i < 32768; i++ {
		c := *(*uint16)(unsafe.Pointer(ptr + i*2))
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return syscall.UTF16ToString(u)
}

// peReadRes reads a resource by integer id or string name.
func peReadRes(hmod uintptr, key any, resType uint32) []byte {
	var nameArg uintptr
	var keep *uint16
	switch k := key.(type) {
	case int:
		nameArg = uintptr(k)
	case string:
		p, err := syscall.UTF16PtrFromString(k)
		if err != nil {
			return nil
		}
		keep = p
		nameArg = uintptr(unsafe.Pointer(p))
	default:
		return nil
	}
	hres, _, _ := procFindResourceW.Call(hmod, nameArg, uintptr(resType))
	runtime.KeepAlive(keep)
	if hres == 0 {
		return nil
	}
	size, _, _ := procSizeofResource.Call(hmod, hres)
	if size == 0 {
		return nil
	}
	hl, _, _ := procLoadResource.Call(hmod, hres)
	if hl == 0 {
		return nil
	}
	ptr, _, _ := procLockResource.Call(hl)
	if ptr == 0 {
		return nil
	}
	out := make([]byte, int(size))
	copy(out, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), int(size)))
	return out
}

func icoMaxSide(data []byte) int {
	if len(data) < 6 {
		return 0
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	best := 0
	off := 6
	for i := 0; i < count; i++ {
		if off+16 > len(data) {
			break
		}
		w := int(data[off])
		h := int(data[off+1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		if w > best {
			best = w
		}
		if h > best {
			best = h
		}
		off += 16
	}
	return best
}

func grpToICO(grp []byte, getIcon func(rid uint16) []byte) []byte {
	if len(grp) < 6 {
		return nil
	}
	itype := binary.LittleEndian.Uint16(grp[2:4])
	count := int(binary.LittleEndian.Uint16(grp[4:6]))
	if itype != 1 || count <= 0 {
		return nil
	}
	type grpEntry struct {
		bW, bH, bColor, bRes byte
		wPlanes, wBits       uint16
		data                 []byte
	}
	var entries []grpEntry
	off := 6
	for i := 0; i < count; i++ {
		if off+14 > len(grp) {
			break
		}
		e := grpEntry{
			bW:      grp[off],
			bH:      grp[off+1],
			bColor:  grp[off+2],
			bRes:    grp[off+3],
			wPlanes: binary.LittleEndian.Uint16(grp[off+4 : off+6]),
			wBits:   binary.LittleEndian.Uint16(grp[off+6 : off+8]),
		}
		nID := binary.LittleEndian.Uint16(grp[off+12 : off+14])
		off += 14
		data := getIcon(nID)
		if len(data) == 0 {
			continue
		}
		e.data = data
		entries = append(entries, e)
	}
	if len(entries) == 0 {
		return nil
	}
	total := 6 + 16*len(entries)
	for _, e := range entries {
		total += len(e.data)
	}
	out := make([]byte, 0, total)
	out = binary.LittleEndian.AppendUint16(out, 0)
	out = binary.LittleEndian.AppendUint16(out, 1)
	out = binary.LittleEndian.AppendUint16(out, uint16(len(entries)))
	offset := 6 + 16*len(entries)
	for _, e := range entries {
		out = append(out, e.bW, e.bH, e.bColor, e.bRes)
		out = binary.LittleEndian.AppendUint16(out, e.wPlanes)
		out = binary.LittleEndian.AppendUint16(out, e.wBits)
		out = binary.LittleEndian.AppendUint32(out, uint32(len(e.data)))
		out = binary.LittleEndian.AppendUint32(out, uint32(offset))
		offset += len(e.data)
	}
	for _, e := range entries {
		out = append(out, e.data...)
	}
	return out
}

type resGroup struct {
	raw   any
	label string
}

var (
	enumResMu      sync.Mutex
	enumResSeq     uintptr
	enumResTargets = map[uintptr]*[]resGroup{}
)

// enumResNamesProc is shared by all imports: syscall.NewCallback slots can never
// be released, so allocating one per EXE import would eventually exhaust them.
func enumResNamesProc(m, t, n, lp uintptr) uintptr {
	if n == 0 {
		return 1
	}
	enumResMu.Lock()
	dst := enumResTargets[lp]
	var g resGroup
	if n <= 0xFFFF {
		g = resGroup{int(n), "#" + itoa(int(n))}
	} else if name := wstringAt(n); name != "" {
		g = resGroup{name, name}
	} else {
		g = resGroup{int(n), "@" + fmtUint(uint64(n))}
	}
	if dst != nil {
		*dst = append(*dst, g)
	}
	enumResMu.Unlock()
	return 1
}

var enumResNamesCb = syscall.NewCallback(enumResNamesProc)

func enumResourceGroups(hmod uintptr) []resGroup {
	groups := make([]resGroup, 0, 8)
	enumResMu.Lock()
	enumResSeq++
	id := enumResSeq
	enumResTargets[id] = &groups
	enumResMu.Unlock()
	procEnumResourceNamesW.Call(hmod, uintptr(rtGroupIcon), enumResNamesCb, id)
	enumResMu.Lock()
	delete(enumResTargets, id)
	enumResMu.Unlock()
	return groups
}

// ExtractPEIcon extracts the icon from an EXE / DLL via its PE icon resources.
func extractPEIcon(path string) (*image.NRGBA, []*image.NRGBA, string, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, nil, "", newErr("该 EXE / DLL 没有图标资源")
	}
	hmod, _, _ := procLoadLibraryExW.Call(uintptr(unsafe.Pointer(p)), 0, 0x00000002|0x00000020)
	runtime.KeepAlive(p)

	var bestImg *image.NRGBA
	var bestFrames []*image.NRGBA
	bestSrc := ""
	if hmod != 0 {
		groups := enumResourceGroups(hmod)

		type ranked struct {
			side  int
			n     int
			data  []byte
			label string
		}
		var list []ranked
		for _, g := range groups {
			grp := peReadRes(hmod, g.raw, rtGroupIcon)
			if len(grp) == 0 {
				continue
			}
			ico := grpToICO(grp, func(rid uint16) []byte {
				return peReadRes(hmod, int(rid), rtIcon)
			})
			if len(ico) == 0 {
				continue
			}
			list = append(list, ranked{icoMaxSide(ico), len(ico), ico, g.label})
		}
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].side != list[j].side {
				return list[i].side > list[j].side
			}
			return list[i].n > list[j].n
		})
		limit := minInt(4, len(list))
		for _, r := range list[:limit] {
			frames, err := DecodeICOFrames(r.data)
			if err != nil || len(frames) == 0 {
				continue
			}
			img := frames[0]
			for _, f := range frames[1:] {
				if area(f) > area(img) {
					img = f
				}
			}
			if bestImg == nil || area(img) > area(bestImg) {
				bestImg = img
				bestFrames = frames
				bestSrc = "PE 图标资源 " + r.label + "（" + itoa(img.Bounds().Dx()) + "×" + itoa(img.Bounds().Dy()) + "）"
			}
			if r.side >= 256 {
				break
			}
		}
		procFreeLibrary.Call(hmod)
	}
	if bestImg == nil {
		img, src := extractHIconFallback(path)
		if img == nil {
			return nil, nil, "", newErr("该 EXE / DLL 没有图标资源")
		}
		return img, []*image.NRGBA{img}, src, nil
	}
	return bestImg, bestFrames, bestSrc, nil
}

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

type gdiBitmap struct {
	bmType       int32
	bmWidth      int32
	bmHeight     int32
	bmWidthBytes int32
	bmPlanes     uint16
	bmBitsPixel  uint16
	bmBits       uintptr
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [3]uint32
}

func hiconToImage(hicon uintptr) *image.NRGBA {
	var ii iconInfo
	ok, _, _ := procGetIconInfo.Call(hicon, uintptr(unsafe.Pointer(&ii)))
	if ok == 0 {
		return nil
	}
	defer func() {
		if ii.hbmColor != 0 {
			procDeleteObject.Call(ii.hbmColor)
		}
		if ii.hbmMask != 0 {
			procDeleteObject.Call(ii.hbmMask)
		}
	}()
	var bm gdiBitmap
	procGetObjectW.Call(ii.hbmColor, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	w, h := int(bm.bmWidth), int(bm.bmHeight)
	if w <= 0 || h <= 0 {
		return nil
	}
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return nil
	}
	bi := bitmapInfo{}
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bitmapInfoHeader{}))
	bi.bmiHeader.biWidth = int32(w)
	bi.bmiHeader.biHeight = -int32(h)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	buf := make([]byte, w*h*4)
	got, _, _ := procGetDIBits.Call(hdc, ii.hbmColor, 0, uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bi)), 0)
	procReleaseDC.Call(0, hdc)
	if got == 0 {
		return nil
	}
	hasAlpha := false
	for i := 3; i < len(buf); i += 4 {
		if buf[i] != 0 {
			hasAlpha = true
			break
		}
	}
	var alpha []byte
	if !hasAlpha {
		row := ((w + 31) / 32) * 4
		hdc2, _, _ := procGetDC.Call(0)
		if hdc2 != 0 {
			bi1 := bitmapInfo{}
			bi1.bmiHeader.biSize = uint32(unsafe.Sizeof(bitmapInfoHeader{}))
			bi1.bmiHeader.biWidth = int32(w)
			bi1.bmiHeader.biHeight = -int32(h)
			bi1.bmiHeader.biPlanes = 1
			bi1.bmiHeader.biBitCount = 1
			mbuf := make([]byte, row*h)
			mok, _, _ := procGetDIBits.Call(hdc2, ii.hbmMask, 0, uintptr(h),
				uintptr(unsafe.Pointer(&mbuf[0])), uintptr(unsafe.Pointer(&bi1)), 0)
			procReleaseDC.Call(0, hdc2)
			if mok != 0 {
				alpha = make([]byte, w*h)
				for y := 0; y < h; y++ {
					base := y * row
					for x := 0; x < w; x++ {
						bit := (mbuf[base+(x>>3)] >> uint(7-(x&7))) & 1
						if bit == 0 {
							alpha[y*w+x] = 255
						}
					}
				}
			}
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			si := (y*w + x) * 4
			di := y*img.Stride + x*4
			a := buf[si+3]
			if alpha != nil {
				a = alpha[y*w+x]
			}
			img.Pix[di] = buf[si+2]
			img.Pix[di+1] = buf[si+1]
			img.Pix[di+2] = buf[si]
			img.Pix[di+3] = a
		}
	}
	return img
}

func extractHIconFallback(path string) (*image.NRGBA, string) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, ""
	}
	for _, size := range []int{256, 128, 96, 64, 48, 32, 16} {
		var hicon uintptr
		count, _, _ := procPrivateExtractIconsW.Call(uintptr(unsafe.Pointer(p)), 0,
			uintptr(size), uintptr(size), uintptr(unsafe.Pointer(&hicon)), 0, 1, 0)
		if count != 0 && hicon != 0 {
			img := hiconToImage(hicon)
			procDestroyIcon.Call(hicon)
			if img != nil {
				return img, "HICON " + itoa(img.Bounds().Dx()) + "×" + itoa(img.Bounds().Dy())
			}
		}
	}
	runtime.KeepAlive(p)
	return nil, ""
}
