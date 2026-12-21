package ui

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"icopick/assets"
	"icopick/internal/engine"
	"icopick/internal/qr"
)

type App struct {
	hwnd      uintptr
	scale     float64
	l         layout
	titleFont fontSpec
	appIcon   *image.NRGBA
	cv        *canvas
	cardBrush uintptr

	current     *engine.IconResult
	currentPath string
	saveStem    string
	qrSaveToken *engine.IconResult
	qrSVG       string
	busy        bool

	sizeKey   string
	roundPct  int
	topmost   bool
	dropHover bool

	qr             *qrState
	qrExpanded     bool
	editHwnd       uintptr
	editOldProc    uintptr
	btnMakePrimary bool
	btnScanPrimary bool

	info          *engine.AppInfo
	infoCollapsed bool
	infoBar       *infoBar

	statusText string
	statusFg   col

	hoverID      string
	pressedID    string
	sliderDown   bool
	sliderID     string
	sliderActive string

	moving   bool
	moveOffX int
	moveOffY int

	helpDlg *helpDialog

	captureRect    rect
	captureImg     *image.NRGBA
	capturePending bool
	scanBusy       bool
	pendingURL     string
	pendingArg     string

	lastDir   string
	saveDir   string
	msgQueue  chan func()
	memTrimMu sync.Mutex
}

const (
	idClose   = "close"
	idMin     = "min"
	idHelp    = "help"
	idPin     = "pin"
	idPreview = "preview"
	idQRTxt   = "qr_text"
	idQRMake  = "qr_make"
	idQRScan  = "qr_scan"
	idCopy    = "copy"
	idSave    = "save"
	idRound   = "slider_round"
	idInfoTgl = "info_toggle"
)

var (
	hMutex uintptr
)

// ---------------------------------------------------------------------------
// single instance / cleanup
// ---------------------------------------------------------------------------

func acquireSingleInstance() bool {
	r, _, e := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(u16p(mutexName))))
	hMutex = r
	if errno, ok := e.(syscall.Errno); ok && errno == ERROR_ALREADY_EXISTS {
		return false
	}
	return true
}

var enumFoundHwnd uintptr

func enumWindowsProc(hwnd, lparam uintptr) uintptr {
	n, _, _ := pGetWindowTextLengthW.Call(hwnd)
	if n > 0 {
		buf := make([]uint16, n+1)
		pGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), n+1)
		title := syscall.UTF16ToString(buf[:n])
		if strings.HasPrefix(title, "APK / IPA") || strings.Contains(title, appName) || strings.Contains(title, "图标提取") {
			enumFoundHwnd = hwnd
			return 0
		}
	}
	return 1
}

var enumWindowsCb = syscall.NewCallback(enumWindowsProc)

func activateExistingWindow() bool {
	enumFoundHwnd = 0
	pEnumWindows.Call(enumWindowsCb, 0)
	if enumFoundHwnd == 0 {
		return false
	}
	h := enumFoundHwnd
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		showWindow(h, SW_RESTORE)
	} else {
		showWindow(h, SW_SHOW)
	}
	pSetForegroundWindow.Call(h)
	return true
}

func purgeHistoryFiles() {
	base := os.Getenv("APPDATA")
	if base == "" {
		if home, err := os.UserHomeDir(); err == nil {
			base = home
		}
	}
	os.Remove(filepath.Join(base, "IconExtract", "config.json"))
	os.Remove(filepath.Join(os.TempDir(), "IcoPick_last_error.log"))
}

// ---------------------------------------------------------------------------
// entry
// ---------------------------------------------------------------------------

// Main is the GUI entry point.
func Main() {
	runtime.LockOSThread()
	enableDPIAwareness()
	if !acquireSingleInstance() {
		activateExistingWindow()
		return
	}
	purgeHistoryFiles()
	a := newApp()
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}
	a.run(arg)
}

func newApp() *App {
	scale := detectScale()
	a := &App{
		scale:     scale,
		l:         newLayout(scale),
		sizeKey:   "原始",
		topmost:   true,
		saveStem:  "icon",
		statusFg:  colStatusFg,
		msgQueue:  make(chan func(), 64),
		hoverID:   "",
		pressedID: "",
	}
	limit := a.l.winW - (a.l.ibtnRight + a.l.ibtnStep*4) - a.px(46)
	a.titleFont = a.fs(8, false)
	for _, sz := range []float64{10, 9, 8, 7} {
		f := a.fs(sz, false)
		if textWidth(f, appTitle) <= limit {
			a.titleFont = f
			break
		}
	}
	// titlebar icon from app.ico frames
	if frames, err := engine.DecodeICOFrames(assets.AppICO); err == nil && len(frames) > 0 {
		side := a.px(20)
		var pick *image.NRGBA
		best := -1
		for _, f := range frames {
			s := f.Bounds().Dx()
			if s >= side && (best == -1 || s < best) {
				pick = f
				best = s
			}
		}
		if pick == nil {
			pick = frames[0]
			for _, f := range frames {
				if f.Bounds().Dx() > pick.Bounds().Dx() {
					pick = f
				}
			}
		}
		if pick.Bounds().Dx() != side {
			pick = engine.ResizeNRGBA(pick, side, side)
		}
		a.appIcon = pick
	} else if img := engine.DecodeImage(assets.AppPNG); img != nil {
		side := a.px(20)
		a.appIcon = engine.ResizeNRGBA(img, side, side)
	}
	return a
}

