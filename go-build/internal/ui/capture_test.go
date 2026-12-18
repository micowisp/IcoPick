package ui

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"testing"

	"icopick/assets"
	"icopick/internal/qr"
)

func TestComputeCaptureRectDirections(t *testing.T) {
	type tc struct {
		name           string
		ax, ay, mx, my int
		vx, vy, vw, vh int
		x1, y1, x2, y2 int
	}
	table := []tc{
		{"down-right", 100, 100, 160, 140, 0, 0, 800, 600, 100, 100, 160, 160},
		{"up-left", 500, 500, 450, 420, 0, 0, 800, 600, 420, 420, 500, 500},
		{"down-left", 500, 100, 470, 180, 0, 0, 800, 600, 420, 100, 500, 180},
		{"up-right", 100, 500, 180, 470, 0, 0, 800, 600, 100, 420, 180, 500},
		{"clamp-right", 700, 100, 900, 300, 0, 0, 800, 600, 700, 100, 800, 200},
		{"clamp-top-left", 50, 50, -100, -100, 0, 0, 800, 600, 0, 0, 50, 50},
		{"negative-origin", -1900, 100, -1830, 170, -1920, 0, 3840, 1080, -1900, 100, -1830, 170},
		{"zero-drag", 10, 20, 10, 20, 0, 0, 800, 600, 10, 20, 10, 20},
		{"diagonal-dominant-x", 100, 100, 300, 150, 0, 0, 800, 600, 100, 100, 300, 300},
		{"diagonal-dominant-y", 100, 100, 150, 350, 0, 0, 800, 600, 100, 100, 350, 350},
	}
	for _, c := range table {
		x1, y1, x2, y2 := computeCaptureRect(c.ax, c.ay, c.mx, c.my, c.vx, c.vy, c.vw, c.vh)
		if x1 != c.x1 || y1 != c.y1 || x2 != c.x2 || y2 != c.y2 {
			t.Errorf("%s: got (%d,%d)-(%d,%d) want (%d,%d)-(%d,%d)", c.name, x1, y1, x2, y2, c.x1, c.y1, c.x2, c.y2)
		}
		if x2-x1 != y2-y1 {
			t.Errorf("%s: selection not square: %dx%d", c.name, x2-x1, y2-y1)
		}
		if x1 < c.vx || y1 < c.vy || x2 > c.vx+c.vw || y2 > c.vy+c.vh {
			t.Errorf("%s: selection outside virtual screen", c.name)
		}
	}
}

func TestCropSnapshotDecodesQRAllDragDirections(t *testing.T) {
	qrImg, err := qr.MakeImage("screen-test-77", qr.Options{Target: 200, Border: 2, ECC: "M"})
	if err != nil {
		t.Fatal(err)
	}
	const vw, vh = 800, 600
	snap := image.NewNRGBA(image.Rect(0, 0, vw, vh))
	for y := 0; y < vh; y++ {
		for x := 0; x < vw; x++ {
			o := y*snap.Stride + x*4
			snap.Pix[o] = uint8(40 + (x*3+y)%120)
			snap.Pix[o+1] = uint8(50 + (y*2)%100)
			snap.Pix[o+2] = uint8(60 + (x+y)%80)
			snap.Pix[o+3] = 255
		}
	}
	qb := qrImg.Bounds()
	for y := 0; y < qb.Dy(); y++ {
		for x := 0; x < qb.Dx(); x++ {
			so := qrImg.PixOffset(x, y)
			do := snap.PixOffset(300+x, 200+y)
			copy(snap.Pix[do:do+4], qrImg.Pix[so:so+4])
		}
	}
	drags := [][4]int{
		{300, 200, 500, 400}, // down-right
		{500, 200, 300, 400}, // down-left
		{500, 400, 300, 200}, // up-left
		{300, 400, 500, 200}, // up-right
	}
	for i, d := range drags {
		x1, y1, x2, y2 := computeCaptureRect(d[0], d[1], d[2], d[3], 0, 0, vw, vh)
		if x2-x1 != 200 || y2-y1 != 200 {
			t.Fatalf("drag %d rect = (%d,%d)-(%d,%d)", i, x1, y1, x2, y2)
		}
		crop := cropNRGBA(snap, x1, y1, x2-x1, y2-y1)
		hits, err := qr.Decode(crop)
		if err != nil {
			t.Fatalf("drag %d decode error: %v", i, err)
		}
		if len(hits) == 0 || hits[0].Text != "screen-test-77" {
			t.Fatalf("drag %d decode = %+v", i, hits)
		}
	}
}

