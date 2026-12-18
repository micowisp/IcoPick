package qr

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"icopick/internal/engine"
)

func TestRoundTrip(t *testing.T) {
	text := "https://github.com/micowisp/IcoPick"
	img, err := MakeImage(text, Options{Target: 240, Border: 2, ECC: "M"})
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 240 || img.Bounds().Dy() != 240 {
		t.Fatalf("size %v", img.Bounds())
	}
	got, err := Decode(img)
	if err != nil || len(got) == 0 || got[0].Text != text {
		t.Fatalf("decode roundtrip: %v %v", got, err)
	}
}

func TestSmallAndTransparent(t *testing.T) {
	img, err := MakeImage("hello", Options{Target: 50, Border: 0, ECC: "H", Transparent: true, BG: "#ff0000"})
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 50 {
		t.Fatalf("size %v", img.Bounds())
	}
	hasClear, hasOpaque := false, false
	for y := 0; y < 50; y++ {
		for x := 0; x < 50; x++ {
			if img.NRGBAAt(x, y).A == 0 {
				hasClear = true
			} else {
				hasOpaque = true
			}
		}
	}
	if !hasClear || !hasOpaque {
		t.Fatalf("expected transparent background and opaque modules (clear=%v opaque=%v)", hasClear, hasOpaque)
	}
	got, err := Decode(img)
	if err == nil && len(got) > 0 && got[0].Text != "hello" {
		t.Fatalf("decode got %q", got[0].Text)
	}
}

func TestLogoAndSVG(t *testing.T) {
	logo := engine.NewRGBA(64, 64)
	engine.FillRect(logo, 0, 0, 64, 64, 200, 30, 30, 255)
	img, err := MakeImage("logo test", Options{Target: 300, Border: 4, ECC: "H", Logo: logo})
	if err != nil {
		t.Fatal(err)
	}
	cx := img.NRGBAAt(150, 150)
	if cx.A != 255 || cx.R < 150 {
		t.Fatalf("logo center not drawn: %+v", cx)
	}
	svg, err := MakeSVG("logo test", Options{Target: 300, Border: 4, ECC: "H"}, engine.EncodePNG(logo))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(svg, `<svg xmlns="http://www.w3.org/2000/svg"`) || !strings.Contains(svg, `viewBox="0 0 300 300"`) || !strings.Contains(svg, `data:image/png;base64,`) {
		t.Fatalf("svg head: %s", svg[:200])
	}
	svg2, err := MakeSVG("hello", Options{Target: 120, Border: 0, ECC: "L", Transparent: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(svg2, `<rect width="120"`) {
		t.Fatal("transparent svg should not draw background rect")
	}
	_ = color.NRGBA{}
}

func firstText(hits []Detected) string {
	if len(hits) == 0 {
		return ""
	}
	return hits[0].Text
}

func TestDecodeTransparent(t *testing.T) {
	img, err := MakeImage("transparent-qr", Options{Target: 220, Border: 2, ECC: "M", Transparent: true})
	if err != nil {
		t.Fatal(err)
	}
	hits, err := Decode(img)
	if err != nil || firstText(hits) != "transparent-qr" {
		t.Fatalf("decode transparent: %+v %v", hits, err)
	}
}

func TestDecodeNoQRCode(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 2), uint8(y * 3), 120, 255})
		}
	}
	hits, err := Decode(img)
	if err != nil || len(hits) != 0 {
		t.Fatalf("expected no hits, got %+v %v", hits, err)
	}
	if hits, err := Decode(nil); err != nil || len(hits) != 0 {
		t.Fatalf("nil decode: %+v %v", hits, err)
	}
}