func (a *App) run(arg string) {
	fontIcon = detectIconFont()
	if fontIcon != "" {
		iconGlyphs = map[string]string{
			"pin":   "\ue840",
			"help":  "\ue9ce",
			"min":   "\ue921",
			"close": "\ue8bb",
		}
	}
	activeApp = a
	registerWindowClass("IcoPickMain", mainProcCb)
	sw, sh := getSystemMetrics(SM_CXSCREEN), getSystemMetrics(SM_CYSCREEN)
	x := sw - a.l.winW - a.px(340)
	y := sh - a.l.winH - a.px(300)
	x = clampInt(x, 0, maxInt(0, sw-a.l.winW))
	y = clampInt(y, 0, maxInt(0, sh-a.l.winH))
	a.hwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOPMOST|WS_EX_APPWINDOW|WS_EX_ACCEPTFILES, uintptr(unsafe.Pointer(u16p("IcoPickMain"))),
		uintptr(unsafe.Pointer(u16p(appTitle))), WS_POPUP|WS_CLIPCHILDREN,
		uintptr(x), uintptr(y), uintptr(a.l.winW), uintptr(a.l.winH), 0, 0, getHInstance(), 0)
	if a.hwnd == 0 {
		return
	}
	roundWindow(a.hwnd)
	a.setWindowIcons()
	pDragAcceptFiles.Call(a.hwnd, 1)
	setTopmost(a.hwnd, true)
	a.infoBar = newInfoBar(a)
	showWindow(a.hwnd, SW_SHOW)
	showWindow(a.infoBar.hwnd, SW_HIDE)
	if a.topmost {
		setTopmost(a.hwnd, true)
	}
	invalidate(a.hwnd)
	setTimer(a.hwnd, 7, 400)
	if arg != "" {
		a.pendingArg = arg
		setTimer(a.hwnd, 6, 120)
	}
	var msg MSG
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	a.cleanup()
	purgeHistoryFiles()
}

func (a *App) cleanup() {
	if liveToast != nil {
		liveToast.close()
	}
	if liveHelp != nil {
		liveHelp.close()
	}
	if liveInfoBar != nil && liveInfoBar.hwnd != 0 {
		pDestroyWindow.Call(liveInfoBar.hwnd)
		liveInfoBar.hwnd = 0
	}
	if a.cv != nil {
		a.cv.destroy()
		a.cv = nil
	}
	if a.editHwnd != 0 {
		a.qrDestroyEdit()
	}
}

// pickIconFrame returns the ICO image closest to the requested square size:
// exact match first, then the smallest larger frame, then the largest frame.
func pickIconFrame(data []byte, cx int) []byte {
	if len(data) < 6 || cx <= 0 {
		return nil
	}
	cnt := int(binary.LittleEndian.Uint16(data[4:6]))
	bestSize := -1
	var bestData []byte
	for i := 0; i < cnt; i++ {
		off := 6 + i*16
		if off+16 > len(data) {
			break
		}
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		sz := int(binary.LittleEndian.Uint32(data[off+8:]))
		fo := int(binary.LittleEndian.Uint32(data[off+12:]))
		if fo < 0 || sz <= 0 || fo+sz > len(data) {
			continue
		}
		better := false
		switch {
		case bestSize == -1:
			better = true
		case w == cx:
			better = bestSize != cx
		case bestSize == cx:
			better = false
		case w > cx && bestSize > cx:
			better = w < bestSize
		case w > cx:
			better = true
		case bestSize < cx:
			better = w > bestSize
		}
		if better {
			bestSize = w
			bestData = data[fo : fo+sz]
		}
	}
	return bestData
}

func (a *App) setWindowIcons() {
	data := assets.AppICO
	if len(data) < 6 {
		return
	}
	for _, idx := range []int{ICON_SMALL, ICON_BIG} {
		cx := getSystemMetrics(SM_CXSMICON)
		if idx == ICON_BIG {
			cx = getSystemMetrics(SM_CXICON)
		}
		if cx <= 0 {
			continue
		}
		frame := pickIconFrame(data, cx)
		if frame == nil {
			continue
		}
		ptr := uintptr(unsafe.Pointer(&frame[0]))
		hicon, _, _ := pCreateIconFromResourceEx.Call(ptr, uintptr(len(frame)), 1, 0x00030000, uintptr(cx), uintptr(cx), 0)
		if hicon != 0 {
			sendMessage(a.hwnd, WM_SETICON, uintptr(idx), hicon)
		}
	}
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func (a *App) post(fn func()) {
	select {
	case a.msgQueue <- fn:
		a.postMsg()
	default:
		go func() {
			a.msgQueue <- fn
			a.postMsg()
		}()
	}
}

func (a *App) postMsg() {
	if a.hwnd != 0 {
		postMessage(a.hwnd, WM_APP+1, 0, 0)
	}
}

func (a *App) releaseMemory() {
	go func() {
		a.memTrimMu.Lock()
		debug.FreeOSMemory()
		trimWorkingSet()
		a.memTrimMu.Unlock()
	}()
}

func (a *App) enforceTopmost() {
	if a.hwnd != 0 && a.topmost {
		setTopmost(a.hwnd, true)
	}
	if a.infoBar != nil {
		a.infoBar.syncTopmost(a.topmost)
	}
}

func (a *App) clientRectScreen() (int, int, int, int) {
	r := getWindowRect(a.hwnd)
	return int(r.Left), int(r.Top), int(r.W()), int(r.H())
}

func (a *App) setStatus(text string, fg col) {
	a.statusText = text
	a.statusFg = fg
	invalidate(a.hwnd)
}

func (a *App) refreshStates() {
	invalidate(a.hwnd)
}

func (a *App) sizeInfoText() string {
	key := a.sizeKey
	res := a.current
	if key == "原始" {
		if res != nil {
			return fmt.Sprintf("导出尺寸  原始 %d × %d", res.Width, res.Height)
		}
		return "导出尺寸  原始"
	}
	return "导出尺寸  " + key + " × " + key
}

func (a *App) targetSize() int {
	if a.sizeKey == "原始" {
		return 0
	}
	return atoiSafe(a.sizeKey)
}

func atoiSafe(s string) int {
	v := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0
		}
		v = v*10 + int(s[i]-'0')
	}
	return v
}

