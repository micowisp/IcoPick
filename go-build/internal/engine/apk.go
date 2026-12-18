package engine

import (
	"fmt"
	"image"
	"image/color"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var densityNames = map[int]string{
	0: "默认", 120: "ldpi", 160: "mdpi", 240: "hdpi", 320: "xhdpi",
	480: "xxhdpi", 640: "xxxhdpi", 0xFFFE: "anydpi", 0xFFFF: "nodpi",
}

func densityName(dpi int) string {
	if s, ok := densityNames[dpi]; ok {
		return s
	}
	return strconv.Itoa(dpi)
}

var iconNameHints = []string{"ic_launcher", "ic_launcher_round", "ic_launcher_foreground",
	"app_icon", "appicon", "ic_app", "icon", "logo"}

var iconImageExts = []string{".png", ".webp", ".jpg", ".jpeg", ".bmp", ".tif", ".tiff", ".jfif", ".jpe"}

func hasImageExt(name string) bool {
	low := strings.ToLower(name)
	for _, e := range iconImageExts {
		if strings.HasSuffix(low, e) {
			return true
		}
	}
	return false
}

var stripScaleRe = regexp.MustCompile(`(?i)@\d+x$`)

// stripScale turns "AppIcon60x60@3x.png" into "AppIcon60x60".
func stripScale(name string) string {
	stem := name
	if i := strings.LastIndex(name, "."); i >= 0 {
		stem = name[:i]
	}
	return stripScaleRe.ReplaceAllString(stem, "")
}

func loadArsc(a *archive) *ArscTable {
	data, ok := a.read("resources.arsc")
	if !ok {
		return nil
	}
	t, err := ParseArscTable(data)
	if err != nil {
		return nil
	}
	return t
}

func appIconRefs(a *archive) []string {
	data, ok := a.read("AndroidManifest.xml")
	if !ok {
		return nil
	}
	var elems []axElem
	if len(data) > 0 && data[0] == '<' {
		elems = textManifestElements(data)
	} else {
		elems = axmlElements(data)
	}
	for _, el := range elems {
		if el.Tag == "application" {
			var out []string
			for _, k := range []string{"icon", "roundIcon"} {
				if v := el.Attrs[k]; v != "" {
					out = append(out, v)
				}
			}
			return out
		}
	}
	return nil
}

func ridIn(list []uint32, rid uint32) bool {
	for _, r := range list {
		if r == rid {
			return true
		}
	}
	return false
}

func apkIconRids(a *archive, table *ArscTable) []uint32 {
	var rids []uint32
	add := func(rid uint32) {
		if rid != 0 && !ridIn(rids, rid) {
			rids = append(rids, rid)
		}
	}
	for _, ref := range appIconRefs(a) {
		add(ridFromValue(table, ref))
	}
	for _, name := range iconNameHints {
		add(table.FindByName(name))
	}
	for _, rid := range mipmapRids(table) {
		add(rid)
	}
	return rids
}

func mipmapRids(table *ArscTable) []uint32 {
	type scored struct {
		dpi int
		rid uint32
	}
	var list []scored
	for _, pkg := range table.Packages {
		for k, metas := range pkg.Entries {
			tid := (k >> 16) & 0xFFFF
			eid := k & 0xFFFF
			if strings.ToLower(pkg.TypeName(tid)) != "mipmap" {
				continue
			}
			name := ""
			if len(metas) > 0 {
				name = strings.ToLower(metas[0].Name)
			}
			if containsAny(name, "notification", "status", "ic_stat", "foreground", "background") {
				continue
			}
			top := 0
			for _, entry := range metas {
				if entry.Complex || entry.Value == nil {
					continue
				}
				text := table.TextOf(entry.Value)
				if text == "" {
					continue
				}
				if strings.HasSuffix(strings.ToLower(text), ".xml") {
					continue
				}
				if int(entry.Config.Density) > top {
					top = int(entry.Config.Density)
				}
			}
			if top > 0 {
				rid := (pkg.ID << 24) | (tid << 16) | eid
				list = append(list, scored{top, rid})
			}
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].dpi != list[j].dpi {
			return list[i].dpi > list[j].dpi
		}
		return list[i].rid > list[j].rid
	})
	out := make([]uint32, 0, 6)
	for i, s := range list {
		if i >= 6 {
			break
		}
		out = append(out, s.rid)
	}
	return out
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func maxSide(img *image.NRGBA) int {
	return maxInt(img.Bounds().Dx(), img.Bounds().Dy())
}

func area(img *image.NRGBA) int {
	return img.Bounds().Dx() * img.Bounds().Dy()
}

type iconHit struct {
	img      *image.NRGBA
	variants []*image.NRGBA
	src      string
}

func iconFromResource(a *archive, table *ArscTable, rid uint32) *iconHit {
	type bmp struct {
		area int
		dpi  int
		path string
		img  *image.NRGBA
	}
	type xmlCand struct {
		sdk  int
		path string
	}
	var bitmaps []bmp
	var xmls []xmlCand
	for _, entry := range table.Entries(rid) {
		if entry.Complex || entry.Value == nil {
			continue
		}
		text := table.TextOf(entry.Value)
		if text == "" {
			continue
		}
		switch memberKind(a, text) {
		case "image":
			if img := DecodeImage(a.readBytes(text)); img != nil {
				bitmaps = append(bitmaps, bmp{area(img), int(entry.Config.Density), text, img})
			}
		case "xml":
			xmls = append(xmls, xmlCand{int(entry.Config.SDK), text})
		}
	}
	if len(bitmaps) == 0 && len(xmls) == 0 {
		return nil
	}
	label := table.Label(rid)
	sort.SliceStable(bitmaps, func(i, j int) bool {
		if bitmaps[i].area != bitmaps[j].area {
			return bitmaps[i].area > bitmaps[j].area
		}
		return bitmaps[i].dpi > bitmaps[j].dpi
	})
	sort.SliceStable(xmls, func(i, j int) bool {
		if xmls[i].sdk != xmls[j].sdk {
			return xmls[i].sdk > xmls[j].sdk
		}
		return xmls[i].path > xmls[j].path
	})
	var variants []*image.NRGBA
	seen := map[[2]int]bool{}
	for _, b := range bitmaps {
		key := [2]int{b.img.Bounds().Dx(), b.img.Bounds().Dy()}
		if seen[key] {
			continue
		}
		seen[key] = true
		variants = append(variants, b.img)
	}
	var composed *image.NRGBA
	xmlPath, xmlRoot := "", ""
	for _, x := range xmls {
		if got := drawableFromXML(a, table, x.path, 0); got != nil && got.img != nil {
			composed = got.img
			xmlPath = x.path
			xmlRoot = xmlRootTag(a, x.path)
			break
		}
	}
	var best *image.NRGBA
	if len(bitmaps) > 0 {
		best = bitmaps[0].img
	}
	finish := func(img *image.NRGBA, src string) *iconHit {
		if len(variants) > 0 {
			return &iconHit{img, variants, src}
		}
		return &iconHit{img, []*image.NRGBA{img}, src}
	}
	if composed != nil && (best == nil || maxSide(composed) > maxSide(best)) {
		how := "XML 图标"
		if xmlRoot == "adaptive-icon" {
			how = "自适应图标合成"
		} else if xmlRoot == "vector" {
			how = "矢量图标绘制"
		}
		return finish(composed, fmt.Sprintf("%s（%s）", xmlPath, how))
	}
	if best != nil {
		b := bitmaps[0]
		return finish(b.img, fmt.Sprintf("%s（%s · %s）", b.path, densityName(b.dpi), label))
	}
	got := drawableFromRID(a, table, rid, 0)
	if got == nil || got.img == nil {
		return nil
	}
	return &iconHit{got.img, []*image.NRGBA{got.img}, fmt.Sprintf("%s（XML 引用位图）", label)}
}

func apkRank(name string, size [2]int) [3]int {
	base := strings.ToLower(name)
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	stem := base
	if i := strings.LastIndex(base, "."); i >= 0 {
		stem = base[:i]
	}
	bucket := 0
	switch {
	case containsAny(stem, "sample", "screenshot", "preview", "demo", "cover",
		"thumbnail", "bg_", "background", "wallpaper", "photo", "banner", "splash"):
		bucket = -3
	case containsAny(base, "notification", "status_bar", "ic_stat", "feature"):
		bucket = -1
	case containsAny(stem, "launcher", "ic_launcher"):
		bucket = 3
	case containsAny(base, "app_icon", "appicon", "app_logo", "ic_app"):
		bucket = 2
	case strings.Contains(base, "icon"):
		bucket = 2
	case strings.Contains(base, "logo"):
		bucket = 1
	case !strings.HasPrefix(strings.ToLower(name), "res/"):
		bucket = -2
	}
	tie := 0
	if strings.Contains(base, "round") {
		tie = -1
	}
	return [3]int{bucket, size[0] * size[1], tie}
}

func rankLess(a, b [3]int) bool {
	if a[0] != b[0] {
		return a[0] < b[0]
	}
	if a[1] != b[1] {
		return a[1] < b[1]
	}
	return a[2] < b[2]
}

func extractAPKZip(a *archive) (*image.NRGBA, []*image.NRGBA, string, error) {
	table := loadArsc(a)
	if table != nil {
		var rids []uint32
		func() {
			defer func() { _ = recover() }()
			rids = apkIconRids(a, table)
		}()
		for _, rid := range rids {
			var hit *iconHit
			func() {
				defer func() { _ = recover() }()
				hit = iconFromResource(a, table, rid)
			}()
			if hit != nil {
				return hit.img, hit.variants, hit.src, nil
			}
		}
	}
	return apkScan(a)
}

func apkScan(a *archive) (*image.NRGBA, []*image.NRGBA, string, error) {
	type cand struct {
		rank [3]int
		name string
		data []byte
	}
	var cands []cand
	var xmlCands []string
	for _, f := range a.files {
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			continue
		}
		low := strings.ToLower(f.Name)
		if strings.HasSuffix(low, ".xml") {
			if strings.Contains(low, "anydpi") && (strings.Contains(low, "launcher") || strings.Contains(low, "app_icon")) {
				xmlCands = append(xmlCands, f.Name)
			}
			continue
		}
		if !(strings.HasPrefix(low, "res/") || strings.HasPrefix(low, "assets/") || strings.Contains(low, "/res/")) {
			continue
		}
		if f.UncompressedSize64 > 8*1024*1024 {
			continue
		}
		if !hasImageExt(low) && memberKind(a, f.Name) != "image" {
			continue
		}
		data := a.readFile(f)
		w, h, ok := DecodeImageSize(data)
		if !ok || minInt(w, h) < 8 {
			continue
		}
		cands = append(cands, cand{apkRank(f.Name, [2]int{w, h}), f.Name, data})
	}
	if len(cands) == 0 && len(xmlCands) > 0 {
		if img := resolveAdaptive(a, xmlCands[0]); img != nil {
			return img, []*image.NRGBA{img}, xmlCands[0] + "（自适应图标合成）", nil
		}
	}
	if len(cands) == 0 {
		return nil, nil, "", newErr("APK 内没有找到可用的图标位图")
	}
	sort.SliceStable(cands, func(i, j int) bool { return rankLess(cands[j].rank, cands[i].rank) })
	limit := minInt(12, len(cands))
	for _, c := range cands[:limit] {
		imgs := apkFamily(a, c.name)
		if len(imgs) == 0 {
			single := DecodeImage(c.data)
			if single == nil {
				continue
			}
			imgs = []*image.NRGBA{single}
		}
		if strings.Contains(strings.ToLower(c.name), "foreground") {
			if bg, ok := backgroundFor(a, c.name); ok {
				composed := make([]*image.NRGBA, len(imgs))
				for i, im := range imgs {
					composed[i] = compositeWith(im, bg)
				}
				imgs = composed
			}
		}
		main := imgs[0]
		for _, im := range imgs[1:] {
			if area(im) > area(main) {
				main = im
			}
		}
		return main, imgs, c.name, nil
	}
	return nil, nil, "", newErr("APK 内的图标无法解码")
}

