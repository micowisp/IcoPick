package engine

import (
	"fmt"
	"image"
	"sort"
	"strconv"
	"strings"

	"howett.net/plist"
)

func parsePlist(data []byte) (map[string]any, error) {
	var m map[string]any
	if _, err := plist.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func plistStr(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case uint64:
		return strconv.FormatUint(t, 10)
	case int:
		return strconv.Itoa(t)
	case float64:
		return strconv.FormatFloat(t, 'g', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(t)
	}
}

func plistOr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s := plistStr(v); s != "" {
				return s
			}
		}
	}
	return ""
}

func plistMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

// ExtractIPA extracts the largest app icon from an IPA package.
func ExtractIPA(path string) (*image.NRGBA, []*image.NRGBA, string, error) {
	a, rc, err := openArchiveFile(path)
	if err != nil {
		return nil, nil, "", newErr("压缩包已损坏或不是标准 ZIP")
	}
	defer rc.Close()
	names := a.names()
	var plists []string
	for _, n := range names {
		if strings.HasSuffix(n, ".app/Info.plist") {
			plists = append(plists, n)
		}
	}
	if len(plists) == 0 {
		return nil, nil, "", newErr("IPA 内未找到 .app/Info.plist")
	}
	sort.SliceStable(plists, func(i, j int) bool { return strings.Count(plists[i], "/") < strings.Count(plists[j], "/") })
	infoName := plists[0]
	appDir := infoName[:strings.LastIndex(infoName, "/")+1]
	data, _ := a.read(infoName)
	pl, err := parsePlist(data)
	if err != nil {
		return nil, nil, "", newErr("Info.plist 解析失败：%v", err)
	}
	var wanted []string
	for _, key := range []string{"CFBundleIcons", "CFBundleIcons~ipad"} {
		node := plistMap(pl[key])
		if node == nil {
			continue
		}
		prim := plistMap(node["CFBundlePrimaryIcon"])
		if prim == nil {
			continue
		}
		if arr, ok := prim["CFBundleIconFiles"].([]any); ok {
			for _, x := range arr {
				wanted = append(wanted, plistStr(x))
			}
		}
		if v := prim["CFBundleIconName"]; v != nil {
			if s := plistStr(v); s != "" {
				wanted = append(wanted, s)
			}
		}
	}
	for _, key := range []string{"CFBundleIconName", "CFBundleIconFile"} {
		if v := pl[key]; v != nil {
			if s := plistStr(v); s != "" {
				wanted = append(wanted, s)
			}
		}
	}
	var rootEntries []string
	for _, n := range names {
		if strings.HasPrefix(n, appDir) && hasImageExt(n) {
			if !strings.Contains(n[len(appDir):], "/") {
				rootEntries = append(rootEntries, n)
			}
		}
	}
	type scored struct {
		hit  int
		area int
		name string
		data []byte
	}
	var list []scored
	for _, name := range rootEntries {
		base := name[len(appDir):]
		stem := strings.ToLower(stripScale(base))
		hit := 0
		for _, w := range wanted {
			wl := strings.ToLower(stripScale(w))
			if wl == "" {
				continue
			}
			if stem == wl {
				hit = 100
				break
			}
			if strings.HasPrefix(stem, wl) {
				hit = 60
			}
		}
		if hit == 0 && (strings.Contains(stem, "appicon") || strings.Contains(stem, "icon")) {
			hit = 30
		}
		if hit == 0 {
			continue
		}
		data, _ := a.read(name)
		w, h, ok := DecodeImageSize(data)
		if !ok {
			continue
		}
		list = append(list, scored{hit, w * h, name, data})
	}
	if len(list) == 0 {
		for _, name := range rootEntries {
			data, _ := a.read(name)
			w, h, ok := DecodeImageSize(data)
			if ok {
				list = append(list, scored{0, w * h, name, data})
			}
		}
	}
	if len(list) == 0 {
		return nil, nil, "", newErr("IPA 内没有找到图标（可能只打包了 Assets.car 资产目录）")
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].hit != list[j].hit {
			return list[i].hit > list[j].hit
		}
		return list[i].area > list[j].area
	})
	limit := minInt(10, len(list))
	for _, c := range list[:limit] {
		imgs := ipaFamily(a, c.name, appDir)
		if len(imgs) == 0 {
			single := DecodeImage(c.data)
			if single == nil {
				continue
			}
			imgs = []*image.NRGBA{single}
		}
		main := imgs[0]
		for _, im := range imgs[1:] {
			if area(im) > area(main) {
				main = im
			}
		}
		return main, imgs, c.name, nil
	}
	return nil, nil, "", newErr("IPA 内的图标无法解码")
}

