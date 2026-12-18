package engine

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var (
	imageExts   = map[string]bool{".png": true, ".webp": true, ".jpg": true, ".jpeg": true, ".bmp": true, ".tif": true, ".tiff": true, ".jfif": true, ".jpe": true}
	svgExts     = map[string]bool{".svg": true, ".svgz": true}
	peExts      = map[string]bool{".exe": true, ".dll": true}
	archiveExts = map[string]bool{".apk": true, ".apks": true, ".xapk": true, ".apkm": true, ".ipa": true}
	msiExts     = map[string]bool{".msi": true}
	blockedExts = map[string]bool{".gif": true, ".scr": true, ".cpl": true, ".ocx": true, ".mun": true, ".pyd": true, ".sys": true, ".efi": true}
)

// DetectKind sniffs the file type of path.
func DetectKind(path string) (string, error) {
	ext := extLower(path)
	f, err := os.Open(path)
	if err != nil {
		return "", newErr("文件无法读取：%v", err)
	}
	buf := make([]byte, 4096)
	n, _ := io.ReadFull(f, buf)
	f.Close()
	sniff := buf[:n]
	head := sniff
	if len(head) > 8 {
		head = head[:8]
	}

	if blockedExts[ext] {
		return "", newErr("不支持的格式：%s", ext)
	}
	if svgExts[ext] {
		return "SVG", nil
	}
	if len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b {
		if raw, err := gzReadAll(sniff); err == nil {
			sniff = raw
		}
	}
	if LooksLikeSVG(sniff) {
		return "SVG", nil
	}
	if len(head) >= 8 && bytes.Equal(head[:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
		return "MSI", nil
	}
	if len(head) >= 2 && head[0] == 'M' && head[1] == 'Z' {
		if ext == ".dll" {
			return "DLL", nil
		}
		return "EXE", nil
	}
	if len(head) >= 4 && bytes.Equal(head[:4], []byte("PK\x03\x04")) {
		rc, err := zip.OpenReader(path)
		if err != nil {
			return "", newErr("压缩包已损坏或不是标准 ZIP")
		}
		names := make([]string, 0, len(rc.File))
		for _, zf := range rc.File {
			names = append(names, zf.Name)
		}
		rc.Close()
		for _, n := range names {
			if n == "AndroidManifest.xml" || strings.HasSuffix(n, "/AndroidManifest.xml") {
				return "APK", nil
			}
		}
		for _, n := range names {
			if strings.HasPrefix(n, "Payload/") || strings.Contains(n, "/Payload/") {
				return "IPA", nil
			}
		}
		for _, n := range names {
			if strings.HasSuffix(strings.ToLower(n), ".apk") {
				return "APK", nil
			}
		}
		if ext == ".ipa" {
			return "IPA", nil
		}
		return "", newErr("普通 ZIP 包：未找到 AndroidManifest.xml 或 Payload/ 目录")
	}
	if msiExts[ext] {
		return "MSI", nil
	}
	if ext == ".ico" {
		return "ICO", nil
	}
	if peExts[ext] {
		if ext == ".dll" {
			return "DLL", nil
		}
		return "EXE", nil
	}
	if archiveExts[ext] {
		if ext == ".ipa" {
			return "IPA", nil
		}
		return "APK", nil
	}
	if imageExts[ext] {
		return "IMAGE", nil
	}
	if blockedExts[ext] || (len(head) >= 4 && bytes.Equal(head[:4], []byte("GIF8"))) {
		if ext == "" {
			ext = "gif"
		}
		return "", newErr("不支持的格式：%s", ext)
	}
	if data, err := os.ReadFile(path); err == nil {
		if img := DecodeImage(data); img != nil {
			return "IMAGE", nil
		}
	}
	extLabel := ext
	if extLabel == "" {
		extLabel = "无扩展名"
	}
	return "", newErr("不支持的文件格式：%s", extLabel)
}

func gzReadAll(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

// ExtractIcon extracts the icon from any supported file type.
func ExtractIcon(path string) (*IconResult, error) {
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	st, serr := os.Stat(path)
	if serr != nil || st.IsDir() {
		return nil, newErr("文件不存在")
	}
	kind, err := DetectKind(path)
	if err != nil {
		return nil, err
	}
	var img *image.NRGBA
	var variants []*image.NRGBA
	var src string
	switch kind {
	case "APK":
		img, variants, src, err = ExtractAPK(path)
	case "IPA":
		img, variants, src, err = ExtractIPA(path)
	case "ICO":
		img, variants, src, err = ExtractICO(path)
	case "MSI":
		img, variants, src, err = ExtractMSI(path)
	case "SVG":
		img, variants, src, err = ExtractSVG(path)
	case "IMAGE":
		img, variants, src, err = extractImage(path)
	default:
		img, variants, src, err = extractPEIcon(path)
	}
	if err != nil {
		return nil, err
	}
	if img == nil {
		return nil, newErr("没有在该文件中找到图标资源")
	}
	return newIconResult(img, kind, src, variants), nil
}

func extractImage(path string) (*image.NRGBA, []*image.NRGBA, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, "", newErr("图片无法解码：%v", err)
	}
	img := DecodeImageFile(data)
	if img == nil {
		return nil, nil, "", newErr("图片无法解码：不是受支持的图片或文件已损坏")
	}
	return img, []*image.NRGBA{img}, basename(path), nil
}

// ExtractImageBytes decodes image bytes from network or drag-drop, SVG included.
func ExtractImageBytes(data []byte, sourceName string) (*IconResult, error) {
	if sourceName == "" {
		sourceName = "网络图片"
	}
	if len(data) == 0 {
		return nil, newErr("图片数据为空")
	}
	sniff := data
	if len(sniff) > 4096 {
		sniff = sniff[:4096]
	}
	if len(sniff) >= 2 && sniff[0] == 0x1f && sniff[1] == 0x8b {
		if raw, err := gzReadAll(sniff); err == nil {
			sniff = raw
		}
	}
	if LooksLikeSVG(sniff) {
		img, variants, err := ExtractSVGBytes(data)
		if err != nil {
			return nil, newErr("SVG 渲染失败：%v", err)
		}
		return newIconResult(img, "SVG", sourceName, variants), nil
	}
	img := DecodeImageFile(data)
	if img == nil {
		return nil, newErr("图片无法解码：可能不是图片或已损坏")
	}
	return newIconResult(img, "IMAGE", sourceName, []*image.NRGBA{img}), nil
}