func lastSegment(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

func apkFamily(a *archive, name string) []*image.NRGBA {
	base := strings.ToLower(stripScale(lastSegment(name)))
	var out []*image.NRGBA
	for _, f := range a.files {
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			continue
		}
		low := strings.ToLower(f.Name)
		if !hasImageExt(low) {
			continue
		}
		if strings.ToLower(stripScale(lastSegment(low))) != base {
			continue
		}
		if f.UncompressedSize64 > 8*1024*1024 {
			continue
		}
		if img := DecodeImage(a.readFile(f)); img != nil {
			out = append(out, img)
		}
	}
	return out
}

func findResourceIn(a *archive, resName string) (string, []byte, bool) {
	target := strings.ToLower(resName)
	bestArea := 0
	bestName := ""
	var bestData []byte
	for _, f := range a.files {
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			continue
		}
		low := strings.ToLower(f.Name)
		if !hasImageExt(low) {
			continue
		}
		if strings.ToLower(stripScale(lastSegment(low))) != target {
			continue
		}
		data := a.readFile(f)
		w, h, ok := DecodeImageSize(data)
		if !ok {
			continue
		}
		ar := w * h
		if bestName == "" || ar > bestArea {
			bestArea = ar
			bestName = f.Name
			bestData = data
		}
	}
	return bestName, bestData, bestName != ""
}