func ipaFamily(a *archive, name, appDir string) []*image.NRGBA {
	base := strings.ToLower(stripScale(lastSegment(name)))
	var out []*image.NRGBA
	for _, f := range a.files {
		if !strings.HasPrefix(f.Name, appDir) || !hasImageExt(f.Name) {
			continue
		}
		if strings.Contains(f.Name[len(appDir):], "/") {
			continue
		}
		if strings.ToLower(stripScale(lastSegment(f.Name))) != base {
			continue
		}
		if img := DecodeImage(a.readBytes(f.Name)); img != nil {
			out = append(out, img)
		}
	}
	return out
}

func ipaInfo(path string) ([]InfoField, string) {
	a, rc, err := openArchiveFile(path)
	if err != nil {
		panic(err)
	}
	defer rc.Close()
	var plists []string
	for _, n := range a.names() {
		if strings.HasSuffix(n, ".app/Info.plist") {
			plists = append(plists, n)
		}
	}
	if len(plists) == 0 {
		panic(newErr("未找到 Info.plist"))
	}
	sort.SliceStable(plists, func(i, j int) bool { return strings.Count(plists[i], "/") < strings.Count(plists[j], "/") })
	data, _ := a.read(plists[0])
	pl, err := parsePlist(data)
	if err != nil {
		panic(err)
	}
	devMap := map[int]string{1: "iPhone", 2: "iPad", 3: "Apple TV", 4: "Apple Watch"}
	var famVals []any
	if arr, ok := pl["UIDeviceFamily"].([]any); ok {
		famVals = arr
	} else if v := pl["UIDeviceFamily"]; v != nil {
		famVals = []any{v}
	}
	seen := map[string]bool{}
	var devices []string
	for _, x := range famVals {
		s := plistStr(x)
		name := s
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			if d, ok := devMap[n]; ok {
				name = d
			}
		}
		if !seen[name] {
			seen[name] = true
			devices = append(devices, name)
		}
	}
	sort.Strings(devices)
	devStr := strings.Join(devices, ", ")
	if devStr == "" {
		devStr = "—"
	}
	name := plistOr(pl, "CFBundleDisplayName", "CFBundleName")
	if name == "" {
		name = basename(path)
	}
	minOS := "—"
	if v := pl["MinimumOSVersion"]; v != nil {
		if s := plistStr(v); s != "" {
			minOS = "iOS " + s
		}
	}
	dash := func(v any) string {
		if s := plistStr(v); s != "" {
			return s
		}
		return "—"
	}
	fields := []InfoField{
		{"Bundle ID", dash(pl["CFBundleIdentifier"])},
		{"应用名", dash(pl["CFBundleName"])},
		{"版本", dash(pl["CFBundleShortVersionString"])},
		{"构建号", dash(pl["CFBundleVersion"])},
		{"最低系统", minOS},
		{"设备族", devStr},
		{"可执行文件", dash(pl["CFBundleExecutable"])},
		{"平台 / SDK", dash(pl["DTPlatformName"]) + " / " + dash(pl["DTSDKName"])},
		{"开发区域", dash(pl["CFBundleDevelopmentRegion"])},
	}
	return fields, name
}