func (a *App) iconBtnRects(w int) (closeR, minR, helpR, pinR rect) {
	L := &a.l
	right := L.ibtnRight
	y := (L.titleH - L.ibtnH) / 2
	mk := func() rect {
		r := rect{w - right - L.ibtnW, y, L.ibtnW, L.ibtnH}
		right += L.ibtnStep
		return r
	}
	closeR = mk()
	minR = mk()
	helpR = mk()
	pinR = mk()
	return
}

type chipInfo struct {
	key string
	r   rect
	sel bool
	acc bool
}

func (a *App) chipInfos() []chipInfo {
	L := &a.l
	rows := [2][4]string{{"原始", "512", "256", "192"}, {"128", "96", "64", "48"}}
	native := map[int]bool{}
	if a.current != nil {
		for _, s := range a.current.NativeSizes() {
			native[s] = true
		}
	}
	var out []chipInfo
	for ri, keys := range rows {
		total := 4*L.chipW + 3*L.chipGap
		x0 := L.colX + (L.colW-total)/2
		y0 := L.chipRow1Y
		if ri == 1 {
			y0 = L.chipRow2Y
		}
		for i, k := range keys {
			acc := false
			if k != "原始" {
				acc = native[atoiSafe(k)]
			}
			out = append(out, chipInfo{key: k, r: rect{x0 + i*(L.chipW+L.chipGap), y0, L.chipW, L.chipH},
				sel: k == a.sizeKey, acc: acc})
		}
	}
	return out
}

func (a *App) roundSliderRect() rect {
	return rect{a.l.colX, a.l.sliderY, a.l.colW, a.l.sliderH}
}

// ---------------------------------------------------------------------------
// hit testing / actions
// ---------------------------------------------------------------------------

func (a *App) hitTest(x, y int) string {
	L := &a.l
	w := L.winW
	if a.qrExpanded {
		w = L.qrW
	}
	closeR, minR, helpR, pinR := a.iconBtnRects(w)
	if closeR.contains(x, y) {
		return idClose
	}
	if minR.contains(x, y) {
		return idMin
	}
	if helpR.contains(x, y) {
		return idHelp
	}
	if pinR.contains(x, y) {
		return idPin
	}
	if (rect{L.previewX, L.previewY, L.previewW, L.previewH}).contains(x, y) {
		return idPreview
	}
	if a.infoCollapsed && a.info != nil {
		if (rect{a.appInfoToggleX(), L.statusY, a.px(66), a.px(16)}).contains(x, y) {
			return idInfoTgl
		}
	}
	if a.qrExpanded {
		if a.qrTextBox().contains(x, y) {
			return idQRTxt
		}
		for i, r := range a.qrEccRects() {
			if r.contains(x, y) {
				return "qr_ecc_" + qr.ECCLabels[i][0]
			}
		}
		if _, _, sr := a.qrSliderGeom(1); sr.contains(x, y) {
			return "qr_size"
		}
		if _, _, sr := a.qrSliderGeom(2); sr.contains(x, y) {
			return "qr_border"
		}
		if a.qr != nil && !a.qr.transparent && a.qrBgRect().contains(x, y) {
			return "qr_bg"
		}
		if a.qrToggleRect().contains(x, y) {
			return "qr_toggle"
		}
		logoR, clearR, hasClear, foldR := a.qrLogoGeom()
		if foldR.contains(x, y) {
			return "qr_fold"
		}
		if logoR.contains(x, y) {
			return "qr_logo"
		}
		if hasClear && clearR.contains(x, y) {
			return "qr_logo_clear"
		}
	}
	in := func(x0, y0, w, h int) bool {
		return x >= x0 && x < x0+w && y >= y0 && y < y0+h
	}
	if in(L.colX, L.qrY, L.halfW, L.btnH) {
		return idQRMake
	}
	if in(L.colX+L.halfW+L.btnGap, L.qrY, L.halfW, L.btnH) {
		return idQRScan
	}
	if in(L.colX, L.actY, L.halfW, L.btnH) {
		if a.current != nil {
			return idCopy
		}
		return ""
	}
	if in(L.colX+L.halfW+L.btnGap, L.actY, L.halfW, L.btnH) {
		if a.current != nil {
			return idSave
		}
		return ""
	}
	if !a.qrExpanded {
		for _, c := range a.chipInfos() {
			if c.r.contains(x, y) {
				return "chip_" + c.key
			}
		}
		if a.roundSliderRect().contains(x, y) {
			return idRound
		}
	}
	return ""
}