func TestScanVariantsSizes(t *testing.T) {
	mk := func(w, h int) *image.NRGBA { return image.NewNRGBA(image.Rect(0, 0, w, h)) }
	if v := scanVariants(mk(400, 400)); len(v) != 1 {
		t.Fatalf("400px variants = %d", len(v))
	}
	v := scanVariants(mk(100, 100))
	if len(v) != 2 || v[1].Bounds().Dx() != 300 || v[1].Bounds().Dy() != 300 {
		t.Fatalf("100px variants = %d", len(v))
	}
	v = scanVariants(mk(80, 60))
	if len(v) != 2 || v[1].Bounds().Dx() != 240 || v[1].Bounds().Dy() != 180 {
		t.Fatalf("80px variants = %d", len(v))
	}
	v = scanVariants(mk(1600, 800))
	if len(v) != 2 || v[0].Bounds().Dx() != 1000 || v[0].Bounds().Dy() != 500 || v[1].Bounds().Dx() != 1600 {
		t.Fatalf("1600px variants = %d", len(v))
	}
	v = scanVariants(mk(3000, 4000))
	if len(v) != 2 || v[0].Bounds().Dx() != 750 || v[0].Bounds().Dy() != 1000 ||
		v[1].Bounds().Dx() != 1200 || v[1].Bounds().Dy() != 1600 {
		t.Fatalf("3000px variants = %d", len(v))
	}
}

func TestDecodeInverted(t *testing.T) {
	img, err := MakeImage("inverted-42", Options{Target: 240, Border: 4, ECC: "M"})
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	inv := image.NewNRGBA(b)
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := img.NRGBAAt(x, y)
			inv.SetNRGBA(x, y, color.NRGBA{R: 255 - c.R, G: 255 - c.G, B: 255 - c.B, A: 255})
		}
	}
	hits, err := Decode(inv)
	if err != nil || firstText(hits) != "inverted-42" {
		t.Fatalf("decode inverted: %+v %v", hits, err)
	}
}

func TestDecodeJPEGNoise(t *testing.T) {
	img, err := MakeImage("jpeg-77", Options{Target: 260, Border: 2, ECC: "Q"})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 55}); err != nil {
		t.Fatal(err)
	}
	dec, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	hits, err := Decode(dec)
	if err != nil || firstText(hits) != "jpeg-77" {
		t.Fatalf("decode jpeg: %+v %v", hits, err)
	}
}

func TestDecodeTinyQR(t *testing.T) {
	for _, target := range []int{60, 80, 120} {
		img, err := MakeImage("tiny", Options{Target: target, Border: 0, ECC: "L"})
		if err != nil {
			t.Fatal(err)
		}
		hits, err := Decode(img)
		if err != nil || firstText(hits) != "tiny" {
			t.Fatalf("decode target=%d: %+v %v", target, hits, err)
		}
	}
}

func TestDecodePastedScreenshot(t *testing.T) {
	qrImg, err := MakeImage("https://github.com/micowisp/IcoPick", Options{Target: 180, Border: 2, ECC: "M"})
	if err != nil {
		t.Fatal(err)
	}
	shot := image.NewNRGBA(image.Rect(0, 0, 1280, 720))
	for y := 0; y < 720; y++ {
		for x := 0; x < 1280; x++ {
			shot.SetNRGBA(x, y, color.NRGBA{uint8(20 + x%40), uint8(24 + y%32), 32, 255})
		}
	}
	b := qrImg.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			shot.SetNRGBA(500+x, 300+y, qrImg.NRGBAAt(x, y))
		}
	}
	hits, err := Decode(shot)
	if err != nil || firstText(hits) != "https://github.com/micowisp/IcoPick" {
		t.Fatalf("decode screenshot: %+v %v", hits, err)
	}
}

func TestDecodeLargePhoto(t *testing.T) {
	qrImg, err := MakeImage("large-photo-88", Options{Target: 400, Border: 2, ECC: "M"})
	if err != nil {
		t.Fatal(err)
	}
	photo := image.NewNRGBA(image.Rect(0, 0, 3000, 4000))
	for i := 0; i < len(photo.Pix); i += 4 {
		photo.Pix[i], photo.Pix[i+1], photo.Pix[i+2], photo.Pix[i+3] = 236, 238, 240, 255
	}
	b := qrImg.Bounds()
	ox, oy := 1300, 1800
	for y := 0; y < b.Dy(); y++ {
		srow := y * qrImg.Stride
		drow := (oy+y)*photo.Stride + ox*4
		copy(photo.Pix[drow:drow+b.Dx()*4], qrImg.Pix[srow:srow+b.Dx()*4])
	}
	hits, err := Decode(photo)
	if err != nil || firstText(hits) != "large-photo-88" {
		t.Fatalf("decode large photo: %+v %v", hits, err)
	}
}
