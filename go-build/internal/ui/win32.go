package ui

import (
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	winhttp  = syscall.NewLazyDLL("winhttp.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	shcore   = syscall.NewLazyDLL("shcore.dll")
)

var (
	pRegisterClassExW             = user32.NewProc("RegisterClassExW")
	pUnregisterClassW             = user32.NewProc("UnregisterClassW")
	pCreateWindowExW              = user32.NewProc("CreateWindowExW")
	pDestroyWindow                = user32.NewProc("DestroyWindow")
	pDefWindowProcW               = user32.NewProc("DefWindowProcW")
	pShowWindow                   = user32.NewProc("ShowWindow")
	pUpdateWindow                 = user32.NewProc("UpdateWindow")
	pGetMessageW                  = user32.NewProc("GetMessageW")
	pTranslateMessage             = user32.NewProc("TranslateMessage")
	pDispatchMessageW             = user32.NewProc("DispatchMessageW")
	pPostQuitMessage              = user32.NewProc("PostQuitMessage")
	pPostMessageW                 = user32.NewProc("PostMessageW")
	pSendMessageW                 = user32.NewProc("SendMessageW")
	pSetWindowLongPtrW            = user32.NewProc("SetWindowLongPtrW")
	pGetWindowLongPtrW            = user32.NewProc("GetWindowLongPtrW")
	pCallWindowProcW              = user32.NewProc("CallWindowProcW")
	pGetWindowRect                = user32.NewProc("GetWindowRect")
	pMoveWindow                   = user32.NewProc("MoveWindow")
	pSetWindowPos                 = user32.NewProc("SetWindowPos")
	pScreenToClient               = user32.NewProc("ScreenToClient")
	pSetCapture                   = user32.NewProc("SetCapture")
	pReleaseCapture               = user32.NewProc("ReleaseCapture")
	pSetFocus                     = user32.NewProc("SetFocus")
	pGetFocus                     = user32.NewProc("GetFocus")
	pGetModuleHandleW             = kernel32.NewProc("GetModuleHandleW")
	pSetForegroundWindow          = user32.NewProc("SetForegroundWindow")
	pBringWindowToTop             = user32.NewProc("BringWindowToTop")
	pTrackMouseEvent              = user32.NewProc("TrackMouseEvent")
	pInvalidateRect               = user32.NewProc("InvalidateRect")
	pBeginPaint                   = user32.NewProc("BeginPaint")
	pEndPaint                     = user32.NewProc("EndPaint")
	pGetDC                        = user32.NewProc("GetDC")
	pReleaseDC                    = user32.NewProc("ReleaseDC")
	pLoadCursorW                  = user32.NewProc("LoadCursorW")
	pLoadImageW                   = user32.NewProc("LoadImageW")
	pSetTimer                     = user32.NewProc("SetTimer")
	pKillTimer                    = user32.NewProc("KillTimer")
	pMessageBoxW                  = user32.NewProc("MessageBoxW")
	pOpenClipboard                = user32.NewProc("OpenClipboard")
	pCloseClipboard               = user32.NewProc("CloseClipboard")
	pEmptyClipboard               = user32.NewProc("EmptyClipboard")
	pSetClipboardData             = user32.NewProc("SetClipboardData")
	pGetClipboardData             = user32.NewProc("GetClipboardData")
	pIsClipboardFormatAvailable   = user32.NewProc("IsClipboardFormatAvailable")
	pRegisterClipboardFormatW     = user32.NewProc("RegisterClipboardFormatW")
	pDragAcceptFiles              = shell32.NewProc("DragAcceptFiles")
	pDragQueryFileW               = shell32.NewProc("DragQueryFileW")
	pDragFinish                   = shell32.NewProc("DragFinish")
	pGetSystemMetrics             = user32.NewProc("GetSystemMetrics")
	pSystemParametersInfoW        = user32.NewProc("SystemParametersInfoW")
	pIsIconic                     = user32.NewProc("IsIconic")
	pIsWindow                     = user32.NewProc("IsWindow")
	pIsWindowVisible              = user32.NewProc("IsWindowVisible")
	pEnumWindows                  = user32.NewProc("EnumWindows")
	pGetWindowTextLengthW         = user32.NewProc("GetWindowTextLengthW")
	pGetWindowTextW               = user32.NewProc("GetWindowTextW")
	pGetDpiForSystem              = user32.NewProc("GetDpiForSystem")
	pSetProcessDpiAwarenessCtx    = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAware           = user32.NewProc("SetProcessDPIAware")
	pGetKeyState                  = user32.NewProc("GetKeyState")
	pSetLayeredWindowAttributes   = user32.NewProc("SetLayeredWindowAttributes")
	pSetWindowRgn                 = user32.NewProc("SetWindowRgn")
	pGetParent                    = user32.NewProc("GetParent")
	pSetCursor                    = user32.NewProc("SetCursor")
	pGetCursorPos                 = user32.NewProc("GetCursorPos")
	pFillRect                     = user32.NewProc("FillRect")
	pCreateIconFromResourceEx     = user32.NewProc("CreateIconFromResourceEx")
	pCreateWindowExW2             = pCreateWindowExW
	pRegisterClassExW2            = pRegisterClassExW
	pGetWindowThreadProcessId     = user32.NewProc("GetWindowThreadProcessId")
	pGetForegroundWindow          = user32.NewProc("GetForegroundWindow")
	pAttachThreadInput            = user32.NewProc("AttachThreadInput")
	pGetCurrentThreadIdK          = kernel32.NewProc("GetCurrentThreadId")
	pSetProcessDpiAwarenessShc    = shcore.NewProc("SetProcessDpiAwareness")
	pCreateMutexW                 = kernel32.NewProc("CreateMutexW")
	pGlobalAlloc                  = kernel32.NewProc("GlobalAlloc")
	pGlobalLock                   = kernel32.NewProc("GlobalLock")
	pGlobalUnlock                 = kernel32.NewProc("GlobalUnlock")
	pGlobalFree                   = kernel32.NewProc("GlobalFree")
	pGlobalSize                   = kernel32.NewProc("GlobalSize")
	pGetCurrentProcess            = kernel32.NewProc("GetCurrentProcess")
	pSetProcessWorkingSetSize     = kernel32.NewProc("SetProcessWorkingSetSize")
	pSleep                        = kernel32.NewProc("Sleep")
	pGetDC2                       = pGetDC
	pCreateDIBSection             = gdi32.NewProc("CreateDIBSection")
	pCreateCompatibleDC           = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC                     = gdi32.NewProc("DeleteDC")
	pSelectObject                 = gdi32.NewProc("SelectObject")
	pDeleteObject                 = gdi32.NewProc("DeleteObject")
	pBitBlt                       = gdi32.NewProc("BitBlt")
	pCreateFontW                  = gdi32.NewProc("CreateFontW")
	pSetBkMode                    = gdi32.NewProc("SetBkMode")
	pSetTextColor                 = gdi32.NewProc("SetTextColor")
	pSetBkColor                   = gdi32.NewProc("SetBkColor")
	pTextOutW                     = gdi32.NewProc("TextOutW")
	pGetTextExtentPoint32W        = gdi32.NewProc("GetTextExtentPoint32W")
	pGetTextFaceW                 = gdi32.NewProc("GetTextFaceW")
	pGetDeviceCaps                = gdi32.NewProc("GetDeviceCaps")
	pCreateSolidBrush             = gdi32.NewProc("CreateSolidBrush")
	pCreateRoundRectRgn           = gdi32.NewProc("CreateRoundRectRgn")
	pGetOpenFileNameW             = comdlg32.NewProc("GetOpenFileNameW")
	pGetSaveFileNameW             = comdlg32.NewProc("GetSaveFileNameW")
	pChooseColorW                 = comdlg32.NewProc("ChooseColorW")
	pDwmSetWindowAttribute        = dwmapi.NewProc("DwmSetWindowAttribute")
	pDwmExtendFrameIntoClientArea = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
	pShellExecuteW                = shell32.NewProc("ShellExecuteW")
	pWinHttpOpen                  = winhttp.NewProc("WinHttpOpen")
	pWinHttpConnect               = winhttp.NewProc("WinHttpConnect")
	pWinHttpOpenRequest           = winhttp.NewProc("WinHttpOpenRequest")
	pWinHttpSetTimeouts           = winhttp.NewProc("WinHttpSetTimeouts")
	pWinHttpSetOption             = winhttp.NewProc("WinHttpSetOption")
	pWinHttpAddRequestHeaders     = winhttp.NewProc("WinHttpAddRequestHeaders")
	pWinHttpSendRequest           = winhttp.NewProc("WinHttpSendRequest")
	pWinHttpReceiveResponse       = winhttp.NewProc("WinHttpReceiveResponse")
	pWinHttpQueryHeaders          = winhttp.NewProc("WinHttpQueryHeaders")
	pWinHttpQueryDataAvailable    = winhttp.NewProc("WinHttpQueryDataAvailable")
	pWinHttpReadData              = winhttp.NewProc("WinHttpReadData")
	pWinHttpCloseHandle           = winhttp.NewProc("WinHttpCloseHandle")
	pMessageBoxW2                 = pMessageBoxW
)

const (
	WM_DESTROY       = 0x0002
	WM_MOVE          = 0x0003
	WM_SIZE          = 0x0005
	WM_ACTIVATE      = 0x0006
	WM_SETFOCUS      = 0x0007
	WM_KILLFOCUS     = 0x0008
	WM_PAINT         = 0x000F
	WM_CLOSE         = 0x0010
	WM_ERASEBKGND    = 0x0014
	WM_SHOWWINDOW    = 0x0018
	WM_SETCURSOR     = 0x0020
	WM_SETICON       = 0x0080
	WM_KEYDOWN       = 0x0100
	WM_KEYUP         = 0x0101
	WM_CHAR          = 0x0102
	WM_COMMAND       = 0x0111
	WM_TIMER         = 0x0113
	WM_CTLCOLOREDIT  = 0x0133
	WM_MOUSEMOVE     = 0x0200
	WM_LBUTTONDOWN   = 0x0201
	WM_LBUTTONUP     = 0x0202
	WM_LBUTTONDBLCLK = 0x0203
	WM_RBUTTONDOWN   = 0x0204
	WM_RBUTTONUP     = 0x0205
	WM_DROPFILES     = 0x0233
	WM_MOUSELEAVE    = 0x02A3
	WM_APP           = 0x8000

	WS_POPUP        = 0x80000000
	WS_VISIBLE      = 0x10000000
	WS_CHILD        = 0x40000000
	WS_CLIPCHILDREN = 0x02000000
	WS_CLIPSIBLINGS = 0x04000000
	WS_TABSTOP      = 0x00010000

	WS_EX_TOPMOST     = 0x00000008
	WS_EX_TOOLWINDOW  = 0x00000080
	WS_EX_APPWINDOW   = 0x00040000
	WS_EX_LAYERED     = 0x00080000
	WS_EX_ACCEPTFILES = 0x00000010

	SW_HIDE           = 0
	SW_SHOWNOACTIVATE = 4
	SW_SHOW           = 5
	SW_MINIMIZE       = 6
	SW_RESTORE        = 9

	SWP_NOSIZE       = 0x0001
	SWP_NOMOVE       = 0x0002
	SWP_NOZORDER     = 0x0004
	SWP_NOACTIVATE   = 0x0010
	SWP_FRAMECHANGED = 0x0020
	SWP_SHOWWINDOW   = 0x0040

	HWND_TOPMOST   = ^uintptr(0)
	HWND_NOTOPMOST = ^uintptr(1)

	GWLP_WNDPROC  = ^uintptr(3)  // -4
	GWL_STYLE     = ^uintptr(15) // -16
	GWL_EXSTYLE   = ^uintptr(19) // -20
	GWLP_USERDATA = ^uintptr(20) // -21

	VK_RETURN  = 0x0D
	VK_ESCAPE  = 0x1B
	VK_CONTROL = 0x11
	VK_O       = 0x4F
	VK_S       = 0x53
	VK_C       = 0x43

	SM_CXSCREEN        = 0
	SM_CYSCREEN        = 1
	SM_CXICON          = 11
	SM_CYICON          = 12
	SM_CXSMICON        = 49
	SM_CYSMICON        = 50
	SM_XVIRTUALSCREEN  = 76
	SM_YVIRTUALSCREEN  = 77
	SM_CXVIRTUALSCREEN = 78
	SM_CYVIRTUALSCREEN = 79

	ES_MULTILINE   = 0x0004
	ES_AUTOVSCROLL = 0x0040
	ES_NOHIDESEL   = 0x0100
	ES_WANTRETURN  = 0x1000

	WM_SETFONT       = 0x0030
	WM_GETTEXTLENGTH = 0x000E
	WM_GETTEXT       = 0x000D
	WM_SETTEXT       = 0x000C
	EM_SETMARGINS    = 0xD3
	EM_SETLIMITTEXT  = 0xC5
	EC_LEFTMARGIN    = 0x1
	EC_RIGHTMARGIN   = 0x2

	EN_CHANGE    = 0x0300
	EN_SETFOCUS  = 0x0100
	EN_KILLFOCUS = 0x0200

	CF_UNICODETEXT = 13
	CF_DIB         = 8
	CF_DIBV5       = 17

	LWA_ALPHA = 2

	SRCCOPY        = 0x00CC0020
	CAPTUREBLT     = 0x40000000
	DIB_RGB_COLORS = 0

	DWMWA_WINDOW_CORNER_PREFERENCE = 33
	DWMWCP_ROUND                   = 2

	OFN_OVERWRITEPROMPT = 0x00000002
	OFN_HIDEREADONLY    = 0x00000004
	OFN_NOCHANGEDIR     = 0x00000008
	OFN_PATHMUSTEXIST   = 0x00000800
	OFN_FILEMUSTEXIST   = 0x00001000
	OFN_EXPLORER        = 0x00080000

	CC_RGBINIT  = 0x00000001
	CC_FULLOPEN = 0x00000002
	CC_ANYCOLOR = 0x00000100

	MB_OK            = 0x0
	MB_ICONERROR     = 0x10
	MB_ICONWARNING   = 0x30
	MB_SETFOREGROUND = 0x10000
	MB_TOPMOST       = 0x40000

	IMAGE_ICON      = 1
	LR_LOADFROMFILE = 0x00000010
	IDC_ARROW       = 32512
	IDC_HAND        = 32649
	IDC_CROSS       = 32515

	ICON_SMALL = 0
	ICON_BIG   = 1

	ERROR_ALREADY_EXISTS          = 183
	PROCESS_PER_MONITOR_DPI_AWARE = 2
)

type POINT struct{ X, Y int32 }

type RECT struct{ Left, Top, Right, Bottom int32 }

func (r RECT) W() int32 { return r.Right - r.Left }
func (r RECT) H() int32 { return r.Bottom - r.Top }

type SIZE struct{ CX, CY int32 }

type MSG struct {
	HWnd    uintptr
	Message uint32
	_       uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
	_       uint32
}

type WNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type PAINTSTRUCT struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     RECT
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type BITMAPINFOHEADER struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type OPENFILENAMEW struct {
	StructSize    uint32
	HwndOwner     uintptr
	Instance      uintptr
	Filter        *uint16
	CustomFilter  *uint16
	MaxCustFilter uint32
	FilterIndex   uint32
	File          *uint16
	MaxFile       uint32
	FileTitle     *uint16
	MaxFileTitle  uint32
	InitialDir    *uint16
	Title         *uint16
	Flags         uint32
	FileOffset    uint16
	FileExtension uint16
	DefExt        *uint16
	CustData      uintptr
	FnHook        uintptr
	TemplateName  *uint16
	PvReserved    unsafe.Pointer
	DwReserved    uint32
	FlagsEx       uint32
}

type CHOOSECOLORW struct {
	StructSize   uint32
	HwndOwner    uintptr
	Instance     uintptr
	RGBResult    uint32
	LpCustColors *uint32
	Flags        uint32
	CustData     uintptr
	FnHook       uintptr
	TemplateName *uint16
}

var windowClasses = map[string]uintptr{}

func getHInstance() uintptr {
	r, _, _ := pGetModuleHandleW.Call(0)
	return r
}

func registerWindowClass(name string, wndproc uintptr) {
	if h, ok := windowClasses[name]; ok && h == wndproc {
		return
	}
	wc := WNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(WNDCLASSEXW{})),
		LpfnWndProc:   wndproc,
		HInstance:     getHInstance(),
		HCursor:       loadCursor(IDC_ARROW),
		LpszClassName: u16p(name),
	}
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	windowClasses[name] = wndproc
}

