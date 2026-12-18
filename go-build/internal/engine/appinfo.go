package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
)

// InfoField is one label/value row in the app info panel.
type InfoField struct {
	Label string
	Value string
}

// AppInfo is the metadata shown in the attached app info bar.
type AppInfo struct {
	Kind   string
	Name   string
	Fields []InfoField
}

func fmtSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.2f MB", float64(n)/1024/1024)
}

func shaShort(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "—"
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "—"
	}
	s := hex.EncodeToString(h.Sum(nil))
	if len(s) > 16 {
		s = s[:16]
	}
	return s + "…"
}

// ReadAppInfo reads displayable metadata of an APK / IPA / EXE / DLL / MSI.
func ReadAppInfo(path string) *AppInfo {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	kind, err := DetectKind(path)
	if err != nil {
		kind = strings.ToUpper(strings.TrimPrefix(extLower(path), "."))
		if kind == "" {
			kind = "APP"
		}
	}
	sizeS := "—"
	if n, err := fileSize(path); err == nil {
		sizeS = fmtSize(n)
	}
	base := []InfoField{{"文件大小", sizeS}, {"SHA-256", shaShort(path)}}
	var fields []InfoField
	name := basename(path)
	func() {
		defer func() {
			if r := recover(); r != nil {
				fields = []InfoField{{"解析状态", "部分信息不可用（解析失败）"}}
			}
		}()
		switch kind {
		case "APK":
			fields, name = apkInfo(path)
		case "IPA":
			fields, name = ipaInfo(path)
		case "MSI":
			var e error
			fields, name, e = msiInfo(path)
			if e != nil {
				panic(e)
			}
		case "EXE", "DLL":
			fields, name = exeInfo(path)
		default:
			fields = []InfoField{{"类型", kind}}
		}
	}()
	return &AppInfo{Kind: kind, Name: name, Fields: append(fields, base...)}
}

func apkHasSigningBlock(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	size := st.Size()
	tailLen := int64(65557)
	if tailLen > size {
		tailLen = size
	}
	if tailLen < 22 {
		return false
	}
	buf := make([]byte, tailLen)
	if _, err := f.ReadAt(buf, size-tailLen); err != nil {
		return false
	}
	idx := bytes.LastIndex(buf, []byte("PK\x05\x06"))
	if idx < 0 || idx+22 > len(buf) {
		return false
	}
	cd := int64(binary.LittleEndian.Uint32(buf[idx+16 : idx+20]))
	if cd < 32 {
		return false
	}
	tail := make([]byte, 24)
	if _, err := f.ReadAt(tail, cd-24); err != nil {
		return false
	}
	return string(tail[8:]) == "APK Sig Block 42"
}

var infoRidRe = regexp.MustCompile(`^@?0x([0-9a-fA-F]{6,8})$`)
var dexNameRe = regexp.MustCompile(`^classes\d*\.dex$`)

func resolveText(table *ArscTable, value string) string {
	if table == nil || value == "" {
		return value
	}
	m := infoRidRe.FindStringSubmatch(value)
	if m == nil {
		return value
	}
	var rid uint64
	for _, ch := range m[1] {
		rid <<= 4
		switch {
		case ch >= '0' && ch <= '9':
			rid |= uint64(ch - '0')
		case ch >= 'a' && ch <= 'f':
			rid |= uint64(ch-'a') + 10
		case ch >= 'A' && ch <= 'F':
			rid |= uint64(ch-'A') + 10
		}
	}
	entries := table.Entries(uint32(rid))
	for _, defaultOnly := range []bool{true, false} {
		for _, entry := range entries {
			if entry.Complex || entry.Value == nil {
				continue
			}
			if defaultOnly && entry.Config.Locale != "" {
				continue
			}
			if text := table.TextOf(entry.Value); text != "" {
				return text
			}
		}
	}
	return value
}

