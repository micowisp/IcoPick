package engine

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"howett.net/plist"
)

func fixtureDir(t *testing.T) string {
	dir := filepath.Join("..", "..", "tests", "fixtures")
	if _, err := os.Stat(filepath.Join(dir, "demo_rect.svg")); err != nil {
		t.Fatalf("tests fixtures not present: %v", err)
	}
	return dir
}

func pngBytes(t *testing.T, size int, c color.NRGBA) []byte {
	t.Helper()
	img := NewRGBA(size, size)
	FillRect(img, 8, 8, size-16, size-16, c.R, c.G, c.B, c.A)
	return EncodePNG(img)
}

func writeZip(t *testing.T, path string, files map[string][]byte) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	adaptiveXML = `<?xml version="1.0" encoding="utf-8"?>
<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">
    <background android:drawable="@color/ic_launcher_background"/>
    <foreground android:drawable="@mipmap/ic_launcher_foreground"/>
</adaptive-icon>
`
	colorsXML = `<?xml version="1.0" encoding="utf-8"?>
<resources>
    <color name="ic_launcher_background">#FF2B6CF0</color>
</resources>
`
	manifestBytes = "\x03\x00\x08\x00" + "\x00\x00\x00\x00\x00\x00\x00\x00"
)

func TestDetectSVG(t *testing.T) {
	dir := fixtureDir(t)
	kind, err := DetectKind(filepath.Join(dir, "demo_rect.svg"))
	if err != nil || kind != "SVG" {
		t.Fatalf("detect svg: %v %v", kind, err)
	}
	if !LooksLikeSVG([]byte(`<?xml version="1.0"?><svg viewBox="0 0 1 1"></svg>`)) {
		t.Fatal("svg sniff failed")
	}
	if LooksLikeSVG([]byte(`<?xml?><manifest></manifest>`)) {
		t.Fatal("plain xml misdetected")
	}
}

func centerPixel(img *image.NRGBA) color.NRGBA {
	b := img.Bounds()
	return img.NRGBAAt(b.Dx()/2, b.Dy()/2)
}