func (a *App) runAction(id string) {
	switch id {
	case idClose:
		a.onClose()
	case idMin:
		showWindow(a.hwnd, SW_MINIMIZE)
	case idHelp:
		a.onHelp()
	case idPin:
		a.onToggleTop()
	case idPreview:
		a.onImport()
	case idQRTxt:
		if a.editHwnd != 0 {
			pSetFocus.Call(a.editHwnd)
			a.updateEditVisibility()
			invalidate(a.hwnd)
		}
	case idQRMake:
		a.onMakeQR()
	case idQRScan:
		a.onScanQR()
	case idCopy:
		a.onCopy()
	case idSave:
		a.onSave()
	case "qr_bg":
		a.qrPickColor()
	case "qr_toggle":
		a.qrToggleTransparent()
	case "qr_logo":
		a.qrPickLogo()
	case "qr_logo_clear":
		a.qrClearLogo()
	case "qr_fold":
		a.qrCollapse()
	case idInfoTgl:
		if a.infoBar != nil {
			a.infoBar.expand()
		}
	default:
		if strings.HasPrefix(id, "chip_") {
			a.sizeKey = strings.TrimPrefix(id, "chip_")
			invalidate(a.hwnd)
		} else if strings.HasPrefix(id, "qr_ecc_") {
			a.qrPickECC(strings.TrimPrefix(id, "qr_ecc_"))
		}
	}
}

func (a *App) onClose() {
	purgeHistoryFiles()
	if a.hwnd != 0 {
		pDestroyWindow.Call(a.hwnd)
	}
}

func (a *App) onToggleTop() {
	a.topmost = !a.topmost
	setTopmost(a.hwnd, a.topmost)
	if a.infoBar != nil {
		a.infoBar.syncTopmost(a.topmost)
	}
	if a.topmost {
		a.setStatus("窗口已置顶", colStatusFg)
	} else {
		a.setStatus("已取消置顶", colStatusFg)
	}
	invalidate(a.hwnd)
}

func (a *App) onHelp() {
	if a.helpDlg != nil && a.helpDlg.hwnd != 0 {
		if r, _, _ := pIsWindow.Call(a.helpDlg.hwnd); r != 0 {
			showWindow(a.helpDlg.hwnd, SW_SHOW)
			setTopmost(a.helpDlg.hwnd, true)
			pSetForegroundWindow.Call(a.helpDlg.hwnd)
			return
		}
		a.helpDlg = nil
	}
	a.helpDlg = newHelpDialog(a, func() { a.helpDlg = nil })
}

// ---------------------------------------------------------------------------
// import / load / export
// ---------------------------------------------------------------------------

var fileTypes = [][2]string{
	{"所有支持的类型", "*.apk *.apks *.xapk *.apkm *.ipa *.exe *.dll *.msi *.ico *.png *.jpg *.jpeg *.webp *.bmp *.tif *.tiff *.jfif *.svg *.svgz"},
	{"图片", "*.png *.jpg *.jpeg *.webp *.bmp *.tif *.tiff *.jfif *.svg *.svgz"},
	{"安卓应用包", "*.apk *.apks *.xapk *.apkm"},
	{"iOS 应用包", "*.ipa"},
	{"Windows 程序 / 库 / 安装包", "*.exe *.dll *.msi"},
	{"图标文件", "*.ico"},
	{"全部文件", "*.*"},
}

func (a *App) onImport() {
	if a.busy {
		a.setStatus("正在解析中，请稍候…", colStatusFg)
		return
	}
	if a.qrExpanded {
		a.qrCollapse()
	}
	initial := a.lastDir
	if initial == "" {
		if home, err := os.UserHomeDir(); err == nil {
			initial = home
		}
	}
	path := openFileDialog(a.hwnd, "选择文件", initial, fileTypes)
	if path != "" {
		a.load(path)
	} else {
		a.releaseMemory()
	}
}

func (a *App) load(path string) {
	if a.busy {
		return
	}
	a.busy = true
	a.setStatus("正在解析 "+filepath.Base(path)+" …", colStatusFg)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				a.post(func() { a.onFail(path, fmt.Sprint(r)) })
			}
		}()
		result, err := engine.ExtractIcon(path)
		if err != nil {
			a.post(func() { a.onFail(path, err.Error()) })
			return
		}
		var info *engine.AppInfo
		if result.IsAppPackage() {
			info = engine.ReadAppInfo(path)
		}
		a.post(func() { a.onOk(path, result, info) })
	}()
}

func (a *App) loadURL(u string) {
	if a.busy {
		return
	}
	a.busy = true
	shown := u
	if rs := []rune(shown); len(rs) > 60 {
		shown = string(rs[:60])
	}
	a.setStatus("正在获取网络图片 "+shown+" …", colStatusFg)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				a.post(func() { a.onFail(u, fmt.Sprint(r)) })
			}
		}()
		data, err := fetchImageBytes(u)
		if err != nil {
			a.post(func() { a.onFail(u, err.Error()) })
			return
		}
		result, err := engine.ExtractImageBytes(data, u)
		if err != nil {
			a.post(func() { a.onFail(u, err.Error()) })
			return
		}
		a.post(func() { a.onNetOk(u, result) })
	}()
}

func (a *App) onOk(path string, result *engine.IconResult, info *engine.AppInfo) {
	a.currentPath = path
	a.lastDir = filepath.Dir(path)
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	a.finishLoad(result, base, stem)
	if a.infoBar != nil {
		if info != nil {
			a.infoBar.show(info)
		} else {
			a.infoBar.clear()
		}
	}
	a.enforceTopmost()
	a.releaseMemory()
}

func (a *App) onNetOk(u string, result *engine.IconResult) {
	a.currentPath = ""
	stem := urlStem(u)
	a.finishLoad(result, "网络图片 · "+stem, stem)
	a.releaseMemory()
}

