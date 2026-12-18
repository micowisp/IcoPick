package engine

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
	"regexp"
	"strconv"
	"strings"
)

type drawable struct {
	img *image.NRGBA
	col color.NRGBA
}

func drawableImg(img *image.NRGBA) *drawable { return &drawable{img: img} }

func drawableCol(rgb [3]uint8) *drawable {
	return &drawable{col: color.NRGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 255}}
}

func memberKind(a *archive, name string) string {
	if name == "" {
		return ""
	}
	head := a.head(name, 16)
	if len(head) >= 8 && bytes.Equal(head[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return "image"
	}
	if len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF {
		return "image"
	}
	if len(head) >= 6 && (string(head[:6]) == "GIF87a" || string(head[:6]) == "GIF89a") {
		return "image"
	}
	if len(head) >= 2 && head[0] == 'B' && head[1] == 'M' {
		return "image"
	}
	if len(head) >= 4 && (string(head[:4]) == "II*\x00" || string(head[:4]) == "MM\x00*") {
		return "image"
	}
	if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		return "image"
	}
	if len(head) >= 2 && head[0] == 0x03 && head[1] == 0x00 {
		return "xml"
	}
	if len(head) >= 1 && head[0] == '<' {
		return "xml"
	}
	return ""
}

func parseHexColor(text string) ([3]uint8, bool) {
	s := strings.TrimLeft(strings.TrimSpace(text), "#")
	var out [3]uint8
	switch len(s) {
	case 3:
		for i := 0; i < 3; i++ {
			v, ok := parseHex2(string([]byte{s[i], s[i]}))
			if !ok {
				return out, false
			}
			out[i] = uint8(v)
		}
		return out, true
	case 4:
		for i := 0; i < 3; i++ {
			v, ok := parseHex2(string([]byte{s[i+1], s[i+1]}))
			if !ok {
				return out, false
			}
			out[i] = uint8(v)
		}
		return out, true
	case 6:
		for i := 0; i < 3; i++ {
			v, ok := parseHex2(s[i*2 : i*2+2])
			if !ok {
				return out, false
			}
			out[i] = uint8(v)
		}
		return out, true
	case 8:
		for i := 0; i < 3; i++ {
			v, ok := parseHex2(s[i*2+2 : i*2+4])
			if !ok {
				return out, false
			}
			out[i] = uint8(v)
		}
		return out, true
	}
	return out, false
}

var hexRidRe = regexp.MustCompile(`^@?0x([0-9a-fA-F]{6,8})$`)

// ridFromValue normalizes android:icon values ( @0x7f0f0000 / @mipmap/ic_launcher / ic_launcher ).
func ridFromValue(table *ArscTable, value string) uint32 {
	text := strings.TrimSpace(value)
	if text == "" {
		return 0
	}
	if m := hexRidRe.FindStringSubmatch(text); m != nil {
		if v, err := strconv.ParseUint(m[1], 16, 32); err == nil {
			return uint32(v)
		}
		return 0
	}
	text = strings.TrimPrefix(text, "@")
	if i := strings.Index(text, "/"); i >= 0 {
		text = text[i+1:]
	}
	if table == nil {
		return 0
	}
	return table.FindByName(text)
}

func xmlRootNodeOf(a *archive, path string) *axNode {
	data := a.readBytes(path)
	if len(data) == 0 || data[0] == '<' {
		return nil
	}
	tree := axmlTree(data)
	if len(tree) == 0 {
		return nil
	}
	return tree[0]
}

func colorFromNode(a *archive, table *ArscTable, node *axNode, depth int) ([3]uint8, bool) {
	if depth > 4 || node == nil {
		return [3]uint8{}, false
	}
	for _, key := range []string{"color", "startColor", "centerColor", "endColor"} {
		value := node.Attrs[key]
		if value == "" {
			continue
		}
		if c, ok := vecColor(a, table, value, depth+1); ok {
			return c, true
		}
	}
	for _, child := range node.Children {
		if c, ok := colorFromNode(a, table, child, depth+1); ok {
			return c, true
		}
	}
	return [3]uint8{}, false
}