var adaptiveFgRe = regexp.MustCompile(`android:foreground="([^"]+)"`)
var adaptiveBgRe = regexp.MustCompile(`android:background="([^"]+)"`)

func resolveAdaptive(a *archive, xmlName string) *image.NRGBA {
	data, ok := a.read(xmlName)
	if !ok {
		return nil
	}
	text := string(data)
	fg := adaptiveFgRe.FindStringSubmatch(text)
	bg := adaptiveBgRe.FindStringSubmatch(text)
	var fgImg *image.NRGBA
	if fg != nil {
		ref := lastSegment(fg[1])
		if _, d, ok := findResourceIn(a, ref); ok {
			fgImg = DecodeImage(d)
		}
	}
	var bgImg *image.NRGBA
	var bgRGB [3]uint8
	hasBgColor := false
	if bg != nil {
		ref := lastSegment(bg[1])
		if strings.Contains(bg[1], "@color/") || strings.Contains(bg[1], "color") {
			bgRGB, hasBgColor = lookupColor(a, ref)
		} else if _, d, ok := findResourceIn(a, ref); ok {
			bgImg = DecodeImage(d)
		}
	}
	if fgImg == nil {
		for _, f := range a.files {
			low := strings.ToLower(f.Name)
			if hasImageExt(low) && (strings.Contains(low, "launcher") || strings.Contains(low, "icon")) {
				if img := DecodeImage(a.readFile(f)); img != nil {
					fgImg = img
					break
				}
			}
		}
	}
	if fgImg == nil {
		return nil
	}
	if bgImg != nil {
		return CompositeImage(fgImg, bgImg)
	}
	if hasBgColor {
		return CompositeColor(fgImg, color.NRGBA{bgRGB[0], bgRGB[1], bgRGB[2], 255})
	}
	return fgImg
}

