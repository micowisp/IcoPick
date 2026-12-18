package engine

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"regexp"
	"strings"
)

// SVG variant sizes (same as the UI's export size list without "原始").
var SVGVariantSizes = []int{512, 256, 192, 128, 96, 64, 48}

const (
	svgMaxBase = 1024
	svgMinBase = 64
	svgSS      = 3
	svgArcSeg  = 48
	svgCorner  = 8
)

type svgNode struct {
	tag      string
	attrs    map[string]string
	children []*svgNode
}

func (n *svgNode) get(key string) string {
	if n == nil {
		return ""
	}
	return n.attrs[key]
}

func (n *svgNode) has(key string) bool {
	if n == nil {
		return false
	}
	_, ok := n.attrs[key]
	return ok
}

func (n *svgNode) tagLower() string { return strings.ToLower(n.tag) }

// LooksLikeSVG reports whether data/text looks like an SVG document.
func LooksLikeSVG(data []byte) bool {
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		limit := len(data)
		if limit > svgMaxBase*16 {
			limit = svgMaxBase * 16
		}
		if out, err := gzipDecompress(data[:limit]); err == nil {
			data = out
		} else {
			return false
		}
	}
	text := strings.ToValidUTF8(string(data), "")
	text = strings.TrimPrefix(text, "\xEF\xBB\xBF")
	runes := []rune(text)
	if len(runes) > 4096 {
		runes = runes[:4096]
	}
	head := strings.ToLower(string(runes))
	head = strings.TrimLeft(head, "\ufeff \t\r\n")
	pos := 0
	for {
		if strings.HasPrefix(head[pos:], "<?xml") {
			end := strings.Index(head[pos:], "?>")
			if end < 0 {
				return false
			}
			pos += end + 2
		} else if strings.HasPrefix(head[pos:], "<!--") {
			end := strings.Index(head[pos:], "-->")
			if end < 0 {
				return false
			}
			pos += end + 3
		} else if strings.HasPrefix(head[pos:], "<!doctype") {
			end := strings.Index(head[pos:], ">")
			if end < 0 {
				return false
			}
			pos += end + 1
		} else {
			break
		}
		rest := strings.TrimLeft(head[pos:], " \t\r\n")
		pos = len(head) - len(rest)
	}
	if pos > len(head) {
		return false
	}
	return strings.HasPrefix(head[pos:], "<svg") || strings.HasPrefix(head[pos:], "<svg:")
}