func vecColor(a *archive, table *ArscTable, value string, depth int) ([3]uint8, bool) {
	if value == "" || depth > 4 {
		return [3]uint8{}, false
	}
	if strings.HasPrefix(value, "#") {
		return parseHexColor(value)
	}
	rid := ridFromValue(table, value)
	if rid == 0 || table == nil {
		return [3]uint8{}, false
	}
	var texts, refs []string
	for _, entry := range table.Entries(rid) {
		if entry.Complex {
			for i := range entry.Maps {
				if c, ok := table.ColorOf(&entry.Maps[i].Value); ok {
					return c, true
				}
			}
			continue
		}
		if entry.Value == nil {
			continue
		}
		if c, ok := table.ColorOf(entry.Value); ok {
			return c, true
		}
		if entry.Value.Type == ArscTypeReference {
			refs = append(refs, fmt.Sprintf("@0x%08x", entry.Value.Data))
		} else if text := table.TextOf(entry.Value); text != "" {
			texts = append(texts, text)
		}
	}
	for _, ref := range refs {
		if c, ok := vecColor(a, table, ref, depth+1); ok {
			return c, true
		}
	}
	for _, text := range texts {
		if node := xmlRootNodeOf(a, text); node != nil {
			if c, ok := colorFromNode(a, table, node, depth+1); ok {
				return c, true
			}
		}
	}
	return [3]uint8{}, false
}

func vecInlineColor(a *archive, table *ArscTable, children []*axNode, want string) ([3]uint8, bool) {
	for _, child := range children {
		name := localTag(child.Tag)
		target := ""
		if nm := child.Attrs["name"]; nm != "" {
			if i := strings.LastIndex(nm, ":"); i >= 0 {
				target = strings.ToLower(nm[i+1:])
			} else {
				target = strings.ToLower(nm)
			}
		}
		if (name == "attr" || name == "gradient") && (target == "" || strings.Contains(target, want)) {
			if c, ok := colorFromNode(a, table, child, 0); ok {
				return c, true
			}
		}
	}
	return [3]uint8{}, false
}

func vecDrawPath(canvas *image.NRGBA, node *axNode, table *ArscTable, a *archive, matrix mat, scale float64) {
	subpaths := parsePathData(node.Attrs["pathData"], 14)
	if len(subpaths) == 0 {
		return
	}
	polys := make([]polygon, len(subpaths))
	for i, sp := range subpaths {
		polys[i] = matApply(matrix, sp)
	}
	side := canvas.Bounds().Dx()
	fill, ok := vecColor(a, table, node.Attrs["fillColor"], 0)
	if !ok && len(node.Children) > 0 {
		fill, ok = vecInlineColor(a, table, node.Children, "fillcolor")
	}
	if ok {
		alpha := clampF(numAttr(node.Attrs, "fillAlpha", 1.0), 0, 1)
		mask := fillMaskDepth(side, side, polys, uint8(int(255*alpha)))
		pasteSolidMask(canvas, fill[0], fill[1], fill[2], mask, side, side, 1.0)
	}
	stroke, sok := vecColor(a, table, node.Attrs["strokeColor"], 0)
	if !sok && len(node.Children) > 0 {
		stroke, sok = vecInlineColor(a, table, node.Children, "strokecolor")
	}
	if sok {
		width := maxInt(1, int(math.Round(numAttr(node.Attrs, "strokeWidth", 0)*scale)))
		sAlpha := clampF(numAttr(node.Attrs, "strokeAlpha", 1.0), 0, 1)
		mask := strokeMask(side, side, polys, width, false)
		pasteSolidMask(canvas, stroke[0], stroke[1], stroke[2], mask, side, side, sAlpha)
	}
}