func TestSVGExtract(t *testing.T) {
	dir := fixtureDir(t)
	res, err := ExtractIcon(filepath.Join(dir, "demo_rect.svg"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "SVG" || res.IsAppPackage() || res.Width != 100 || res.Height != 100 {
		t.Fatalf("unexpected result %+v", res)
	}
	for _, size := range SVGVariantSizes {
		v := res.NativeFor(size)
		if v == nil || maxSide(v) != size {
			t.Fatalf("missing variant %d", size)
		}
	}
	c := centerPixel(res.Image)
	if c.R != 232 || c.G != 17 || c.B != 35 {
		t.Fatalf("red mismatch: %+v", c)
	}
	iconRes, err := ExtractIcon(filepath.Join(dir, "demo_icon.svg"))
	if err != nil {
		t.Fatal(err)
	}
	if iconRes.Width != 192 && iconRes.Height != 192 {
		t.Fatalf("icon size: %dx%d", iconRes.Width, iconRes.Height)
	}
	st := centerPixel(iconRes.Image)
	if int(st.R)+int(st.G)+int(st.B) <= 600 {
		t.Fatalf("star center should be near white: %+v", st)
	}
	wide, err := ExtractIcon(filepath.Join(dir, "demo_wide.svg"))
	if err != nil {
		t.Fatal(err)
	}
	ratio := float64(wide.Width) / float64(wide.Height)
	if ratio < 1.95 || ratio > 2.05 {
		t.Fatalf("wide ratio %v", wide.Width/wide.Height)
	}
	if wide.NativeFor(256) == nil || maxSide(wide.NativeFor(256)) != 256 {
		t.Fatal("wide variant 256 missing")
	}
}

func TestSVGGradientColors(t *testing.T) {
	src := `<svg xmlns="http://www.w3.org/2000/svg" width="80" height="80" viewBox="0 0 80 80">
<defs>
<linearGradient id="caseGrad" x1="0%" y1="0%" x2="0%" y2="100%">
<stop offset="0%" stop-color="#FF0000"/>
<stop offset="100%" stop-color="#0000FF"/>
</linearGradient>
</defs>
<rect width="80" height="80" fill="url(#caseGrad)"/>
</svg>`
	img, err := RenderSVGText(src, 80)
	if err != nil {
		t.Fatal(err)
	}
	top := img.NRGBAAt(40, 4)
	bottom := img.NRGBAAt(40, 76)
	if top.R < 200 || top.B > 60 {
		t.Fatalf("gradient top mismatch: %+v", top)
	}
	if bottom.B < 200 || bottom.R > 60 {
		t.Fatalf("gradient bottom mismatch: %+v", bottom)
	}

	fade := `<svg xmlns="http://www.w3.org/2000/svg" width="80" height="80" viewBox="0 0 80 80">
<defs>
<linearGradient id="fadeGrad" x1="0%" y1="0%" x2="0%" y2="100%">
<stop offset="0%" stop-color="#00FF00" stop-opacity="0.8"/>
<stop offset="100%" stop-color="#00FF00" stop-opacity="0.2"/>
</linearGradient>
</defs>
<rect width="80" height="80" fill="url(#fadeGrad)"/>
</svg>`
	fimg, err := RenderSVGText(fade, 80)
	if err != nil {
		t.Fatal(err)
	}
	aTop := int(fimg.NRGBAAt(40, 10).A)
	aBottom := int(fimg.NRGBAAt(40, 70).A)
	if aTop < 170 || aTop > 205 || aBottom < 55 || aBottom > 90 || aTop <= aBottom {
		t.Fatalf("stop-opacity mismatch: top=%d bottom=%d", aTop, aBottom)
	}
}

func TestSVGZAndBytes(t *testing.T) {
	dir := fixtureDir(t)
	data, err := os.ReadFile(filepath.Join(dir, "demo_wide.svg"))
	if err != nil {
		t.Fatal(err)
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(data)
	zw.Close()
	p := filepath.Join(t.TempDir(), "demo_wide.svgz")
	os.WriteFile(p, gz.Bytes(), 0o644)
	if kind, err := DetectKind(p); err != nil || kind != "SVG" {
		t.Fatalf("svgz detect %v %v", kind, err)
	}
	res, err := ExtractIcon(p)
	if err != nil || res.Kind != "SVG" {
		t.Fatalf("svgz extract: %v", err)
	}
	rect, _ := os.ReadFile(filepath.Join(dir, "demo_rect.svg"))
	net, err := ExtractImageBytes(rect, "http://x/icon.svg")
	if err != nil || net.Kind != "SVG" || net.NativeFor(128) == nil {
		t.Fatalf("bytes svg: %v", err)
	}
	netGz, err := ExtractImageBytes(gz.Bytes(), "http://x/icon.svgz")
	if err != nil || netGz.Kind != "SVG" {
		t.Fatalf("bytes gzip svg: %v", err)
	}
}

func TestAPKFixtures(t *testing.T) {
	tmp := t.TempDir()
	legacy := filepath.Join(tmp, "demo_legacy.apk")
	files := map[string][]byte{
		"AndroidManifest.xml":                      []byte(manifestBytes),
		"classes.dex":                              []byte("dex\n035\x00"),
		"res/mipmap-mdpi/ic_launcher.png":          pngBytes(t, 48, color.NRGBA{60, 120, 200, 255}),
		"res/mipmap-xhdpi/ic_launcher.png":         pngBytes(t, 96, color.NRGBA{60, 120, 200, 255}),
		"res/mipmap-xxxhdpi/ic_launcher.png":       pngBytes(t, 192, color.NRGBA{60, 120, 200, 255}),
		"res/mipmap-xxxhdpi/ic_launcher_round.png": pngBytes(t, 192, color.NRGBA{20, 60, 140, 255}),
		"res/drawable-xhdpi/splash_banner.png":     pngBytes(t, 256, color.NRGBA{240, 240, 240, 255}),
	}
	writeZip(t, legacy, files)
	res, err := ExtractIcon(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "APK" || maxSide(res.Image) != 192 {
		t.Fatalf("legacy apk: kind=%s size=%dx%d src=%s", res.Kind, res.Width, res.Height, res.Source)
	}
	if res.NativeFor(96) == nil || res.NativeFor(48) == nil {
		t.Fatalf("missing variants, have %v", res.NativeSizes())
	}
	if len(res.NativeSizes()) < 2 {
		t.Fatalf("expected multiple variants, got %v", res.NativeSizes())
	}

	adaptive := filepath.Join(tmp, "demo_adaptive.apk")
	writeZip(t, adaptive, map[string][]byte{
		"AndroidManifest.xml":                           []byte(manifestBytes),
		"res/mipmap-anydpi-v26/ic_launcher.xml":         []byte(adaptiveXML),
		"res/values/colors.xml":                         []byte(colorsXML),
		"res/mipmap-xxxhdpi/ic_launcher_foreground.png": pngBytes(t, 432, color.NRGBA{255, 255, 255, 255}),
		"res/mipmap-xxxhdpi/ic_launcher.png":            pngBytes(t, 192, color.NRGBA{30, 30, 30, 255}),
	})
	ares, err := ExtractIcon(adaptive)
	if err != nil {
		t.Fatal(err)
	}
	if ares.Kind != "APK" || ares.Image == nil {
		t.Fatalf("adaptive apk failed: %+v", ares)
	}
	t.Logf("adaptive: %dx%d src=%s", ares.Width, ares.Height, ares.Source)

	xapk := filepath.Join(tmp, "demo_bundle.xapk")
	legacyData, _ := os.ReadFile(legacy)
	writeZip(t, xapk, map[string][]byte{
		"com.demo.app.apk": legacyData,
		"manifest.json":    []byte(`{"package_name":"com.demo.app"}`),
	})
	xres, err := ExtractIcon(xapk)
	if err != nil {
		t.Fatal(err)
	}
	if xres.Kind != "APK" || maxSide(xres.Image) != 192 || !bytes.Contains([]byte(xres.Source), []byte("com.demo.app.apk")) {
		t.Fatalf("xapk: %s %dx%d %s", xres.Kind, xres.Width, xres.Height, xres.Source)
	}
}

func TestIPAFixture(t *testing.T) {
	tmp := t.TempDir()
	ipa := filepath.Join(tmp, "demo.ipa")
	pl := map[string]any{
		"CFBundleIdentifier": "com.demo.app",
		"CFBundleName":       "Demo",
		"CFBundleIconName":   "AppIcon",
		"CFBundleIcons": map[string]any{
			"CFBundlePrimaryIcon": map[string]any{
				"CFBundleIconFiles": []string{"AppIcon60x60"},
				"CFBundleIconName":  "AppIcon",
			},
		},
	}
	plistData, err := plist.Marshal(pl, plist.BinaryFormat)
	if err != nil {
		t.Fatal(err)
	}
	writeZip(t, ipa, map[string][]byte{
		"Payload/Demo.app/Info.plist":               plistData,
		"Payload/Demo.app/Demo":                     []byte("\xcf\xfa\xed\xfe"),
		"Payload/Demo.app/AppIcon60x60@2x.png":      pngBytes(t, 120, color.NRGBA{200, 60, 60, 255}),
		"Payload/Demo.app/AppIcon60x60@3x.png":      pngBytes(t, 180, color.NRGBA{200, 60, 60, 255}),
		"Payload/Demo.app/AppIcon76x76@2x~ipad.png": pngBytes(t, 152, color.NRGBA{200, 60, 60, 255}),
	})
	res, err := ExtractIcon(ipa)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "IPA" || maxSide(res.Image) != 180 {
		t.Fatalf("ipa: kind=%s %dx%d src=%s", res.Kind, res.Width, res.Height, res.Source)
	}
	if res.NativeFor(120) == nil || res.NativeFor(180) == nil {
		t.Fatalf("ipa variants: %v", res.NativeSizes())
	}
	info := ReadAppInfo(ipa)
	if info.Kind != "IPA" || info.Name != "Demo" {
		t.Fatalf("ipa info: %+v", info)
	}
	t.Logf("ipa info fields: %v", info.Fields)
}

func TestICORoundTrip(t *testing.T) {
	tmp := t.TempDir()
	src := NewRGBA(192, 192)
	FillRect(src, 16, 16, 160, 160, 10, 200, 30, 255)
	icoData := EncodeICO(src)
	p := filepath.Join(tmp, "t.ico")
	os.WriteFile(p, icoData, 0o644)
	res, err := ExtractIcon(p)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "ICO" || res.Width != 192 || res.Height != 192 {
		t.Fatalf("ico: %s %dx%d", res.Kind, res.Width, res.Height)
	}
	c := res.Image.NRGBAAt(100, 100)
	if c.R != 10 || c.G != 200 || c.B != 30 || c.A != 255 {
		t.Fatalf("ico pixel %+v", c)
	}
}

func TestPEAndImage(t *testing.T) {
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "notepad.exe")
	if _, err := os.Stat(exe); err != nil {
		t.Skip("no notepad.exe")
	}
	res, err := ExtractIcon(exe)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "EXE" || res.Image == nil {
		t.Fatalf("pe: %+v", res)
	}
	t.Logf("notepad: %dx%d variants=%v src=%s", res.Width, res.Height, res.NativeSizes(), res.Source)
	info := ReadAppInfo(exe)
	if info.Kind != "EXE" {
		t.Fatalf("exe info kind %s", info.Kind)
	}
	t.Logf("exe info: name=%s fields=%v", info.Name, info.Fields)

	tmp := t.TempDir()
	jpgPath := filepath.Join(tmp, "photo.jpg")
	img := NewRGBA(64, 48)
	FillRect(img, 0, 0, 64, 48, 100, 150, 200, 255)
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, img, nil); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(jpgPath, jb.Bytes(), 0o644)
	jres, err := ExtractIcon(jpgPath)
	if err != nil {
		t.Fatal(err)
	}
	if jres.Kind != "IMAGE" || jres.Width != 64 || jres.Height != 48 {
		t.Fatalf("jpeg: %s %dx%d", jres.Kind, jres.Width, jres.Height)
	}
}

func TestRepeatedPEImport(t *testing.T) {
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "notepad.exe")
	if _, err := os.Stat(exe); err != nil {
		t.Skip("no notepad.exe")
	}
	for i := 0; i < 25; i++ {
		res, err := ExtractIcon(exe)
		if err != nil || res.Kind != "EXE" || res.Image == nil {
			t.Fatalf("iter %d: %+v %v", i, res, err)
		}
	}
}

func TestAPKInfo(t *testing.T) {
	// Build a minimal ARSC-based APK is out of scope; test plain-text manifest fallback.
	tmp := t.TempDir()
	apk := filepath.Join(tmp, "text.apk")
	writeZip(t, apk, map[string][]byte{
		"AndroidManifest.xml": []byte(`<?xml version="1.0" encoding="utf-8"?>
<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="com.demo.text" android:versionCode="7" android:versionName="1.2.3">
  <uses-sdk android:minSdkVersion="21" android:targetSdkVersion="33"/>
  <uses-permission android:name="android.permission.INTERNET"/>
  <application android:label="TextDemo" android:icon="@mipmap/ic_launcher">
    <activity android:name=".MainActivity">
      <intent-filter>
        <action android:name="android.intent.action.MAIN"/>
        <category android:name="android.intent.category.LAUNCHER"/>
      </intent-filter>
    </activity>
  </application>
</manifest>`),
		"META-INF/CERT.RSA":                  []byte("sig"),
		"lib/arm64-v8a/libfoo.so":            []byte("x"),
		"lib/armeabi-v7a/libfoo.so":          []byte("x"),
		"classes.dex":                        []byte("x"),
		"classes2.dex":                       []byte("x"),
		"res/mipmap-xxxhdpi/ic_launcher.png": pngBytes(t, 192, color.NRGBA{1, 2, 3, 255}),
	})
	info := ReadAppInfo(apk)
	got := map[string]string{}
	for _, f := range info.Fields {
		got[f.Label] = f.Value
	}
	if got["包名"] != "com.demo.text" || got["应用名"] != "TextDemo" || got["版本"] != "1.2.3" ||
		got["版本号"] != "7" || got["最低 SDK"] != "21" || got["目标 SDK"] != "33" ||
		got["权限"] != "1 项" || got["入口 Activity"] != ".MainActivity" ||
		got["签名方案"] != "v1" || got["DEX / ABI"] != "2 个 / arm64-v8a, armeabi-v7a" {
		t.Fatalf("apk info mismatch: %v", got)
	}
	if info.Name != "TextDemo" {
		t.Fatalf("name %s", info.Name)
	}
	// sanity check binary helper on signing block (no block here)
	if apkHasSigningBlock(apk) {
		t.Fatal("unexpected signing block")
	}
	_ = binary.LittleEndian
}