func apkInfo(path string) ([]InfoField, string) {
	a, rc, err := openArchiveFile(path)
	if err != nil {
		panic(err)
	}
	defer rc.Close()
	names := a.names()
	var manifest []byte
	var table *ArscTable
	if a.has("AndroidManifest.xml") {
		manifest = a.readBytes("AndroidManifest.xml")
		table = loadArsc(a)
	} else {
		var inner []*zipFileEntry
		for _, f := range a.files {
			if strings.HasSuffix(strings.ToLower(f.Name), ".apk") {
				inner = append(inner, &zipFileEntry{f.Name, f.UncompressedSize64})
			}
		}
		if len(inner) > 0 {
			best := pickInnerAPK(a, inner)
			if sub, err := openArchiveBytes(a.readBytes(best.name)); err == nil {
				subnames := sub.names()
				if sub.has("AndroidManifest.xml") {
					manifest = sub.readBytes("AndroidManifest.xml")
					table = loadArsc(sub)
				}
				names = subnames
			}
		}
	}
	var elems []axElem
	if len(manifest) > 0 {
		if manifest[0] == '<' {
			elems = textManifestElements(manifest)
		} else {
			elems = axmlElements(manifest)
		}
	}
	mattrs := map[string]string{}
	for _, el := range elems {
		if el.Tag == "manifest" {
			mattrs = el.Attrs
			break
		}
	}
	appName := "—"
	minSDK, targetSDK, launcher := "—", "—", "—"
	var perms []string
	curAct := ""
	mainSeen, launcherSeen := false, false
	for _, el := range elems {
		switch el.Tag {
		case "activity", "activity-alias":
			curAct = el.Attrs["name"]
			mainSeen, launcherSeen = false, false
		case "application":
			if v := el.Attrs["label"]; v != "" {
				appName = v
			}
			curAct = ""
		case "uses-sdk":
			if v := el.Attrs["minSdkVersion"]; v != "" {
				minSDK = v
			}
			if v := el.Attrs["targetSdkVersion"]; v != "" {
				targetSDK = v
			}
		case "uses-permission":
			if v := el.Attrs["name"]; v != "" {
				perms = append(perms, v)
			}
		case "action":
			if el.Attrs["name"] == "android.intent.action.MAIN" {
				mainSeen = true
			}
		case "category":
			if el.Attrs["name"] == "android.intent.category.LAUNCHER" {
				launcherSeen = true
			}
			if mainSeen && launcherSeen && curAct != "" && launcher == "—" {
				launcher = curAct
			}
		}
	}
	appName = resolveText(table, appName)

	v1 := false
	abiSet := map[string]bool{}
	dex := 0
	for _, n := range names {
		up := strings.ToUpper(n)
		if strings.HasPrefix(up, "META-INF/") &&
			(strings.HasSuffix(up, ".RSA") || strings.HasSuffix(up, ".DSA") || strings.HasSuffix(up, ".EC")) {
			v1 = true
		}
		if strings.HasPrefix(n, "lib/") && strings.Count(n, "/") >= 2 {
			parts := strings.Split(n, "/")
			if len(parts) > 1 {
				abiSet[parts[1]] = true
			}
		}
		if dexNameRe.MatchString(n) {
			dex++
		}
	}
	v2 := apkHasSigningBlock(path)
	var sigParts []string
	if v1 {
		sigParts = append(sigParts, "v1")
	}
	if v2 {
		sigParts = append(sigParts, "v2/v3")
	}
	sig := strings.Join(sigParts, " + ")
	if sig == "" {
		sig = "未检测到"
	}
	var abis []string
	for k := range abiSet {
		abis = append(abis, k)
	}
	sort.Strings(abis)
	if len(abis) > 3 {
		abis = abis[:3]
	}
	abiStr := strings.Join(abis, ", ")
	if abiStr == "" {
		abiStr = "—"
	}
	orDash := func(v string) string {
		if v == "" {
			return "—"
		}
		return v
	}
	fields := []InfoField{
		{"包名", orDash(mattrs["package"])},
		{"应用名", appName},
		{"版本", orDash(mattrs["versionName"])},
		{"版本号", orDash(mattrs["versionCode"])},
		{"最低 SDK", minSDK},
		{"目标 SDK", targetSDK},
		{"权限", itoa(len(perms)) + " 项"},
		{"入口 Activity", launcher},
		{"签名方案", sig},
		{"DEX / ABI", itoa(dex) + " 个 / " + abiStr},
	}
	name := basename(path)
	if appName != "—" {
		name = appName
	}
	return fields, name
}

// --------------------------- EXE / PE ---------------------------

type peSection struct {
	va, vs uint32
	raw    int64
}

type peReader struct {
	f        *os.File
	size     int64
	sections []peSection
}

func (r *peReader) readAt(off int64, n int) []byte {
	if off < 0 || n <= 0 || off >= r.size {
		return nil
	}
	if int64(n) > r.size-off {
		n = int(r.size - off)
	}
	b := make([]byte, n)
	got, err := r.f.ReadAt(b, off)
	if got == 0 || (err != nil && err != io.EOF) {
		return nil
	}
	return b[:got]
}