func vecDrawNodes(canvas *image.NRGBA, nodes []*axNode, table *ArscTable, a *archive, matrix mat, scale float64, depth int) {
	if depth > 6 {
		return
	}
	for _, node := range nodes {
		name := localTag(node.Tag)
		switch {
		case name == "group":
			m := vecMatrix(node.Attrs, &matrix)
			vecDrawNodes(canvas, node.Children, table, a, m, scale, depth+1)
		case name == "path":
			vecDrawPath(canvas, node, table, a, matrix, scale)
		case len(node.Children) > 0:
			vecDrawNodes(canvas, node.Children, table, a, matrix, scale, depth+1)
		}
	}
}

func vectorRender(a *archive, node *axNode, table *ArscTable, target int) *image.NRGBA {
	if node == nil {
		return nil
	}
	vw := numAttr(node.Attrs, "viewportWidth", 0)
	vh := numAttr(node.Attrs, "viewportHeight", 0)
	if vw <= 0 || vh <= 0 {
		return nil
	}
	target = clampInt(target, 48, 1024)
	ss := 2
	side := target * ss
	scale := float64(side) / math.Max(vw, vh)
	canvas := NewRGBA(side, side)
	base := mat{scale, 0, 0, scale, 0, 0}
	vecDrawNodes(canvas, node.Children, table, a, base, scale, 0)
	return ResizeNRGBA(canvas, target, target)
}

func vectorImage(a *archive, data []byte, table *ArscTable, target int) *image.NRGBA {
	tree := axmlTree(data)
	if len(tree) == 0 {
		return nil
	}
	if localTag(tree[0].Tag) != "vector" {
		return nil
	}
	return vectorRender(a, tree[0], table, target)
}

func compositeDrawable(fg *drawable, bg *drawable) *image.NRGBA {
	side := maxInt(fg.img.Bounds().Dx(), fg.img.Bounds().Dy())
	if bg == nil {
		return CompositeColor(fg.img, color.NRGBA{0, 0, 0, 0})
	}
	if bg.img != nil {
		return CompositeImage(fg.img, bg.img)
	}
	_ = side
	return CompositeColor(fg.img, bg.col)
}

func drawableFromRID(a *archive, table *ArscTable, rid uint32, depth int) *drawable {
	if depth > 4 || rid == 0 || table == nil {
		return nil
	}
	var imgs []*image.NRGBA
	var colors [][3]uint8
	var xmls []string
	for _, entry := range table.Entries(rid) {
		if entry.Complex {
			for i := range entry.Maps {
				if c, ok := table.ColorOf(&entry.Maps[i].Value); ok {
					colors = append(colors, c)
				}
			}
			continue
		}
		if entry.Value == nil {
			continue
		}
		if c, ok := table.ColorOf(entry.Value); ok {
			colors = append(colors, c)
			continue
		}
		if entry.Value.Type == ArscTypeReference {
			got := drawableFromRID(a, table, entry.Value.Data, depth+1)
			if got != nil {
				if got.img != nil {
					imgs = append(imgs, got.img)
				} else {
					colors = append(colors, [3]uint8{got.col.R, got.col.G, got.col.B})
				}
			}
			continue
		}
		text := table.TextOf(entry.Value)
		switch memberKind(a, text) {
		case "image":
			if img := DecodeImage(a.readBytes(text)); img != nil {
				imgs = append(imgs, img)
			}
		case "xml":
			xmls = append(xmls, text)
		}
	}
	if len(imgs) > 0 {
		best := imgs[0]
		for _, im := range imgs[1:] {
			if im.Bounds().Dx()*im.Bounds().Dy() > best.Bounds().Dx()*best.Bounds().Dy() {
				best = im
			}
		}
		return drawableImg(best)
	}
	for _, path := range xmls {
		if got := drawableFromXML(a, table, path, depth+1); got != nil {
			return got
		}
	}
	if len(colors) > 0 {
		return drawableCol(colors[0])
	}
	return nil
}

