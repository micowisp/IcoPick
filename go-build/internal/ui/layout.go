package ui

import (
	"math"
	"os"
	"strconv"
	"strings"
	"syscall"
)

const (
	appName     = "IcoPick"
	appVersion  = "1.2"
	appTitle    = appName + " · 图标提取/生成器 · 二维码识别/生成器"
	mutexName   = `Local\IconExtractor_SingleInstance_v6`
	userAgent   = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36 IconExtractor/5"
	netMaxBytes = 24 * 1024 * 1024
)

var (
	colBG            = rgb(0xf3f3f3)
	colLine          = rgb(0xd9d9d9)
	colCard          = rgb(0xffffff)
	colCardHover     = rgb(0xeef4ff)
	colCardLineHover = rgb(0xbcd2ff)
	colText          = rgb(0x2a2c30)
	colMuted         = rgb(0x6b7280)
	colStatusFg      = rgb(0x555b64)
	colHintMain      = rgb(0x5c636d)
	colHintSub       = rgb(0x7d848e)
	colHintList      = rgb(0x6b7280)
	colAccent        = rgb(0x2b6cf0)
	colErr           = rgb(0xd13c30)
	colIconFg        = rgb(0x000000)
	colBorder        = rgb(0xc8ccd3)
)

var sizesKeys = []string{"原始", "512", "256", "192", "128", "96", "64", "48"}

type layout struct {
	scale                             float64
	winW, winH, titleH                int
	previewX, previewY                int
	previewW, previewH                int
	colX, colW                        int
	chipCols                          int
	chipGap, chipR                    int
	chipW, chipH                      int
	btnH, btnR, btnGap                int
	halfW                             int
	extW, qrW, exX, exPad, exCW       int
	qrFoldW, qrFoldGap                int
	sliderH, blockH, blockTop         int
	qrY, actY                         int
	chipRow1Y, chipRow2Y              int
	sliderLabelY, sliderY             int
	qrRowY                            [5]int
	statusY                           int
	ibtnW, ibtnH, ibtnStep, ibtnRight int
}

func evenRound(f float64) int { return int(math.RoundToEven(f)) }

func (a *App) px(v float64) int { return evenRound(v * a.scale) }

// fs converts a point size into the pixel font spec (same math as the python app).
func (a *App) fs(pt float64, bold bool) fontSpec {
	sz := int(math.RoundToEven(pt * 4 / 3.0 * a.scale))
	if sz < 7 {
		sz = 7
	}
	return fontSpec{face: fontUI, px: sz, bold: bold}
}

func detectScale() float64 {
	if v := strings.TrimSpace(os.Getenv("ICON_EXTRACT_SCALE")); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			return clampF(f, 1.0, 2.0)
		}
	}
	if pGetDpiForSystem.Find() == nil {
		if r, _, _ := pGetDpiForSystem.Call(); r >= 96 && r <= 480 {
			return clampF(float64(r)/96.0, 1.0, 2.0)
		}
	}
	if dc, _, _ := pGetDC.Call(0); dc != 0 {
		if dpi, _, _ := pGetDeviceCaps.Call(dc, 88); dpi >= 96 && dpi <= 480 {
			pReleaseDC.Call(0, dc)
			return clampF(float64(dpi)/96.0, 1.0, 2.0)
		}
		pReleaseDC.Call(0, dc)
	}
	return 1.0
}

func enableDPIAwareness() {
	if pSetProcessDpiAwarenessCtx.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 == -4
		if r, _, _ := pSetProcessDpiAwarenessCtx.Call(uintptr(0xFFFFFFFFFFFFFFFC)); r != 0 {
			return
		}
	}
	if pSetProcessDpiAwarenessShc.Find() == nil {
		if r, _, _ := pSetProcessDpiAwarenessShc.Call(2); int32(r) >= 0 {
			return
		}
	}
	if pSetProcessDPIAware.Find() == nil {
		pSetProcessDPIAware.Call()
	}
}

func newLayout(scale float64) layout {
	px := func(v float64) int { return evenRound(v * scale) }
	var l layout
	l.scale = scale
	l.winW, l.winH = px(540), px(340)
	l.titleH = px(36)
	l.previewX, l.previewY, l.previewW, l.previewH = px(16), px(44), px(256), px(256)
	l.colX = l.previewX + l.previewW + px(20)
	l.colW = l.winW - l.colX - px(20)
	l.chipCols = 4
	l.chipGap, l.chipR = px(8), px(7)
	l.chipW = (l.colW - (l.chipCols-1)*l.chipGap) / l.chipCols
	l.chipH = px(28)
	l.btnH, l.btnR, l.btnGap = px(34), px(9), px(6)
	l.halfW = (l.colW - l.btnGap) / 2
	l.extW = px(320)
	l.qrW = l.winW + l.extW
	l.exX = l.winW
	l.exPad = px(16)
	l.exCW = l.extW - 2*l.exPad
	l.qrFoldW, l.qrFoldGap = px(72), px(8)
	l.sliderH = px(24)
	l.blockH = l.btnH*2 + px(8) + px(14) + l.chipH*2 + px(8) + px(12) + px(16) + l.sliderH
	l.blockTop = l.previewY + (l.previewH-l.blockH)/2
	l.qrY = l.blockTop
	l.actY = l.qrY + l.btnH + px(8)
	l.chipRow1Y = l.actY + l.btnH + px(14)
	l.chipRow2Y = l.chipRow1Y + l.chipH + px(8)
	l.sliderLabelY = l.chipRow2Y + l.chipH + px(12)
	l.sliderY = l.sliderLabelY + px(16)
	for i := 0; i < 5; i++ {
		l.qrRowY[i] = l.qrY + evenRound(float64(l.sliderY+l.sliderH-l.qrY-l.btnH)*float64(i)/4.0)
	}
	l.statusY = px(310)
	l.ibtnW, l.ibtnH, l.ibtnStep, l.ibtnRight = px(28), px(26), px(32), px(14)
	return l
}

type rect struct{ x, y, w, h int }

func (r rect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func itoa(v int) string { return strconv.Itoa(v) }

func utf16Ptr(s string) *uint16 { return u16p(s) }

var _ = syscall.UTF16PtrFromString