func u16p(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func u16s(s string) []uint16 {
	p, _ := syscall.UTF16FromString(s)
	return p
}

func lparamXY(lp uintptr) (int32, int32) {
	return int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))
}

func getSystemMetrics(idx int) int {
	r, _, _ := pGetSystemMetrics.Call(uintptr(idx))
	return int(int32(r))
}

func workAreaRect() RECT {
	var r RECT
	ok, _, _ := pSystemParametersInfoW.Call(0x0030, 0, uintptr(unsafe.Pointer(&r)), 0)
	if ok == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return RECT{0, 0, int32(getSystemMetrics(SM_CXSCREEN)), int32(getSystemMetrics(SM_CYSCREEN))}
	}
	return r
}

func makeLParam(x, y int) uintptr {
	return uintptr(uint32(uint16(int16(x)))) | uintptr(uint32(uint16(int16(y))))<<16
}

func invalidate(hwnd uintptr) {
	if hwnd != 0 {
		pInvalidateRect.Call(hwnd, 0, 0)
	}
}

func invalidateRect(hwnd uintptr, r rect, erase bool) {
	if hwnd == 0 || r.w <= 0 || r.h <= 0 {
		return
	}
	rr := RECT{int32(r.x), int32(r.y), int32(r.x + r.w), int32(r.y + r.h)}
	e := uintptr(0)
	if erase {
		e = 1
	}
	pInvalidateRect.Call(hwnd, uintptr(unsafe.Pointer(&rr)), e)
}