func drawableFromXML(a *archive, table *ArscTable, path string, depth int) *drawable {
	if depth > 5 {
		return nil
	}
	data := a.readBytes(path)
	if len(data) == 0 {
		return nil
	}
	if data[0] == '<' {
		return drawableFromTextXML(a, table, data, depth)
	}
	tree := axmlTree(data)
	if len(tree) == 0 {
		return nil
	}
	return drawableFromNode(a, table, tree[0], depth)
}

func drawableFromTextXML(a *archive, table *ArscTable, data []byte, depth int) *drawable {
	elems := textManifestElements(data)
	if len(elems) == 0 {
		return nil
	}
	if localTag(elems[0].Tag) == "vector" {
		return nil
	}
	for _, sub := range elems[1:] {
		switch localTag(sub.Tag) {
		case "foreground", "background", "item", "bitmap", "inset", "drawable":
			if got := drawableFromAttrs(a, table, sub.Attrs, depth+1); got != nil {
				return got
			}
		}
	}
	return drawableFromAttrs(a, table, elems[0].Attrs, depth+1)
}

func namedChild(nodes []*axNode, name string) *axNode {
	for _, n := range nodes {
		if localTag(n.Tag) == name {
			return n
		}
	}
	return nil
}

func drawableFromNode(a *archive, table *ArscTable, node *axNode, depth int) *drawable {
	if depth > 5 || node == nil {
		return nil
	}
	name := localTag(node.Tag)
	switch name {
	case "adaptive-icon":
		var fg, bg *drawable
		for _, child := range node.Children {
			cname := localTag(child.Tag)
			if cname == "foreground" && fg == nil {
				fg = drawableFromNode(a, table, child, depth+1)
			} else if cname == "background" && bg == nil {
				bg = drawableFromNode(a, table, child, depth+1)
			}
		}
		if fg != nil && fg.img == nil {
			fg = nil
		}
		if fg == nil && bg == nil {
			return nil
		}
		if fg == nil {
			if bg.img != nil {
				return bg
			}
			return nil
		}
		canvas := compositeDrawable(fg, bg)
		return drawableImg(CropToContent(canvas, fg.img, 0.08))
	case "vector":
		img := vectorRender(a, node, table, 432)
		if img == nil {
			return nil
		}
		return drawableImg(img)
	case "shape":
		for _, child := range node.Children {
			if localTag(child.Tag) == "solid" {
				if c, ok := vecColor(a, table, child.Attrs["color"], 0); ok {
					return drawableCol(c)
				}
			}
		}
		return nil
	}
	if got := drawableFromAttrs(a, table, node.Attrs, depth+1); got != nil {
		return got
	}
	for _, child := range node.Children {
		if got := drawableFromNode(a, table, child, depth+1); got != nil {
			return got
		}
	}
	return nil
}

func drawableFromAttrs(a *archive, table *ArscTable, attrs map[string]string, depth int) *drawable {
	for _, key := range []string{"drawable", "color", "src", "path"} {
		value := attrs[key]
		if value == "" {
			continue
		}
		if strings.HasPrefix(value, "#") {
			if c, ok := parseHexColor(value); ok {
				return drawableCol(c)
			}
		}
		if rid := ridFromValue(table, value); rid != 0 {
			return drawableFromRID(a, table, rid, depth+1)
		}
	}
	return nil
}

var xmlTagRe = regexp.MustCompile(`<([\w:.-]+)`)

func xmlRootTag(a *archive, path string) string {
	data := a.readBytes(path)
	if len(data) == 0 {
		return ""
	}
	if data[0] == '<' {
		if m := xmlTagRe.FindStringSubmatch(string(data)); m != nil {
			return localTag(m[1])
		}
		return ""
	}
	tree := axmlTree(data)
	if len(tree) == 0 {
		return ""
	}
	return localTag(tree[0].Tag)
}