func TestCropNRGBAOutOfBounds(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	for i := 0; i < 10; i++ {
		src.SetNRGBA(i, i, color.NRGBA{200, 10, 20, 255})
	}
	out := cropNRGBA(src, -4, -4, 8, 8)
	if out == nil || out.Bounds().Dx() != 8 || out.Bounds().Dy() != 8 {
		t.Fatalf("bad crop %v", out)
	}
	if out.NRGBAAt(0, 0).A != 0 || out.NRGBAAt(3, 3).A != 0 {
		t.Fatal("outside area should stay transparent")
	}
	if out.NRGBAAt(4, 4).R != 200 || out.NRGBAAt(4, 4).A != 255 {
		t.Fatalf("in-range pixel wrong: %+v", out.NRGBAAt(4, 4))
	}
	if cropNRGBA(nil, 0, 0, 4, 4) != nil || cropNRGBA(src, 0, 0, 0, 4) != nil {
		t.Fatal("invalid crop should return nil")
	}
}

func icoFrame(data []byte, wantWidth int) []byte {
	if len(data) < 6 {
		return nil
	}
	cnt := int(binary.LittleEndian.Uint16(data[4:6]))
	for i := 0; i < cnt; i++ {
		off := 6 + i*16
		if off+16 > len(data) {
			break
		}
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		if w != wantWidth {
			continue
		}
		sz := int(binary.LittleEndian.Uint32(data[off+8:]))
		fo := int(binary.LittleEndian.Uint32(data[off+12:]))
		if fo+sz <= len(data) {
			return data[fo : fo+sz]
		}
	}
	return nil
}

func TestPickIconFrameSizes(t *testing.T) {
	data := assets.AppICO
	for _, exact := range []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256} {
		got := pickIconFrame(data, exact)
		want := icoFrame(data, exact)
		if want == nil || !bytes.Equal(got, want) {
			t.Errorf("exact %d: did not pick matching frame", exact)
		}
	}
	// Between frames: smallest larger wins.
	if got, want := pickIconFrame(data, 30), icoFrame(data, 32); !bytes.Equal(got, want) {
		t.Error("cx=30 should pick 32px frame")
	}
	if got, want := pickIconFrame(data, 70), icoFrame(data, 96); !bytes.Equal(got, want) {
		t.Error("cx=70 should pick 96px frame")
	}
	// Smaller than all: smallest frame.
	if got, want := pickIconFrame(data, 8), icoFrame(data, 16); !bytes.Equal(got, want) {
		t.Error("cx=8 should pick 16px frame")
	}
	// Larger than all: largest frame.
	if got, want := pickIconFrame(data, 300), icoFrame(data, 256); !bytes.Equal(got, want) {
		t.Error("cx=300 should pick 256px frame")
	}
	if pickIconFrame(data, 0) != nil || pickIconFrame(nil, 32) != nil {
		t.Error("invalid input should return nil")
	}
}

func TestAppVersionIs12(t *testing.T) {
	if appVersion != "1.2" {
		t.Fatalf("appVersion = %q, want 1.2", appVersion)
	}
	if !bytes.Contains([]byte(appTitle), []byte("IcoPick")) {
		t.Fatalf("unexpected title %q", appTitle)
	}
}
