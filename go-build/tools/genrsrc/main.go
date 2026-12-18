// Command genrsrc generates the Windows COFF resource object
// (ico + manifest + version info) that Go's linker embeds into IcoPick.exe.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"unicode/utf16"

	"github.com/akavel/rsrc/binutil"
	"github.com/akavel/rsrc/coff"
	"github.com/akavel/rsrc/ico"
)

const (
	rtVersion   = 16
	langNeutral = 0x0409
)

type grpIconDir struct {
	ico.ICONDIR
	Entries []grpIconEntry
}

func (g grpIconDir) Size() int64 {
	n := 0
	if len(g.Entries) > 0 {
		n = len(g.Entries) * binary.Size(g.Entries[0])
	}
	return int64(binary.Size(g.ICONDIR) + n)
}

type grpIconEntry struct {
	ico.IconDirEntryCommon
	Id uint16
}

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

func utf16z(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 0, len(u)*2+2)
	for _, v := range u {
		out = append(out, byte(v), byte(v>>8))
	}
	return append(out, 0, 0)
}

// vblock builds a VS_VERSIONINFO-style block whose children start on a DWORD boundary.
func vblock(key string, value []byte, valueLen, typ uint16, children ...[]byte) []byte {
	b := make([]byte, 6)
	b = append(b, utf16z(key)...)
	b = pad4(b)
	b = append(b, value...)
	b = pad4(b)
	for _, ch := range children {
		b = append(b, ch...)
	}
	binary.LittleEndian.PutUint16(b[0:], uint16(len(b)))
	binary.LittleEndian.PutUint16(b[2:], valueLen)
	binary.LittleEndian.PutUint16(b[4:], typ)
	return b
}

func strBlock(key, val string) []byte {
	v := utf16z(val)
	return vblock(key, v, uint16(len(v)/2), 1)
}

func parseVersion(s string) ([4]uint16, error) {
	var out [4]uint16
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) < 2 || len(parts) > 4 {
		return out, fmt.Errorf("invalid version %q (want a.b[.c[.d]])", s)
	}
	for i, p := range parts {
		var n uint16
		if _, err := fmt.Sscanf(p, "%d", &n); err != nil {
			return out, fmt.Errorf("invalid version %q", s)
		}
		out[i] = n
	}
	return out, nil
}

func buildVersionInfo(ver [4]uint16, productName, fileDesc, originalName, internalName string) []byte {
	fi := make([]byte, 52)
	ms := uint32(ver[0])<<16 | uint32(ver[1])
	ls := uint32(ver[2])<<16 | uint32(ver[3])
	binary.LittleEndian.PutUint32(fi[0:], 0xFEEF04BD)
	binary.LittleEndian.PutUint32(fi[4:], 0x00010000)
	binary.LittleEndian.PutUint32(fi[8:], ms)
	binary.LittleEndian.PutUint32(fi[12:], ls)
	binary.LittleEndian.PutUint32(fi[16:], ms)
	binary.LittleEndian.PutUint32(fi[20:], ls)
	binary.LittleEndian.PutUint32(fi[24:], 0x3F)
	binary.LittleEndian.PutUint32(fi[32:], 0x00040004)
	binary.LittleEndian.PutUint32(fi[36:], 1)

	verStr := fmt.Sprintf("%d.%d.%d.%d", ver[0], ver[1], ver[2], ver[3])
	table := vblock(fmt.Sprintf("%04X04B0", langNeutral), nil, 0, 1,
		strBlock("CompanyName", productName),
		strBlock("FileDescription", fileDesc),
		strBlock("FileVersion", verStr),
		strBlock("InternalName", internalName),
		strBlock("LegalCopyright", "Copyright (c) IcoPick contributors"),
		strBlock("OriginalFilename", originalName),
		strBlock("ProductName", productName),
		strBlock("ProductVersion", verStr),
	)
	sfi := vblock("StringFileInfo", nil, 0, 1, table)
	translation := []byte{0x09, 0x04, 0xB0, 0x04}
	varInfo := vblock("VarFileInfo", nil, 0, 1, vblock("Translation", translation, 4, 0))
	return vblock("VS_VERSION_INFO", fi, 52, 0, sfi, varInfo)
}