func (a *App) finishLoad(result *engine.IconResult, label, stem string) {
	a.busy = false
	a.current = result
	if stem == "" {
		stem = "icon"
	}
	a.saveStem = stem
	a.qrSaveToken = nil
	a.qrSVG = ""
	if a.infoBar != nil {
		a.infoBar.clear()
	}
	a.refreshStates()
	a.setStatus(fmt.Sprintf("%s   %s %d×%d", label, result.Kind, result.Width, result.Height), colStatusFg)
}

func (a *App) onFail(path, msg string) {
	a.busy = false
	a.setStatus("导入失败："+msg, colErr)
	body := msg
	if strings.Contains(msg, "不支持的文件格式") {
		body = msg + "\n支持：" + engine.SupportedText
	}
	showToast(a, "无法导入", body, true)
	a.releaseMemory()
}

func (a *App) compose(size int, forICO bool) (*image.NRGBA, bool) {
	res := a.current
	native := res.NativeFor(size)
	var base *image.NRGBA
	if native != nil {
		base = native
	} else if size <= 0 {
		base = res.Image
	} else {
		base = engine.FitWithin(res.Image, size)
	}
	if forICO {
		sq := engine.PadSquare(base)
		target := size
		if size <= 0 {
			target = sq.Bounds().Dx()
			if sq.Bounds().Dy() > target {
				target = sq.Bounds().Dy()
			}
			if target > 256 {
				target = 256
			}
		}
		target = clampInt(target, 16, 256)
		if sq.Bounds().Dx() != target || sq.Bounds().Dy() != target {
			sq = engine.ResizeNRGBA(sq, target, target)
		}
		base = sq
	}
	if a.roundPct > 0 {
		base = engine.RoundCorners(base, float64(a.roundPct))
	}
	exact := native != nil && native.Bounds().Dx() == base.Bounds().Dx() && native.Bounds().Dy() == base.Bounds().Dy()
	return base, exact
}

func (a *App) onCopy() {
	if a.current == nil {
		return
	}
	img, _ := a.compose(a.targetSize(), false)
	if err := copyImageToClipboard(img); err != nil {
		var ee *engine.ExtractError
		if errors.As(err, &ee) {
			a.setStatus(ee.Msg, colErr)
		} else {
			a.setStatus("复制失败："+err.Error(), colErr)
		}
		return
	}
	a.setStatus(fmt.Sprintf("已复制 PNG（含透明通道）   %d×%d", img.Bounds().Dx(), img.Bounds().Dy()), colStatusFg)
}

func (a *App) onSave() {
	if a.current == nil {
		return
	}
	lastDir := a.saveDir
	if lastDir == "" {
		lastDir = a.lastDir
	}
	if lastDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			lastDir = home
		}
	}
	qrStateOn := a.qrSaveToken != nil && a.qrSaveToken == a.current
	var stem, defaultExt string
	var ftypes [][2]string
	if qrStateOn {
		stem = qrTimestampStem()
		defaultExt = ".png"
		ftypes = [][2]string{{"PNG 图片", "*.png"}, {"SVG 矢量图", "*.svg"}}
	} else {
		stem = a.saveStem
		if stem == "" {
			stem = "icon"
		}
		defaultExt = ".ico"
		ftypes = [][2]string{{"ICO 图标", "*.ico"}, {"PNG 图片", "*.png"}}
	}
	path := saveFileDialog(a.hwnd, "保存图片", lastDir, stem, defaultExt, ftypes)
	if path == "" {
		return
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".svg" && !qrStateOn {
		ext = ".png"
		path = strings.TrimSuffix(path, filepath.Ext(path)) + ".png"
	}
	if ext != ".png" && ext != ".ico" && ext != ".svg" {
		ext = defaultExt
		path += defaultExt
	}
	size := a.targetSize()
	saveErr := func(err error) {
		messageBox(a.hwnd, "保存失败", err.Error(), MB_OK|MB_ICONERROR)
	}
	if qrStateOn && ext == ".svg" {
		if a.qrSVG == "" {
			showToast(a, "无法导出 SVG", "请重新生成二维码后再导出。", true)
			return
		}
		if err := os.WriteFile(path, []byte(a.qrSVG), 0644); err != nil {
			saveErr(err)
			return
		}
		a.setStatus("已保存 SVG 矢量二维码", colStatusFg)
	} else if qrStateOn && ext == ".png" {
		img := a.current.Image
		if err := os.WriteFile(path, engine.EncodePNG(img), 0644); err != nil {
			saveErr(err)
			return
		}
		a.setStatus(fmt.Sprintf("已保存 PNG   %d×%d", img.Bounds().Dx(), img.Bounds().Dy()), colStatusFg)
	} else if ext == ".png" {
		img, exact := a.compose(size, false)
		if err := os.WriteFile(path, engine.EncodePNG(img), 0644); err != nil {
			saveErr(err)
			return
		}
		a.setStatus(fmt.Sprintf("已保存 PNG   %d×%d%s", img.Bounds().Dx(), img.Bounds().Dy(), exactSuffix(exact)), colStatusFg)
	} else {
		img, exact := a.compose(size, true)
		if err := os.WriteFile(path, engine.EncodeICO(img), 0644); err != nil {
			saveErr(err)
			return
		}
		a.setStatus(fmt.Sprintf("已保存 ICO   %d×%d%s", img.Bounds().Dx(), img.Bounds().Dy(), exactSuffix(exact)), colStatusFg)
	}
	a.saveDir = filepath.Dir(path)
}

func exactSuffix(exact bool) string {
	if exact {
		return "   原始资源"
	}
	return "   缩放"
}

func qrTimestampStem() string {
	return "qrcode_" + timeNowStamp()
}

// ---------------------------------------------------------------------------
// QR scan
// ---------------------------------------------------------------------------

