package engine

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// axNode is a node of a decoded Android binary XML document.
type axNode struct {
	Tag      string
	Attrs    map[string]string
	Children []*axNode
}

type axEvent struct {
	start bool
	tag   string
	attrs map[string]string
}

func axmlStrings(data []byte, start int) []string {
	if start < 0 || start+28 > len(data) {
		return nil
	}
	if u16le(data, start) != 0x0001 {
		return nil
	}
	hsize := int(u16le(data, start+2))
	count := int(u32le(data, start+8))
	flags := u32le(data, start+16)
	strStart := int(u32le(data, start+20))
	if count < 0 || count > 1<<24 || hsize < 28 {
		return nil
	}
	offsAt := start + hsize
	if offsAt+count*4 > len(data) {
		return nil
	}
	utf8 := flags&0x100 != 0
	base := start + strStart
	out := make([]string, 0, count)
	for i := 0; i < count; i++ {
		rel := int(u32le(data, offsAt+i*4))
		p := base + rel
		s := ""
		if p >= 0 && p < len(data) {
			if utf8 {
				_, p2 := arscLen8(data, p)
				blen, p3 := arscLen8(data, p2)
				if p3 >= 0 && p3+blen <= len(data) {
					s = strings.ToValidUTF8(string(data[p3:p3+blen]), "")
				}
			} else {
				n, p2 := arscLen16(data, p)
				if p2 >= 0 && n >= 0 && p2+n*2 <= len(data) {
					s = decodeUTF16LE(data[p2 : p2+n*2])
				}
			}
		}
		out = append(out, strings.TrimRight(s, "\x00"))
	}
	return out
}

func axmlStartElement(data []byte, pos int, strings []string) (string, map[string]string) {
	attrs := map[string]string{}
	if pos+24+28 > len(data) {
		return "", attrs
	}
	name := u32le(data, pos+20)
	attrStart := int(u16le(data, pos+24))
	attrSize := int(u16le(data, pos+26))
	attrCount := int(u16le(data, pos+28))
	if attrSize <= 0 {
		attrSize = 20
	}
	a0 := pos + 16 + attrStart
	for i := 0; i < attrCount; i++ {
		a := a0 + i*attrSize
		if a+20 > len(data) {
			break
		}
		aName := u32le(data, a+4)
		raw := u32le(data, a+8)
		dtype := data[a+15]
		dval := u32le(data, a+16)
		key := ""
		if int(aName) < len(strings) {
			key = strings[aName]
		}
		if key == "" {
			continue
		}
		var val string
		switch {
		case dtype == 0x03:
			if raw != 0xFFFFFFFF && int(raw) < len(strings) {
				val = strings[raw]
			}
		case dtype == 0x10 || dtype == 0x11:
			if dval < 0x80000000 {
				val = strconv.FormatUint(uint64(dval), 10)
			} else {
				val = strconv.FormatInt(int64(int32(dval)), 10)
			}
		case dtype == 0x12:
			if dval != 0 {
				val = "true"
			} else {
				val = "false"
			}
		case dtype == 0x01:
			val = fmt.Sprintf("@0x%08x", dval)
		case dtype == 0x04:
			f := float32frombits(dval)
			val = strconv.FormatFloat(float64(f), 'g', -1, 32)
		case dtype >= 0x1C && dtype <= 0x1F:
			val = fmt.Sprintf("#%08x", dval)
		case raw != 0xFFFFFFFF && int(raw) < len(strings):
			val = strings[raw]
		}
		attrs[key] = val
	}
	tag := ""
	if int(name) < len(strings) {
		tag = strings[name]
	}
	return tag, attrs
}

func float32frombits(u uint32) float32 {
	return math.Float32frombits(u)
}

func axmlWalk(data []byte) []axEvent {
	strings := axmlStrings(data, 8)
	limit := int(u32le(data, 4))
	if limit <= 0 || limit > len(data) {
		limit = len(data)
	}
	var out []axEvent
	pos := 8
	for pos+16 <= limit {
		ctype := u16le(data, pos)
		csize := int(u32le(data, pos+4))
		if csize < 8 || pos+csize > len(data) {
			break
		}
		switch ctype {
		case 0x0102:
			tag, attrs := axmlStartElement(data, pos, strings)
			out = append(out, axEvent{start: true, tag: tag, attrs: attrs})
		case 0x0103:
			tag := ""
			if name := u32le(data, pos+20); int(name) < len(strings) {
				tag = strings[name]
			}
			out = append(out, axEvent{start: false, tag: tag})
		}
		pos += csize
	}
	return out
}

type axElem struct {
	Tag   string
	Attrs map[string]string
}

func axmlElements(data []byte) []axElem {
	var out []axElem
	for _, ev := range axmlWalk(data) {
		if ev.start {
			out = append(out, axElem{ev.tag, ev.attrs})
		}
	}
	return out
}

func axmlTree(data []byte) []*axNode {
	var roots []*axNode
	var stack []*axNode
	for _, ev := range axmlWalk(data) {
		if ev.start {
			node := &axNode{Tag: ev.tag, Attrs: ev.attrs}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
			} else {
				roots = append(roots, node)
			}
			stack = append(stack, node)
		} else if len(stack) > 0 {
			stack = stack[:len(stack)-1]
		}
	}
	return roots
}

var textManifestTagRe = regexp.MustCompile(`<([\w.-]+)([^>]*)/?>`)
var textManifestAttrRe = regexp.MustCompile(`([\w:.-]+)\s*=\s*"([^"]*)"`)

// textManifestElements parses plain-text XML manifests (a few hand-made packages).
func textManifestElements(data []byte) []axElem {
	text := string(data)
	var out []axElem
	for _, m := range textManifestTagRe.FindAllStringSubmatch(text, -1) {
		attrs := map[string]string{}
		for _, a := range textManifestAttrRe.FindAllStringSubmatch(m[2], -1) {
			key := a[1]
			if i := strings.LastIndex(key, ":"); i >= 0 {
				key = key[i+1:]
			}
			attrs[key] = a[2]
		}
		out = append(out, axElem{m[1], attrs})
	}
	return out
}

func localTag(tag string) string {
	if i := strings.LastIndex(tag, "}"); i >= 0 {
		tag = tag[i+1:]
	}
	if i := strings.LastIndex(tag, ":"); i >= 0 {
		tag = tag[i+1:]
	}
	return strings.ToLower(tag)
}