func buildManifest() string {
	return "<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"yes\"?>\n" +
		"<assembly xmlns=\"urn:schemas-microsoft-com:asm.v1\" manifestVersion=\"1.0\">\n" +
		"  <compatibility xmlns=\"urn:schemas-microsoft-com:compatibility.v1\">\n" +
		"    <application>\n" +
		"      <supportedOS Id=\"{1f676c76-80e1-4239-95bb-83d0f6d0da78}\"/>\n" +
		"      <supportedOS Id=\"{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}\"/>\n" +
		"    </application>\n" +
		"  </compatibility>\n" +
		"  <application xmlns=\"urn:schemas-microsoft-com:asm.v3\">\n" +
		"    <windowsSettings>\n" +
		"      <dpiAware xmlns=\"http://schemas.microsoft.com/SMI/2005/WindowsSettings\">true/pm</dpiAware>\n" +
		"      <dpiAwareness xmlns=\"http://schemas.microsoft.com/SMI/2016/WindowsSettings\">PerMonitorV2, PerMonitor</dpiAwareness>\n" +
		"      <longPathAware xmlns=\"http://schemas.microsoft.com/SMI/2016/WindowsSettings\">true</longPathAware>\n" +
		"    </windowsSettings>\n" +
		"  </application>\n" +
		"</assembly>\n"
}

func writeCoff(c *coff.Coff, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := binutil.Writer{W: f}
	binutil.Walk(c, func(v reflect.Value, path string) error {
		if binutil.Plain(v.Kind()) {
			w.WriteLE(v.Interface())
			return nil
		}
		if vv, ok := v.Interface().(binutil.SizedReader); ok {
			w.WriteFromSized(vv)
			return binutil.WALK_SKIP
		}
		return nil
	})
	if w.Err != nil {
		return fmt.Errorf("write %s: %w", path, w.Err)
	}
	return nil
}

func addIcon(out *coff.Coff, icoPath string, newIconID func() uint16) error {
	data, err := os.ReadFile(icoPath)
	if err != nil {
		return err
	}
	icons, err := ico.DecodeHeaders(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if len(icons) == 0 {
		return fmt.Errorf("%s: no icon frames", icoPath)
	}
	group := grpIconDir{ICONDIR: ico.ICONDIR{Reserved: 0, Type: 1, Count: uint16(len(icons))}}
	for _, ic := range icons {
		if int64(ic.ImageOffset)+int64(ic.BytesInRes) > int64(len(data)) {
			return fmt.Errorf("%s: truncated icon frame", icoPath)
		}
		id := newIconID()
		frame := data[ic.ImageOffset : ic.ImageOffset+ic.BytesInRes]
		out.AddResource(coff.RT_ICON, id, readerFor(frame))
		group.Entries = append(group.Entries, grpIconEntry{ic.IconDirEntryCommon, id})
	}
	out.AddResource(coff.RT_GROUP_ICON, 1, group)
	return nil
}

// sliceReader is an in-memory byte blob that satisfies coff.Sizer and binutil.SizedReader.
type sliceReader struct {
	data []byte
	off  int
}

func readerFor(b []byte) *sliceReader { return &sliceReader{data: b} }

func (r *sliceReader) Read(p []byte) (int, error) {
	if r.off >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.off:])
	r.off += n
	return n, nil
}

func (r *sliceReader) Size() int64 { return int64(len(r.data)) }

func main() {
	icoPath := flag.String("ico", "assets/app.ico", "ICO file to embed")
	manifestPath := flag.String("manifest", "assets/app.manifest", "application manifest to embed")
	outPath := flag.String("out", "cmd/icopick/rsrc_windows_amd64.syso", "output COFF object")
	arch := flag.String("arch", "amd64", "target architecture")
	version := flag.String("version", "1.2.0.0", "file/product version")
	product := flag.String("product", "IcoPick", "ProductName / InternalName")
	desc := flag.String("desc", "IcoPick · 图标提取/生成器 · 二维码识别/生成器", "FileDescription")
	flag.Parse()

	ver, err := parseVersion(*version)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	manifest := buildManifest()
	if *manifestPath != "" {
		if b, err := os.ReadFile(*manifestPath); err == nil && len(b) > 0 {
			manifest = string(b)
		}
	}

	// Each resource type has its own ID space. Windows looks up the version,
	// manifest and main icon group by ID 1.
	lastIcon := uint16(1)
	newIconID := func() uint16 {
		lastIcon++
		return lastIcon
	}
	out := coff.NewRSRC()
	if err := out.Arch(*arch); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := addIcon(out, *icoPath, newIconID); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	verInfo := buildVersionInfo(ver, *product, *desc, *product+".exe", *product)
	out.AddResource(rtVersion, 1, readerFor(verInfo))
	out.AddResource(coff.RT_MANIFEST, 1, readerFor([]byte(manifest)))
	out.Freeze()
	if err := writeCoff(out, *outPath); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s (version %d.%d.%d.%d, %d bytes)\n", *outPath, ver[0], ver[1], ver[2], ver[3], mustSize(*outPath))
}

func mustSize(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return 0
}