func peVersionBlob(r *peReader, resOff int64, rva2off func(uint32) (int64, bool)) []byte {
	type entry struct {
		name, off2 uint32
	}
	entries := func(off int64) []entry {
		hdr := r.readAt(off, 16)
		if len(hdr) < 16 {
			return nil
		}
		named := int(binary.LittleEndian.Uint16(hdr[12:14]))
		idc := int(binary.LittleEndian.Uint16(hdr[14:16]))
		if named+idc > 4096 {
			return nil
		}
		buf := r.readAt(off+16, (named+idc)*8)
		var out []entry
		for i := 0; i*8+8 <= len(buf); i++ {
			p := i * 8
			out = append(out, entry{
				binary.LittleEndian.Uint32(buf[p : p+4]),
				binary.LittleEndian.Uint32(buf[p+4 : p+8]),
			})
		}
		return out
	}
	var walk func(off int64, depth int, want int64) []byte
	walk = func(off int64, depth int, want int64) []byte {
		for _, e := range entries(off) {
			if want >= 0 && int64(e.name) != want {
				continue
			}
			if e.off2&0x80000000 != 0 {
				if depth < 3 {
					if got := walk(resOff+int64(e.off2&0x7FFFFFFF), depth+1, -1); got != nil {
						return got
					}
				}
			} else {
				de := r.readAt(resOff+int64(e.off2), 8)
				if len(de) < 8 {
					continue
				}
				rva := binary.LittleEndian.Uint32(de[0:4])
				size := binary.LittleEndian.Uint32(de[4:8])
				o, ok := rva2off(rva)
				if ok && o >= 0 && size > 0 && int64(size) <= r.size-o {
					n := int(size)
					if n > 65536 {
						n = 65536
					}
					if data := r.readAt(o, n); len(data) > 0 {
						return data
					}
				}
			}
		}
		return nil
	}
	return walk(resOff, 0, 16)
}

var vsKeys = []string{"CompanyName", "FileDescription", "FileVersion", "InternalName",
	"LegalCopyright", "OriginalFilename", "ProductName",
	"ProductVersion", "Comments", "LegalTrademarks", "SpecialBuild"}

func vsDecodeUTF16(b []byte) (string, bool) {
	if len(b)%2 != 0 {
		b = b[:len(b)-1]
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[i*2 : i*2+2])
	}
	return string(utf16.Decode(u)), true
}

func vsStrings(blob []byte) map[string]string {
	out := map[string]string{}
	for _, key := range vsKeys {
		needle := make([]byte, 0, len(key)*2+2)
		for _, r := range key {
			needle = binary.LittleEndian.AppendUint16(needle, uint16(r))
		}
		needle = append(needle, 0, 0)
		p := bytes.Index(blob, needle)
		if p < 0 {
			continue
		}
		base := p + len(needle)
		var cands []int
		for _, q := range []int{base, (base + 3) &^ 3} {
			if q < base {
				q = base
			}
			if q%2 != 0 {
				q++
			}
			dup := false
			for _, c := range cands {
				if c == q {
					dup = true
				}
			}
			if !dup {
				cands = append(cands, q)
			}
		}
		for _, start := range cands {
			end := start
			for end+1 < len(blob) && !(blob[end] == 0 && blob[end+1] == 0) {
				end += 2
			}
			if end <= start || end > len(blob) {
				continue
			}
			val, ok := vsDecodeUTF16(blob[start:end])
			if !ok {
				continue
			}
			val = strings.Trim(strings.Trim(val, "\x00 "), " ")
			if val == "" {
				continue
			}
			printable := 0
			total := 0
			for _, r := range val {
				total++
				if unicode.IsPrint(r) {
					printable++
				}
			}
			if total > 0 && float64(printable) >= float64(total)*0.8 {
				out[key] = val
				break
			}
		}
	}
	return out
}

