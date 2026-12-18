package ui

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

func buildFilter(pairs [][2]string) []uint16 {
	var buf []uint16
	for _, p := range pairs {
		fields := strings.Fields(p[1])
		desc := strings.TrimSpace(p[0])
		// Show extensions in the dropdown, matching the Python version's notation.
		if len(fields) > 0 && !strings.Contains(desc, "(") {
			desc += " (" + strings.Join(fields, " ") + ")"
		}
		buf = append(buf, u16s(desc)...)
		// Win32 filter patterns themselves must be semicolon-separated.
		buf = append(buf, u16s(strings.Join(fields, ";"))...)
	}
	return append(buf, 0)
}

var lastOpenDir, lastSaveDir string

func openFileDialog(owner uintptr, title, initialDir string, pairs [][2]string) string {
	filter := buildFilter(pairs)
	file := make([]uint16, 4096)
	titleP := u16p(title)
	dirP := u16p(initialDir)
	ofn := OPENFILENAMEW{
		HwndOwner:   owner,
		Filter:      &filter[0],
		FilterIndex: 1,
		File:        &file[0],
		MaxFile:     uint32(len(file)),
		InitialDir:  dirP,
		Title:       titleP,
		Flags:       OFN_EXPLORER | OFN_FILEMUSTEXIST | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR | OFN_HIDEREADONLY,
	}
	ofn.StructSize = uint32(unsafe.Sizeof(ofn))
	r, _, _ := pGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	runtime.KeepAlive(filter)
	runtime.KeepAlive(file)
	runtime.KeepAlive(titleP)
	runtime.KeepAlive(dirP)
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(file)
}

func saveFileDialog(owner uintptr, title, initialDir, initialFile, defExt string, pairs [][2]string) string {
	filter := buildFilter(pairs)
	file := make([]uint16, 4096)
	for i, v := range u16s(initialFile) {
		if i < len(file)-1 {
			file[i] = v
		}
	}
	titleP := u16p(title)
	dirP := u16p(initialDir)
	extP := u16p(defExt)
	ofn := OPENFILENAMEW{
		HwndOwner:   owner,
		Filter:      &filter[0],
		FilterIndex: 1,
		File:        &file[0],
		MaxFile:     uint32(len(file)),
		InitialDir:  dirP,
		Title:       titleP,
		Flags:       OFN_EXPLORER | OFN_OVERWRITEPROMPT | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR | OFN_HIDEREADONLY,
		DefExt:      extP,
	}
	ofn.StructSize = uint32(unsafe.Sizeof(ofn))
	r, _, _ := pGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	runtime.KeepAlive(filter)
	runtime.KeepAlive(file)
	runtime.KeepAlive(titleP)
	runtime.KeepAlive(dirP)
	runtime.KeepAlive(extP)
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(file)
}

var custColors [16]uint32

// chooseColor shows the Windows color picker and returns "#rrggbb".
func chooseColor(owner uintptr, initialHex string) (string, bool) {
	c := hexCol(initialHex)
	cref := uint32(c.r) | uint32(c.g)<<8 | uint32(c.b)<<16
	cc := CHOOSECOLORW{
		HwndOwner:    owner,
		RGBResult:    cref,
		LpCustColors: &custColors[0],
		Flags:        CC_RGBINIT | CC_FULLOPEN | CC_ANYCOLOR,
	}
	cc.StructSize = uint32(unsafe.Sizeof(cc))
	r, _, _ := pChooseColorW.Call(uintptr(unsafe.Pointer(&cc)))
	runtime.KeepAlive(&custColors)
	if r == 0 {
		return "", false
	}
	v := cc.RGBResult
	return fmt.Sprintf("#%02x%02x%02x", v&0xff, (v>>8)&0xff, (v>>16)&0xff), true
}

func openURL(url string) {
	if len(url) >= 4 && (url[:4] == "www." || url[:4] == "WWW.") {
		url = "http://" + url
	}
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16p("open"))), uintptr(unsafe.Pointer(u16p(url))), 0, 0, SW_SHOW)
}