func (a *App) onScanQR() {
	if a.scanBusy {
		return
	}
	if a.current != nil && !a.current.IsAppPackage() {
		img := a.current.Image
		a.scanBusy = true
		a.btnScanPrimary = true
		a.setStatus("正在识别二维码…", colStatusFg)
		go func() {
			hits, err := qr.Decode(img)
			a.post(func() { a.imageScanDone(hits, err) })
		}()
		return
	}
	a.setStatus("截屏识别：拖拽框选 1:1 区域，右键取消", colStatusFg)
	a.btnScanPrimary = true
	invalidate(a.hwnd)
	startCapture(a)
}

func (a *App) imageScanDone(hits []qr.Detected, err error) {
	a.scanBusy = false
	a.btnScanPrimary = false
	if err != nil {
		showToast(a, "无法识别二维码", err.Error(), true)
		return
	}
	if len(hits) > 0 {
		a.acceptBarcodes(hits)
		return
	}
	a.setStatus("截屏识别：拖拽框选 1:1 区域，右键取消", colStatusFg)
	a.btnScanPrimary = true
	invalidate(a.hwnd)
	startCapture(a)
}

func (a *App) captureDone(r rect) {
	a.btnScanPrimary = false
	a.setStatus("截屏识别中…", colStatusFg)
	img := a.captureImg
	a.captureImg = nil
	if img == nil {
		var ok bool
		img, ok = grabRectImage(r)
		if !ok {
			showToast(a, "无法识别二维码", "截屏失败：无法抓取屏幕区域。", true)
			return
		}
	}
	a.scanBusy = true
	go func() {
		hits, err := qr.Decode(img)
		a.post(func() { a.captureScanDone(hits, err) })
	}()
}

func (a *App) captureScanDone(hits []qr.Detected, err error) {
	a.scanBusy = false
	a.btnScanPrimary = false
	if err != nil {
		showToast(a, "无法识别二维码", err.Error(), true)
		return
	}
	if len(hits) == 0 {
		a.setStatus("未在截屏中识别到二维码", colErr)
		showToast(a, "未识别到二维码", "截屏区域中没有检测到二维码，可重新框选再试。", true)
		return
	}
	a.acceptBarcodes(hits)
}

func (a *App) acceptBarcodes(hits []qr.Detected) {
	parts := make([]string, 0, len(hits))
	for _, h := range hits {
		parts = append(parts, h.Text)
	}
	text := strings.Join(parts, "\n")
	copyTextToClipboard(text)
	label := "二维码"
	if len(hits) > 1 {
		label = fmt.Sprintf("%d 个二维码", len(hits))
	}
	a.setStatus(fmt.Sprintf("已复制 %s 内容   %d 字符", label, utf8Len(text)), colStatusFg)
	first := strings.TrimSpace(hits[0].Text)
	if isURL(first) {
		a.pendingURL = first
		setTimer(a.hwnd, 4, 200)
		showToast(a, "已复制到剪贴板，并已打开链接", truncateRunes(text, 400), false)
	} else {
		showToast(a, "已复制 "+label+" 到剪贴板", truncateRunes(text, 400), false)
	}
}

// ---------------------------------------------------------------------------
// painting
// ---------------------------------------------------------------------------

func (a *App) paintMain(hdc uintptr) {
	L := &a.l
	w := L.winW
	if a.qrExpanded {
		w = L.qrW
	}
	if a.cv == nil || a.cv.w != w || a.cv.h != L.winH {
		if a.cv != nil {
			a.cv.destroy()
		}
		a.cv = newCanvas(hdc, w, L.winH)
	}
	cv := a.cv
	if cv == nil {
		return
	}
	cv.clear(colBG)

	// titlebar
	if a.appIcon != nil {
		cv.blit(a.appIcon, a.px(12), a.px(8))
	}
	cv.drawTextW(a.px(40), L.titleH/2, appTitle, a.titleFont, colText)
	closeR, minR, helpR, pinR := a.iconBtnRects(w)
	iconBtns := []struct {
		id, kind string
		r        rect
		active   bool
	}{
		{idClose, "close", closeR, false},
		{idMin, "min", minR, false},
		{idHelp, "help", helpR, false},
		{idPin, "pin", pinR, a.topmost},
	}
	for _, b := range iconBtns {
		a.drawIconButton(cv, b.r.x, b.r.y, b.r.w, b.r.h, b.kind, a.hoverID == b.id, b.active)
	}

	a.drawPreview(cv)

	f9 := a.fs(9, false)
	// top row: QR buttons
	mkRect := rect{L.colX, L.qrY, L.halfW, L.btnH}
	a.drawRoundButton(cv, mkRect.x, mkRect.y, mkRect.w, mkRect.h, "生成二维码",
		btnOpts{radius: L.btnR, font: f9, primary: a.btnMakePrimary}, a.hoverID == idQRMake, a.pressedID == idQRMake)
	scanR := rect{L.colX + L.halfW + L.btnGap, L.qrY, L.halfW, L.btnH}
	a.drawRoundButton(cv, scanR.x, scanR.y, scanR.w, scanR.h, "识别二维码",
		btnOpts{radius: L.btnR, font: f9, primary: a.btnScanPrimary}, a.hoverID == idQRScan, a.pressedID == idQRScan)
	// action row: copy / save
	hasImg := a.current != nil
	cpR := rect{L.colX, L.actY, L.halfW, L.btnH}
	a.drawRoundButton(cv, cpR.x, cpR.y, cpR.w, cpR.h, "复制图片",
		btnOpts{radius: L.btnR, font: f9, disabled: !hasImg}, a.hoverID == idCopy, a.pressedID == idCopy)
	svR := rect{L.colX + L.halfW + L.btnGap, L.actY, L.halfW, L.btnH}
	a.drawRoundButton(cv, svR.x, svR.y, svR.w, svR.h, "保存图片",
		btnOpts{radius: L.btnR, font: f9, disabled: !hasImg}, a.hoverID == idSave, a.pressedID == idSave)

	if a.qrExpanded {
		a.drawQRPanel(cv)
	} else {
		for _, c := range a.chipInfos() {
			a.drawRoundButton(cv, c.r.x, c.r.y, c.r.w, c.r.h, c.key,
				btnOpts{radius: L.chipR, font: f9, chip: true, selected: c.sel, accent: c.acc},
				a.hoverID == "chip_"+c.key, a.pressedID == "chip_"+c.key)
		}
		// round slider
		cv.drawTextW(L.colX, L.sliderLabelY+a.px(8), "圆角", f9, colStatusFg)
		cv.drawTextE(L.colX+L.colW, L.sliderLabelY+a.px(8), fmt.Sprintf("%d%%", a.roundPct), f9, colStatusFg)
		sr := a.roundSliderRect()
		a.drawSlider(cv, sr.x, sr.y, sr.w, sr.h, 0, 50, float64(a.roundPct), a.sliderActive == idRound)
	}

	// bottom: status + size info
	f8 := a.fs(8, false)
	maxW := a.statusMaxWidth()
	st := ellipsize(f8, a.statusText, maxW)
	cv.drawTextW(L.previewX, L.statusY+a.px(8), st, f8, a.statusFg)
	if a.infoCollapsed && a.info != nil {
		tglCol := colMuted
		if a.hoverID == idInfoTgl {
			tglCol = colAccent
		}
		cv.drawTextW(a.appInfoToggleX(), L.statusY+a.px(8), "应用信息 ▸", f8, tglCol)
	}
	rightEdge := L.winW - a.px(16)
	if a.qrExpanded {
		rightEdge = w - a.px(16)
	}
	cv.drawTextE(rightEdge, L.statusY+a.px(8), a.sizeInfoText(), f8, colMuted)

	blitCanvas(hdc, cv, 0, 0, w, L.winH)
}