func exeInfo(path string) ([]InfoField, string) {
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		panic(err)
	}
	r := &peReader{f: f, size: st.Size()}
	head := r.readAt(0, 0x40)
	if len(head) < 0x40 || head[0] != 'M' || head[1] != 'Z' {
		panic(newErr("不是有效 PE 文件"))
	}
	pe := int64(binary.LittleEndian.Uint32(head[0x3C:0x40]))
	peh := r.readAt(pe, 24)
	if len(peh) < 24 || string(peh[:4]) != "PE\x00\x00" {
		panic(newErr("PE 头无效"))
	}
	machine := binary.LittleEndian.Uint16(peh[4:6])
	nsec := int(binary.LittleEndian.Uint16(peh[6:8]))
	stamp := binary.LittleEndian.Uint32(peh[8:12])
	optSize := int(binary.LittleEndian.Uint16(peh[20:22]))
	opt := pe + 24
	opth := r.readAt(opt, 256)
	if len(opth) < 2 {
		panic(newErr("PE 头无效"))
	}
	magic := binary.LittleEndian.Uint16(opth[0:2])
	pe32p := magic == 0x20B
	dllChars := uint16(0)
	if len(opth) >= 72 {
		dllChars = binary.LittleEndian.Uint16(opth[70:72])
	}
	nrvaOff := 92
	ddOff := 96
	if pe32p {
		nrvaOff = 108
		ddOff = 112
	}
	nrva := 0
	if len(opth) >= nrvaOff+4 {
		nrva = int(binary.LittleEndian.Uint32(opth[nrvaOff : nrvaOff+4]))
	}
	type dataDir struct{ rva, size uint32 }
	var dirs []dataDir
	if nrva > 16 {
		nrva = 16
	}
	for i := 0; i < nrva; i++ {
		if len(opth) < ddOff+8*(i+1) {
			break
		}
		dirs = append(dirs, dataDir{
			binary.LittleEndian.Uint32(opth[ddOff+8*i : ddOff+8*i+4]),
			binary.LittleEndian.Uint32(opth[ddOff+8*i+4 : ddOff+8*i+8]),
		})
	}
	secOff := opt + int64(optSize)
	secCount := nsec
	if secCount > 512 {
		secCount = 512
	}
	secBuf := r.readAt(secOff, secCount*40)
	r.sections = make([]peSection, 0, secCount)
	for i := 0; i < nsec; i++ {
		s := i * 40
		if s+40 > len(secBuf) {
			break
		}
		vsize := binary.LittleEndian.Uint32(secBuf[s+8 : s+12])
		vaddr := binary.LittleEndian.Uint32(secBuf[s+12 : s+16])
		rawsize := binary.LittleEndian.Uint32(secBuf[s+16 : s+20])
		rawptr := binary.LittleEndian.Uint32(secBuf[s+20 : s+24])
		v := vsize
		if rawsize > v {
			v = rawsize
		}
		r.sections = append(r.sections, peSection{vaddr, v, int64(rawptr)})
	}
	rva2off := func(rva uint32) (int64, bool) {
		for _, sc := range r.sections {
			if rva >= sc.va && rva < sc.va+sc.vs {
				return sc.raw + int64(rva-sc.va), true
			}
		}
		return 0, false
	}
	version := map[string]string{}
	var resRVA uint32
	if len(dirs) > 2 {
		resRVA = dirs[2].rva
	}
	if resRVA != 0 {
		if resOff, ok := rva2off(resRVA); ok {
			if blob := peVersionBlob(r, resOff, rva2off); blob != nil {
				version = vsStrings(blob)
			}
		}
	}
	archMap := map[uint16]string{0x014C: "x86 (32-bit)", 0x8664: "x64 (64-bit)", 0xAA64: "ARM64", 0x01C0: "ARM", 0x0200: "IA64"}
	arch, ok := archMap[machine]
	if !ok {
		arch = fmt.Sprintf("0x%04X", machine)
	}
	var protParts []string
	if dllChars&0x0040 != 0 {
		protParts = append(protParts, "ASLR")
	}
	if dllChars&0x0100 != 0 {
		protParts = append(protParts, "DEP")
	}
	if dllChars&0x0020 != 0 {
		protParts = append(protParts, "HEVA")
	}
	prot := strings.Join(protParts, "/")
	if prot == "" {
		prot = "未启用"
	}
	signed := len(dirs) > 4 && dirs[4].size > 0
	ts := "—"
	if stamp > 0 && stamp < 4102444800 {
		s := time.Unix(int64(stamp), 0).UTC().Format("2006-01-02")
		if s[:4] <= "2030" {
			ts = s
		} else {
			ts = "时间戳哈希"
		}
	}
	orDash := func(v string) string {
		if v == "" {
			return "—"
		}
		return v
	}
	name := version["ProductName"]
	if name == "" {
		name = version["FileDescription"]
	}
	if name == "" {
		name = basename(path)
	}
	signText := "未签名"
	if signed {
		signText = "Authenticode 已签名"
	}
	fields := []InfoField{
		{"产品", orDash(version["ProductName"])},
		{"公司", orDash(version["CompanyName"])},
		{"描述", orDash(version["FileDescription"])},
		{"文件版本", orDash(version["FileVersion"])},
		{"产品版本", orDash(version["ProductVersion"])},
		{"架构", arch},
		{"编译时间", ts},
		{"保护特性", prot},
		{"签名", signText},
		{"节数量", itoa(nsec) + " 个"},
	}
	return fields, name
}