type bgRef struct {
	img     *image.NRGBA
	rgb     [3]uint8
	isColor bool
}

func compositeWith(fg *image.NRGBA, bg bgRef) *image.NRGBA {
	if bg.img != nil {
		return CompositeImage(fg, bg.img)
	}
	return CompositeColor(fg, color.NRGBA{bg.rgb[0], bg.rgb[1], bg.rgb[2], 255})
}

func backgroundFor(a *archive, fgName string) (bgRef, bool) {
	base := strings.ToLower(lastSegment(fgName))
	if !strings.Contains(base, "foreground") {
		return bgRef{}, false
	}
	bgName := strings.ReplaceAll(strings.ToLower(stripScale(base)), "foreground", "background")
	if _, d, ok := findResourceIn(a, bgName); ok {
		if img := DecodeImage(d); img != nil {
			return bgRef{img: img}, true
		}
	}
	if c, ok := lookupColor(a, "ic_launcher_background"); ok {
		return bgRef{rgb: c, isColor: true}, true
	}
	return bgRef{}, false
}

func lookupColor(a *archive, name string) ([3]uint8, bool) {
	pat := regexp.MustCompile(`<color\s+name="` + regexp.QuoteMeta(name) + `"\s*>\s*#([0-9a-fA-F]{6,8})\s*</color>`)
	for _, f := range a.files {
		low := strings.ToLower(f.Name)
		if !(strings.HasPrefix(low, "res/values") && strings.HasSuffix(low, ".xml")) {
			continue
		}
		data, ok := a.read(f.Name)
		if !ok {
			continue
		}
		m := pat.FindStringSubmatch(string(data))
		if m == nil {
			continue
		}
		hexv := m[1]
		if len(hexv) == 8 {
			hexv = hexv[2:]
		}
		var out [3]uint8
		for i := 0; i < 3; i++ {
			v, ok := parseHex2(hexv[i*2 : i*2+2])
			if !ok {
				return out, false
			}
			out[i] = uint8(v)
		}
		return out, true
	}
	return [3]uint8{}, false
}