// ---------------------------------------------------------------------------
// timers / queue / drop
// ---------------------------------------------------------------------------

func (a *App) onTimer(id uintptr) {
	switch id {
	case 1:
		killTimer(a.hwnd, 1)
		a.qrLive()
	case 4:
		killTimer(a.hwnd, 4)
		if a.pendingURL != "" {
			u := a.pendingURL
			a.pendingURL = ""
			openURL(u)
		}
	case 5:
		killTimer(a.hwnd, 5)
		a.capturePending = false
		a.captureDone(a.captureRect)
	case 6:
		killTimer(a.hwnd, 6)
		arg := a.pendingArg
		a.pendingArg = ""
		if arg == "" {
			return
		}
		if st, err := os.Stat(arg); err == nil && !st.IsDir() {
			a.load(arg)
		} else if isURL(arg) {
			a.loadURL(arg)
		}
	case 7:
		killTimer(a.hwnd, 7)
		a.releaseMemory()
	}
}

func (a *App) drainQueue() {
	for {
		select {
		case fn := <-a.msgQueue:
			fn()
		default:
			return
		}
	}
}

func (a *App) onDropFiles(hDrop uintptr) {
	count, _, _ := pDragQueryFileW.Call(hDrop, ^uintptr(0), 0, 0)
	var files []string
	for i := 0; i < int(count); i++ {
		n, _, _ := pDragQueryFileW.Call(hDrop, uintptr(i), 0, 0)
		if n == 0 {
			continue
		}
		buf := make([]uint16, int(n)+1)
		pDragQueryFileW.Call(hDrop, uintptr(i), uintptr(unsafe.Pointer(&buf[0])), n+1)
		files = append(files, syscall.UTF16ToString(buf[:int(n)]))
	}
	pDragFinish.Call(hDrop)
	a.dropHover = false
	if a.qrExpanded {
		a.qrCollapse()
	}
	if len(files) == 0 {
		a.setStatus("拖入的内容无法识别", colErr)
		showToast(a, "无法导入", "请拖入文件或图片链接。\n支持："+engine.SupportedText, true)
		return
	}
	for _, f := range files {
		line := strings.TrimSpace(f)
		if line == "" {
			continue
		}
		if isURL(line) {
			a.loadURL(line)
			return
		}
		st, err := os.Stat(line)
		if err != nil {
			continue
		}
		if st.IsDir() {
			a.setStatus("请拖入文件，而不是文件夹", colErr)
			showToast(a, "无法导入", "拖入的是文件夹，请选择具体文件。", true)
			return
		}
		a.load(line)
		return
	}
	a.setStatus("拖入的内容无法识别", colErr)
	showToast(a, "无法导入", "请拖入文件或图片链接。\n支持："+engine.SupportedText, true)
}

// ---------------------------------------------------------------------------
// window proc
// ---------------------------------------------------------------------------

func mainWndProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	a := activeApp
	if a == nil || a.hwnd != hwnd {
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
		return r
	}
	switch msg {
	case WM_PAINT:
		var ps PAINTSTRUCT
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			a.paintMain(hdc)
			pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_ACTIVATE:
		if wp&0xFFFF == 0 && a.topmost {
			setTopmost(hwnd, true)
			if a.infoBar != nil {
				a.infoBar.syncTopmost(true)
			}
		}
		return 0
	case WM_TIMER:
		a.onTimer(wp)
		return 0
	case WM_APP + 1:
		a.drainQueue()
		return 0
	case WM_MOUSEMOVE:
		mx, my := lparamXY(lp)
		x, y := int(mx), int(my)
		if a.moving {
			cx, cy := getCursorPos()
			setWindowPos(hwnd, 0, cx-a.moveOffX, cy-a.moveOffY, 0, 0, SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE)
			if a.infoBar != nil && a.infoBar.visible {
				a.infoBar.followPos()
			}
			if liveToast != nil {
				liveToast.reposition()
			}
			return 0
		}
		if a.sliderDown {
			a.updateSliderDrag(x)
			return 0
		}
		hid := a.hitTest(x, y)
		if hid != a.hoverID {
			a.hoverID = hid
			invalidate(hwnd)
		}
		trackLeave(hwnd)
		return 0
	case WM_MOUSELEAVE:
		if a.hoverID != "" && !a.sliderDown && !a.moving {
			a.hoverID = ""
			invalidate(hwnd)
		}
		return 0
	case WM_LBUTTONDOWN:
		mx, my := lparamXY(lp)
		x, y := int(mx), int(my)
		cx, cy := getCursorPos()
		id := a.hitTest(x, y)
		if a.editHwnd != 0 && getFocus() == a.editHwnd && id != idQRTxt {
			pSetFocus.Call(hwnd)
		}
		if id == "" {
			if y < a.l.titleH {
				r := getWindowRect(hwnd)
				a.moving = true
				a.moveOffX = cx - int(r.Left)
				a.moveOffY = cy - int(r.Top)
				pSetCapture.Call(hwnd)
			}
			return 0
		}
		if id == idRound || id == "qr_size" || id == "qr_border" {
			a.sliderDown = true
			a.sliderID = id
			a.sliderActive = id
			pSetCapture.Call(hwnd)
			a.updateSliderDrag(x)
			return 0
		}
		a.pressedID = id
		pSetCapture.Call(hwnd)
		invalidate(hwnd)
		return 0
	case WM_LBUTTONUP:
		if a.moving {
			a.moving = false
			pReleaseCapture.Call()
			return 0
		}
		if a.sliderDown {
			mx, _ := lparamXY(lp)
			a.updateSliderDrag(int(mx))
			a.sliderDown = false
			a.sliderID = ""
			a.sliderActive = ""
			pReleaseCapture.Call()
			invalidate(hwnd)
			return 0
		}
		mx, my := lparamXY(lp)
		x, y := int(mx), int(my)
		id := a.pressedID
		a.pressedID = ""
		pReleaseCapture.Call()
		if id != "" && a.hitTest(x, y) == id {
			a.runAction(id)
		}
		invalidate(hwnd)
		return 0
	case WM_RBUTTONDOWN:
		return 0
	case WM_SETCURSOR:
		if lp&0xFFFF == 1 { // HTCLIENT
			cx, cy := getCursorPos()
			x, y := screenToClient(hwnd, int32(cx), int32(cy))
			if a.hitTest(int(x), int(y)) != "" {
				setCursor(loadCursor(IDC_HAND))
				return 1
			}
			setCursor(loadCursor(IDC_ARROW))
			return 1
		}
	case WM_KEYDOWN:
		if ctrlDown() {
			switch wp {
			case VK_O:
				a.onImport()
				return 0
			case VK_S:
				a.onSave()
				return 0
			case VK_C:
				a.onCopy()
				return 0
			case VK_RETURN:
				a.qrCtrlEnter()
				return 0
			}
		} else if wp == VK_ESCAPE {
			a.onClose()
			return 0
		}
	case WM_COMMAND:
		code := uint32(wp >> 16)
		if uintptr(lp) == a.editHwnd && a.editHwnd != 0 {
			switch code {
			case EN_CHANGE:
				a.updateEditVisibility()
				invalidate(hwnd)
				if a.qrExpanded && a.editValue() != "" {
					a.scheduleQRLive()
				}
			case EN_SETFOCUS, EN_KILLFOCUS:
				a.updateEditVisibility()
				invalidate(hwnd)
			}
			return 0
		}
	case WM_CTLCOLOREDIT:
		hdc := wp
		if a.cardBrush == 0 {
			a.cardBrush, _, _ = pCreateSolidBrush.Call(0x00ffffff)
		}
		pSetTextColor.Call(hdc, uintptr(uint32(colText.r)|uint32(colText.g)<<8|uint32(colText.b)<<16))
		pSetBkColor.Call(hdc, 0x00ffffff)
		return a.cardBrush
	case WM_DROPFILES:
		a.onDropFiles(wp)
		return 0
	case WM_MOVE:
		if a.infoBar != nil && a.infoBar.visible && !a.moving {
			a.infoBar.followPos()
		}
		if liveToast != nil {
			liveToast.reposition()
		}
		return 0
	case WM_CLOSE:
		a.onClose()
		return 0
	case WM_DESTROY:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

var mainProcCb = syscall.NewCallback(mainWndProc)

func (a *App) updateSliderDrag(x int) {
	switch a.sliderID {
	case idRound:
		sr := a.roundSliderRect()
		raw := a.sliderValueAt(sr.x, sr.y, sr.w, sr.h, 0, 50, x)
		v := clampInt(evenRound(raw), 0, 50)
		if v != a.roundPct {
			a.roundPct = v
		}
		invalidate(a.hwnd)
	case "qr_size", "qr_border":
		a.qrSliderMove(a.sliderID, x)
	}
}

// timeNowStamp lives in util.go to keep imports tidy.