func moveWindow(hwnd uintptr, x, y, w, h int) {
	pMoveWindow.Call(hwnd, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
}

func setWindowPos(hwnd, after uintptr, x, y, w, h int, flags uint) {
	pSetWindowPos.Call(hwnd, after, uintptr(x), uintptr(y), uintptr(w), uintptr(h), uintptr(flags))
}

func getWindowRect(hwnd uintptr) RECT {
	var r RECT
	pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}

func screenToClient(hwnd uintptr, x, y int32) (int32, int32) {
	pt := POINT{x, y}
	pScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	return pt.X, pt.Y
}

func showWindow(hwnd uintptr, cmd int) {
	pShowWindow.Call(hwnd, uintptr(cmd))
}

func setTimer(hwnd uintptr, id uintptr, ms uint32) {
	pSetTimer.Call(hwnd, id, uintptr(ms), 0)
}

func killTimer(hwnd uintptr, id uintptr) {
	pKillTimer.Call(hwnd, id)
}

func postMessage(hwnd uintptr, msg uint32, wp, lp uintptr) {
	pPostMessageW.Call(hwnd, uintptr(msg), wp, lp)
}

func sendMessage(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	r, _, _ := pSendMessageW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

func ctrlDown() bool {
	r, _, _ := pGetKeyState.Call(VK_CONTROL)
	return uint16(r)&0x8000 != 0
}

func setTopmost(hwnd uintptr, on bool) {
	if on {
		setWindowPos(hwnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	} else {
		setWindowPos(hwnd, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	}
}

func trimWorkingSet() {
	if proc, _, _ := pGetCurrentProcess.Call(); proc != 0 {
		pSetProcessWorkingSetSize.Call(proc, ^uintptr(0), ^uintptr(0))
	}
}

func roundWindow(hwnd uintptr) {
	pref := int32(DWMWCP_ROUND)
	pDwmSetWindowAttribute.Call(hwnd, DWMWA_WINDOW_CORNER_PREFERENCE, uintptr(unsafe.Pointer(&pref)), 4)
}

func messageBox(owner uintptr, title, text string, flags uint) {
	pMessageBoxW.Call(owner, uintptr(unsafe.Pointer(u16p(text))), uintptr(unsafe.Pointer(u16p(title))), uintptr(flags|MB_SETFOREGROUND))
}

func getCursorPos() (int, int) {
	var pt POINT
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return int(pt.X), int(pt.Y)
}

func setCursor(id uintptr) {
	pSetCursor.Call(id)
}

func loadCursor(id uintptr) uintptr {
	r, _, _ := pLoadCursorW.Call(0, id)
	return r
}

// captureRect grabs the screen area into a straight-alpha NRGBA-compatible byte layout (RGBA).
func captureScreenRect(x, y, w, h int) []byte {
	if w <= 0 || h <= 0 {
		return nil
	}
	screenDC, _, _ := pGetDC.Call(0)
	if screenDC == 0 {
		return nil
	}
	defer pReleaseDC.Call(0, screenDC)
	memDC, _, _ := pCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil
	}
	defer pDeleteDC.Call(memDC)
	bmi := BITMAPINFOHEADER{BiSize: 40, BiWidth: int32(w), BiHeight: -int32(h), BiPlanes: 1, BiBitCount: 32}
	var bits uintptr
	hbm, _, _ := pCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bmi)), DIB_RGB_COLORS, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == 0 {
		return nil
	}
	defer pDeleteObject.Call(hbm)
	old, _, _ := pSelectObject.Call(memDC, hbm)
	defer pSelectObject.Call(memDC, old)
	ok, _, _ := pBitBlt.Call(memDC, 0, 0, uintptr(w), uintptr(h), screenDC, uintptr(x), uintptr(y), SRCCOPY|CAPTUREBLT)
	if ok == 0 {
		return nil
	}
	src := unsafe.Slice((*byte)(unsafe.Pointer(bits)), w*h*4)
	out := make([]byte, w*h*4)
	for i := 0; i < w*h; i++ {
		out[i*4+0] = src[i*4+2]
		out[i*4+1] = src[i*4+1]
		out[i*4+2] = src[i*4+0]
		out[i*4+3] = 255
	}
	return out
}