func gzipDecompress(data []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func parseXMLTree(data []byte) (*svgNode, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) { return input, nil }
	var root *svgNode
	var stack []*svgNode
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &svgNode{tag: t.Name.Local, attrs: make(map[string]string, len(t.Attr)*2)}
			for _, a := range t.Attr {
				n.attrs[a.Name.Local] = a.Value
				low := strings.ToLower(a.Name.Local)
				if _, exists := n.attrs[low]; !exists {
					n.attrs[low] = a.Value
				}
			}
			if len(stack) == 0 {
				if root == nil {
					root = n
				}
			} else {
				p := stack[len(stack)-1]
				p.children = append(p.children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if root == nil {
		return nil, errors.New("没有找到 XML 根元素")
	}
	return root, nil
}

// ---------------------------------------------------------------------------
// SVG colors / style
// ---------------------------------------------------------------------------

var svgNamedColors = map[string][3]uint8{
	"black": {0, 0, 0}, "white": {255, 255, 255}, "red": {255, 0, 0},
	"lime": {0, 255, 0}, "green": {0, 128, 0}, "blue": {0, 0, 255},
	"yellow": {255, 255, 0}, "cyan": {0, 255, 255}, "aqua": {0, 255, 255},
	"magenta": {255, 0, 255}, "fuchsia": {255, 0, 255}, "gray": {128, 128, 128},
	"grey": {128, 128, 128}, "silver": {192, 192, 192}, "maroon": {128, 0, 0},
	"olive": {128, 128, 0}, "navy": {0, 0, 128}, "purple": {128, 0, 128},
	"teal": {0, 128, 128}, "orange": {255, 165, 0}, "pink": {255, 192, 203},
	"brown": {165, 42, 42}, "gold": {255, 215, 0}, "indigo": {75, 0, 130},
	"violet": {238, 130, 238}, "beige": {245, 245, 220}, "coral": {255, 127, 80},
	"crimson": {220, 20, 60}, "darkgray": {169, 169, 169}, "darkgrey": {169, 169, 169},
	"lightgray": {211, 211, 211}, "lightgrey": {211, 211, 211}, "darkblue": {0, 0, 139},
	"darkgreen": {0, 100, 0}, "darkred": {139, 0, 0}, "skyblue": {135, 206, 235},
	"steelblue": {70, 130, 180}, "tomato": {255, 99, 71}, "turquoise": {64, 224, 208},
	"yellowgreen": {154, 205, 50}, "whitesmoke": {245, 245, 245}, "snow": {255, 250, 250},
	"ivory": {255, 255, 240}, "khaki": {240, 230, 140}, "plum": {221, 160, 221},
	"orchid": {218, 112, 214}, "salmon": {250, 128, 114}, "tan": {210, 180, 140},
}

var svgRGBRe = regexp.MustCompile(`[-+]?\d*\.?\d+%?`)
var svgURLRefRe = regexp.MustCompile(`#([\w\-:]+)`)

type rgba struct {
	r, g, b, a uint8
}

func parseSVGColor(value string, defs map[string]*svgNode, depth int) (rgba, bool) {
	if value == "" || depth > 4 {
		return rgba{}, false
	}
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "none" || v == "" {
		return rgba{}, false
	}
	if v == "currentcolor" {
		return rgba{0, 0, 0, 255}, true
	}
	if v == "transparent" {
		return rgba{0, 0, 0, 0}, true
	}
	if strings.HasPrefix(v, "url(") {
		if m := svgURLRefRe.FindStringSubmatch(v); m != nil && defs != nil && depth < 3 {
			if node, ok := defs[m[1]]; ok {
				var found rgba
				var walk func(n *svgNode) bool
				walk = func(n *svgNode) bool {
					if strings.ToLower(n.tag) == "stop" {
						sc := n.get("stop-color")
						if sc == "" {
							sc = svgStyle(n)["stop-color"]
						}
						if c, ok := parseSVGColor(sc, defs, depth+1); ok {
							found = c
							return true
						}
					}
					for _, ch := range n.children {
						if walk(ch) {
							return true
						}
					}
					return false
				}
				if walk(node) {
					return found, true
				}
			}
		}
		return rgba{128, 128, 128, 255}, true
	}
	if strings.HasPrefix(v, "rgb") {
		nums := svgRGBRe.FindAllString(v, -1)
		if len(nums) >= 3 {
			ch := func(s string) uint8 {
				if strings.HasSuffix(s, "%") {
					f, _ := parseLeadingFloat(strings.TrimSuffix(s, "%"))
					return uint8(clampInt(int(math.Round(f*255/100)), 0, 255))
				}
				f, _ := parseLeadingFloat(s)
				return uint8(clampInt(int(math.Round(f)), 0, 255))
			}
			r, g, b := ch(nums[0]), ch(nums[1]), ch(nums[2])
			a := uint8(255)
			if len(nums) >= 4 {
				if strings.HasSuffix(nums[3], "%") {
					f, _ := parseLeadingFloat(strings.TrimSuffix(nums[3], "%"))
					a = uint8(clampInt(int(math.Round(f*255/100)), 0, 255))
				} else {
					f, _ := parseLeadingFloat(nums[3])
					a = uint8(clampInt(int(math.Round(f*255)), 0, 255))
				}
			}
			return rgba{r, g, b, a}, true
		}
		return rgba{}, false
	}
	if strings.HasPrefix(v, "#") {
		h := v[1:]
		hexOK := func(s string) bool {
			for _, c := range s {
				if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
					return false
				}
			}
			return true
		}
		if !hexOK(h) {
			return rgba{}, false
		}
		dbl := func(s string) string {
			var sb strings.Builder
			for _, c := range s {
				sb.WriteRune(c)
				sb.WriteRune(c)
			}
			return sb.String()
		}
		switch len(h) {
		case 3:
			h = dbl(h) + "ff"
		case 4:
			h = dbl(h)
		case 6:
			h = h + "ff"
		}
		if len(h) == 8 {
			p := func(i int) uint8 {
				v, _ := parseHex2(h[i : i+2])
				return uint8(v)
			}
			return rgba{p(0), p(2), p(4), p(6)}, true
		}
		return rgba{}, false
	}
	if c, ok := svgNamedColors[v]; ok {
		return rgba{c[0], c[1], c[2], 255}, true
	}
	return rgba{}, false
}

func parseHex2(s string) (int, bool) {
	if len(s) != 2 {
		return 0, false
	}
	v := 0
	for _, c := range s {
		v <<= 4
		switch {
		case c >= '0' && c <= '9':
			v |= int(c - '0')
		case c >= 'a' && c <= 'f':
			v |= int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			v |= int(c-'A') + 10
		default:
			return 0, false
		}
	}
	return v, true
}

func svgStyle(el *svgNode) map[string]string {
	out := map[string]string{}
	raw := el.get("style")
	for _, decl := range strings.Split(raw, ";") {
		if i := strings.Index(decl, ":"); i >= 0 {
			out[strings.ToLower(strings.TrimSpace(decl[:i]))] = strings.TrimSpace(decl[i+1:])
		}
	}
	return out
}

func svgProp(el *svgNode, name string, inherited map[string]string) (string, bool) {
	st := svgStyle(el)
	if v, ok := st[name]; ok {
		return v, true
	}
	if el.has(name) {
		return el.get(name), true
	}
	if inherited != nil {
		v, ok := inherited[name]
		return v, ok
	}
	return "", false
}

// ---------------------------------------------------------------------------
// SVG geometry
// ---------------------------------------------------------------------------

func svgPolyCircle(cx, cy, rx, ry float64, seg int) polygon {
	pts := make(polygon, 0, seg)
	for i := 0; i < seg; i++ {
		a := 2 * math.Pi * float64(i) / float64(seg)
		pts = append(pts, point{cx + rx*math.Cos(a), cy + ry*math.Sin(a)})
	}
	return pts
}

func svgPoints(value string) polygon {
	nums := splitNums(value)
	var pts polygon
	for i := 0; i+1 < len(nums); i += 2 {
		pts = append(pts, point{nums[i], nums[i+1]})
	}
	return pts
}

func svgRoundedRect(x, y, w, h, rx, ry float64) []polygon {
	rx = math.Max(0, math.Min(rx, w/2))
	ry = math.Max(0, math.Min(ry, h/2))
	if rx <= 0 || ry <= 0 {
		return []polygon{{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}}
	}
	var pts polygon
	corners := [][4]float64{
		{x + w - rx, y + ry, -math.Pi / 2, 0},
		{x + w - rx, y + h - ry, 0, math.Pi / 2},
		{x + rx, y + h - ry, math.Pi / 2, math.Pi},
		{x + rx, y + ry, math.Pi, 3 * math.Pi / 2},
	}
	for _, c := range corners {
		for i := 0; i <= svgCorner; i++ {
			a := c[2] + (c[3]-c[2])*float64(i)/float64(svgCorner)
			pts = append(pts, point{c[0] + rx*math.Cos(a), c[1] + ry*math.Sin(a)})
		}
	}
	return []polygon{pts}
}

func svgGeometry(el *svgNode) ([]polygon, bool, bool) {
	tag := el.tagLower()
	switch tag {
	case "path":
		return parsePathData(el.get("d"), 14), true, true
	case "rect":
		x, _ := numOpt(el.attrs, "x")
		y, _ := numOpt(el.attrs, "y")
		w, _ := numOpt(el.attrs, "width")
		h, _ := numOpt(el.attrs, "height")
		if w <= 0 || h <= 0 {
			return nil, false, false
		}
		ry0, hasRy := numOpt(el.attrs, "ry")
		rx := numAttr(el.attrs, "rx", ry0)
		if _, hasRx := numOpt(el.attrs, "rx"); !hasRx {
			rx = ry0
		}
		ry := rx
		if hasRy {
			ry = ry0
		}
		return svgRoundedRect(x, y, w, h, rx, ry), true, true
	case "circle":
		r := numAttr(el.attrs, "r", 0)
		if r <= 0 {
			return nil, false, false
		}
		return []polygon{svgPolyCircle(numAttr(el.attrs, "cx", 0), numAttr(el.attrs, "cy", 0), r, r, svgArcSeg)}, true, true
	case "ellipse":
		rx := numAttr(el.attrs, "rx", 0)
		ry := numAttr(el.attrs, "ry", 0)
		if rx <= 0 || ry <= 0 {
			return nil, false, false
		}
		return []polygon{svgPolyCircle(numAttr(el.attrs, "cx", 0), numAttr(el.attrs, "cy", 0), rx, ry, svgArcSeg)}, true, true
	case "line":
		return []polygon{{{
			numAttr(el.attrs, "x1", 0), numAttr(el.attrs, "y1", 0),
		}, {
			numAttr(el.attrs, "x2", 0), numAttr(el.attrs, "y2", 0),
		}}}, false, true
	case "polyline", "polygon":
		pts := svgPoints(el.get("points"))
		if len(pts) < 2 {
			return nil, false, false
		}
		if tag == "polygon" {
			pts = append(pts, pts[0])
		}
		return []polygon{pts}, tag == "polygon", true
	}
	return nil, false, false
}

var svgTransformItemRe = regexp.MustCompile(`([A-Za-z]+)\s*\(([^)]*)\)`)

func parseSVGTransform(value string) mat {
	m := matIdentity
	if value == "" {
		return m
	}
	for _, hit := range svgTransformItemRe.FindAllStringSubmatch(value, -1) {
		name := strings.ToLower(hit[1])
		nums := splitNums(hit[2])
		var cur mat
		switch name {
		case "matrix":
			if len(nums) < 6 {
				continue
			}
			cur = mat{nums[0], nums[1], nums[2], nums[3], nums[4], nums[5]}
		case "translate":
			tx, ty := 0.0, 0.0
			if len(nums) > 0 {
				tx = nums[0]
			}
			if len(nums) > 1 {
				ty = nums[1]
			}
			cur = mat{1, 0, 0, 1, tx, ty}
		case "scale":
			sx, sy := 1.0, 1.0
			if len(nums) > 0 {
				sx = nums[0]
				sy = sx
			}
			if len(nums) > 1 {
				sy = nums[1]
			}
			cur = mat{sx, 0, 0, sy, 0, 0}
		case "rotate":
			ang := 0.0
			if len(nums) > 0 {
				ang = nums[0] * math.Pi / 180.0
			}
			co, si := math.Cos(ang), math.Sin(ang)
			rot := mat{co, si, -si, co, 0, 0}
			if len(nums) >= 3 {
				cx, cy := nums[1], nums[2]
				cur = matMul(matMul(mat{1, 0, 0, 1, cx, cy}, rot), mat{1, 0, 0, 1, -cx, -cy})
			} else {
				cur = rot
			}
		case "skewx":
			ang := 0.0
			if len(nums) > 0 {
				ang = nums[0] * math.Pi / 180.0
			}
			cur = mat{1, 0, math.Tan(ang), 1, 0, 0}
		case "skewy":
			ang := 0.0
			if len(nums) > 0 {
				ang = nums[0] * math.Pi / 180.0
			}
			cur = mat{1, math.Tan(ang), 0, 1, 0, 0}
		default:
			continue
		}
		m = matMul(m, cur)
	}
	return m
}

var svgSkipTags = map[string]bool{
	"title": true, "desc": true, "metadata": true, "lineargradient": true,
	"radialgradient": true, "clippath": true, "mask": true, "filter": true,
	"pattern": true, "style": true, "symbol": true,
}

func renderSVGNodes(canvas *image.NRGBA, nodes []*svgNode, m mat, scale float64, inherited map[string]string, defs map[string]*svgNode, depth int) {
	if depth > 12 {
		return
	}
	w, h := canvas.Bounds().Dx(), canvas.Bounds().Dy()
	for _, el := range nodes {
		tag := el.tagLower()
		if svgSkipTags[tag] {
			continue
		}
		st := make(map[string]string, len(inherited)+9)
		for k, v := range inherited {
			st[k] = v
		}
		for _, key := range []string{"fill", "stroke", "stroke-width", "fill-opacity", "stroke-opacity", "opacity", "fill-rule", "display", "visibility"} {
			if v, ok := svgProp(el, key, inherited); ok {
				st[key] = v
			}
		}
		if strings.ToLower(st["display"]) == "none" || strings.ToLower(st["visibility"]) == "hidden" {
			continue
		}
		local := matMul(m, parseSVGTransform(el.get("transform")))
		if tag == "use" {
			ref := el.get("href")
			if ref == "" {
				ref = el.get("xlink:href")
			}
			id := strings.TrimPrefix(ref, "#")
			if target, ok := defs[id]; ok && id != "" && id != el.get("data-seen") {
				off := mat{1, 0, 0, 1, numAttr(el.attrs, "x", 0), numAttr(el.attrs, "y", 0)}
				renderSVGNodes(canvas, []*svgNode{target}, matMul(local, off), scale, st, defs, depth+1)
			}
			continue
		}
		if tag == "g" || tag == "svg" || tag == "a" {
			renderSVGNodes(canvas, el.children, local, scale, st, defs, depth+1)
			continue
		}
		subpaths, closed, ok := svgGeometry(el)
		if !ok || len(subpaths) == 0 {
			continue
		}
		polys := make([]polygon, len(subpaths))
		for i, sp := range subpaths {
			polys[i] = matApply(local, sp)
		}
		opacity, okOp := numOpt(st, "opacity")
		if !okOp {
			opacity = 1.0
		}
		opacity = clampF(opacity, 0, 1)
		if opacity <= 0 {
			continue
		}
		if fill, okFill := parseSVGColor(st["fill"], defs, 0); okFill && closed {
			fo, okFo := numOpt(st, "fill-opacity")
			if !okFo {
				fo = 1.0
			}
			fo = clampF(fo, 0, 1) * opacity
			alpha := int(math.Round(float64(fill.a) * fo))
			if alpha > 0 {
				mask := fillMaskDepth(w, h, polys, uint8(alpha))
				if maskHasContent(mask) {
					pasteSolidMask(canvas, fill.r, fill.g, fill.b, mask, w, h, 1.0)
				}
			}
		}
		if stroke, okStroke := parseSVGColor(st["stroke"], defs, 0); okStroke {
			so, okSo := numOpt(st, "stroke-opacity")
			if !okSo {
				so = 1.0
			}
			so = clampF(so, 0, 1) * opacity
			alpha := int(math.Round(float64(stroke.a) * so))
			widthF := numAttr(st, "stroke-width", 1.0) * scale
			width := maxInt(1, int(math.Round(widthF)))
			if alpha > 0 {
				smask := strokeMask(w, h, polys, width, closed)
				pasteSolidMask(canvas, stroke.r, stroke.g, stroke.b, smask, w, h, float64(alpha)/255.0)
			}
		}
	}
}

func maskHasContent(mask []uint8) bool {
	for _, v := range mask {
		if v != 0 {
			return true
		}
	}
	return false
}

type svgView struct {
	hasVB     bool
	vb        [4]float64
	aspect    float64
	intrinsic int
}

func svgViewInfo(root *svgNode) svgView {
	v := svgView{aspect: 1.0, intrinsic: 512}
	vbv := root.get("viewBox")
	if vbv == "" {
		vbv = root.get("viewbox")
	}
	if vbv != "" {
		nums := splitNums(vbv)
		if len(nums) == 4 && nums[2] > 0 && nums[3] > 0 {
			v.hasVB = true
			v.vb = [4]float64{nums[0], nums[1], nums[2], nums[3]}
		}
	}
	var wnum, hnum float64
	hasW, hasH := false, false
	if wv := root.get("width"); wv != "" && !strings.Contains(wv, "%") && !strings.Contains(wv, "em") {
		if f, ok := parseLeadingFloat(wv); ok {
			wnum, hasW = f, true
		}
	}
	if hv := root.get("height"); hv != "" && !strings.Contains(hv, "%") && !strings.Contains(hv, "em") {
		if f, ok := parseLeadingFloat(hv); ok {
			hnum, hasH = f, true
		}
	}
	var bw, bh float64
	if v.hasVB {
		bw, bh = v.vb[2], v.vb[3]
	} else if hasW && hasH {
		bw, bh = wnum, hnum
	} else {
		bw, bh = 512.0, 512.0
	}
	if bw <= 0 || bh <= 0 {
		bw, bh = 512.0, 512.0
	}
	intrinsic := math.Max(bw, bh)
	if v.hasVB {
		if hasW && hasH && wnum > 0 && hnum > 0 {
			intrinsic = math.Max(wnum, hnum)
		} else if (hasW && wnum > 0) || (hasH && hnum > 0) {
			// keeps vb-based intrinsic
		}
	}
	v.aspect = bw / bh
	iv := int(math.Round(intrinsic))
	if iv < svgMinBase {
		iv = svgMinBase
	}
	if iv > svgMaxBase {
		iv = svgMaxBase
	}
	v.intrinsic = iv
	return v
}

// RenderSVGText rasterizes an SVG document to a transparent NRGBA image.
func RenderSVGText(text string, target int) (*image.NRGBA, error) {
	target = clampInt(target, 16, svgMaxBase)
	root, err := parseXMLTree([]byte(text))
	if err != nil {
		return nil, fmt.Errorf("SVG 解析失败：%v", err)
	}
	if root.tagLower() != "svg" {
		return nil, errors.New("不是 SVG 文档")
	}
	vi := svgViewInfo(root)
	var W, H int
	if vi.aspect >= 1 {
		W = target
		H = maxInt(1, int(math.Round(float64(target)/vi.aspect)))
	} else {
		H = target
		W = maxInt(1, int(math.Round(float64(target)*vi.aspect)))
	}
	cw, ch := W*svgSS, H*svgSS
	var base mat
	var scale float64
	if vi.hasVB {
		minx, miny, vw, vh := vi.vb[0], vi.vb[1], vi.vb[2], vi.vb[3]
		preserve := strings.ToLower(strings.TrimSpace(root.get("preserveAspectRatio")))
		if preserve == "" {
			preserve = strings.ToLower(strings.TrimSpace(root.get("preserveaspectratio")))
		}
		var sx, sy float64
		if strings.HasPrefix(preserve, "none") {
			sx, sy = float64(cw)/vw, float64(ch)/vh
		} else {
			s := math.Min(float64(cw)/vw, float64(ch)/vh)
			sx, sy = s, s
		}
		tx := (float64(cw)-vw*sx)/2.0 - minx*sx
		ty := (float64(ch)-vh*sy)/2.0 - miny*sy
		base = mat{sx, 0, 0, sy, tx, ty}
		scale = math.Max(sx, sy)
	} else {
		bw := float64(W) / float64(svgSS)
		bh := float64(H) / float64(svgSS)
		sx, sy := float64(cw)/bw, float64(ch)/bh
		base = mat{sx, 0, 0, sy, 0, 0}
		scale = math.Max(sx, sy)
	}
	defs := map[string]*svgNode{}
	var collect func(n *svgNode)
	collect = func(n *svgNode) {
		if id := n.get("id"); id != "" {
			defs[id] = n
		}
		for _, ch := range n.children {
			collect(ch)
		}
	}
	collect(root)
	canvas := NewRGBA(cw, ch)
	renderSVGNodes(canvas, root.children, base, scale, map[string]string{}, defs, 0)
	return ResizeNRGBA(canvas, W, H), nil
}

func svgViewInfoFromText(data []byte) svgView {
	root, err := parseXMLTree(data)
	if err != nil {
		return svgView{aspect: 1.0, intrinsic: 512}
	}
	return svgViewInfo(root)
}

// SVGVariants renders native variants for every export size.
func SVGVariants(text string, baseImg *image.NRGBA) []*image.NRGBA {
	var out []*image.NRGBA
	if baseImg != nil {
		out = append(out, baseImg)
	}
	for _, size := range SVGVariantSizes {
		if img, err := RenderSVGText(text, size); err == nil {
			out = append(out, img)
		}
	}
	return out
}

func svgDecodeData(data []byte) (string, error) {
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		out, err := gzipDecompress(data)
		if err != nil {
			return "", fmt.Errorf("SVG 解压失败：%v", err)
		}
		data = out
	}
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	return string(data), nil
}

// ExtractSVG renders an SVG file (including gzip .svgz).
func ExtractSVG(path string) (*image.NRGBA, []*image.NRGBA, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, "", newErr("SVG 解析失败：%v", err)
	}
	text, err := svgDecodeData(data)
	if err != nil {
		return nil, nil, "", newErr("%v", err)
	}
	vi := svgViewInfoFromText([]byte(text))
	img, err := RenderSVGText(text, vi.intrinsic)
	if err != nil {
		return nil, nil, "", newErr("%v", err)
	}
	return img, SVGVariants(text, img), basename(path), nil
}

// ExtractSVGBytes renders SVG bytes (network / clipboard).
func ExtractSVGBytes(data []byte) (*image.NRGBA, []*image.NRGBA, error) {
	text, err := svgDecodeData(data)
	if err != nil {
		return nil, nil, err
	}
	vi := svgViewInfoFromText([]byte(text))
	img, err := RenderSVGText(text, vi.intrinsic)
	if err != nil {
		return nil, nil, err
	}
	return img, SVGVariants(text, img), nil
}