// ---------------------------------------------------------------------------
// APK entry
// ---------------------------------------------------------------------------

func pickInnerAPK(a *archive, inner []*zipFileEntry) *zipFileEntry {
	ranked := make([]*zipFileEntry, len(inner))
	copy(ranked, inner)
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].sz > ranked[j].sz })
	best := ranked[0]
	bestScore := -1
	limit := minInt(4, len(ranked))
	for _, name := range ranked[:limit] {
		score := 0
		data := a.readBytes(name.name)
		if sub, err := openArchiveBytes(data); err == nil {
			if sub.has("AndroidManifest.xml") {
				score += 4
				if len(appIconRefs(sub)) > 0 {
					score += 6
				}
			}
		}
		if score > bestScore {
			best = name
			bestScore = score
		}
	}
	return best
}

type zipFileEntry struct {
	name string
	sz   uint64
}

// ExtractAPK extracts the launcher icon from APK/APKS/XAPK/APKM.
func ExtractAPK(path string) (*image.NRGBA, []*image.NRGBA, string, error) {
	a, rc, err := openArchiveFile(path)
	if err != nil {
		return nil, nil, "", newErr("压缩包已损坏或不是标准 ZIP")
	}
	defer rc.Close()
	if !a.has("AndroidManifest.xml") {
		var inner []*zipFileEntry
		for _, f := range a.files {
			if strings.HasSuffix(strings.ToLower(f.Name), ".apk") {
				inner = append(inner, &zipFileEntry{f.Name, f.UncompressedSize64})
			}
		}
		if len(inner) > 0 {
			best := pickInnerAPK(a, inner)
			data := a.readBytes(best.name)
			sub, err := openArchiveBytes(data)
			if err != nil {
				return nil, nil, "", newErr("压缩包已损坏或不是标准 ZIP")
			}
			img, variants, src, err := extractAPKZip(sub)
			if err != nil {
				return nil, nil, "", err
			}
			return img, variants, best.name + " → " + src, nil
		}
	}
	return extractAPKZip(a)
}
