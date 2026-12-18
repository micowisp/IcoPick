package engine

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
)

const (
	ArscNoEntry       = 0xFFFFFFFF
	arscEmptyOffset16 = 0xFFFF

	ArscTypeReference  = 0x01
	ArscTypeString     = 0x03
	ArscTypeIntDec     = 0x10
	ArscTypeIntHex     = 0x11
	ArscTypeIntBoolean = 0x12
	arscTypeColorARGB8 = 0x1C
	arscTypeColorRGB8  = 0x1D
	arscTypeColorARGB4 = 0x1E
	arscTypeColorRGB4  = 0x1F
	arscFlagComplex    = 0x0001
	arscTypeFlagSparse = 0x01
	arscTypeFlagOff16  = 0x02
	arscDensityAny     = 0x0000
	arscDensityNoDPI   = 0xFFFF
	arscDensityAnyDPI  = 0xFFFE
)

// ResValue is a Res_value: type + raw 32-bit data.
type ResValue struct {
	Type uint8
	Data uint32
}

// ResConfig holds the config fields relevant for choosing the best asset.
type ResConfig struct {
	Density uint16
	SDK     uint16
	Locale  string
}

// ResMap is one entry of a complex resource (e.g. adaptive-icon foreground/background).
type ResMap struct {
	Name  uint32
	Value ResValue
}

// ResEntry is one resource entry under a specific configuration.
type ResEntry struct {
	Config  ResConfig
	Complex bool
	Value   *ResValue
	Maps    []ResMap
	Name    string
}

// ArscPackage is a package inside resources.arsc.
type ArscPackage struct {
	ID        uint32
	Name      string
	TypeNames []string
	KeyNames  []string
	Entries   map[uint32][]*ResEntry // key = typeID<<16 | entryID
	ByName    map[[2]string][2]uint32
}

func (p *ArscPackage) TypeName(typeID uint32) string {
	idx := int(typeID) - 1
	if idx >= 0 && idx < len(p.TypeNames) {
		return p.TypeNames[idx]
	}
	return ""
}

func (p *ArscPackage) label(typeID, entryID uint32) string {
	tname := p.TypeName(typeID)
	metas := p.Entries[(typeID<<16)|(entryID&0xFFFF)]
	ename := ""
	if len(metas) > 0 {
		ename = metas[0].Name
	}
	if tname != "" {
		return tname + "/" + ename
	}
	return ename
}

// ArscTable is a read-only view of resources.arsc.
type ArscTable struct {
	Strings  []string
	Packages map[uint32]*ArscPackage
}

func resKey(typeID, entryID uint32) uint32 { return (typeID << 16) | (entryID & 0xFFFF) }

func u16le(d []byte, off int) uint32 {
	if off < 0 || off+2 > len(d) {
		return 0
	}
	return uint32(binary.LittleEndian.Uint16(d[off : off+2]))
}

func u32le(d []byte, off int) uint32 {
	if off < 0 || off+4 > len(d) {
		return 0
	}
	return binary.LittleEndian.Uint32(d[off : off+4])
}

func arscLen8(d []byte, p int) (int, int) {
	if p >= len(d) {
		return 0, p
	}
	n := int(d[p])
	if n&0x80 != 0 {
		if p+1 >= len(d) {
			return 0, p + 2
		}
		return ((n & 0x7F) << 8) | int(d[p+1]), p + 2
	}
	return n, p + 1
}

func arscLen16(d []byte, p int) (int, int) {
	if p+2 > len(d) {
		return 0, p
	}
	n := int(binary.LittleEndian.Uint16(d[p : p+2]))
	if n&0x8000 != 0 {
		if p+4 > len(d) {
			return 0, p + 4
		}
		return ((n & 0x7FFF) << 16) | int(binary.LittleEndian.Uint16(d[p+2:p+4])), p + 4
	}
	return n, p + 2
}

func parseStringPool(data []byte, start int) []string {
	if start < 0 || start+28 > len(data) {
		return nil
	}
	ctype := u16le(data, start)
	if ctype != 0x0001 {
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
				chars, p2 := arscLen16(data, p)
				if p2 >= 0 && chars >= 0 && p2+chars*2 <= len(data) {
					s = decodeUTF16LE(data[p2 : p2+chars*2])
				}
			}
		}
		out = append(out, strings.TrimRight(s, "\x00"))
	}
	return out
}

func parseResConfig(data []byte, off int) ResConfig {
	cfg := ResConfig{Density: arscDensityAny}
	if off < 0 || off+4 > len(data) {
		return cfg
	}
	size := int(u32le(data, off))
	if size >= 12 && off+12 <= len(data) {
		lang := data[off+8 : off+10]
		country := data[off+10 : off+12]
		if lang[0] != 0 {
			ls := strings.TrimRight(strings.ToValidUTF8(string(lang), ""), "\x00")
			cs := strings.TrimRight(strings.ToValidUTF8(string(country), ""), "\x00")
			if cs != "" {
				cfg.Locale = ls + "-" + cs
			} else {
				cfg.Locale = ls
			}
		}
	}
	if size >= 16 && off+16 <= len(data) {
		cfg.Density = uint16(u16le(data, off+14))
	}
	if size >= 26 && off+26 <= len(data) {
		cfg.SDK = uint16(u16le(data, off+24))
	}
	return cfg
}

// ParseArscTable parses resources.arsc data.
func ParseArscTable(data []byte) (*ArscTable, error) {
	if len(data) < 12 {
		return nil, fmt.Errorf("resources.arsc 太短")
	}
	ctype := u16le(data, 0)
	hsize := int(u16le(data, 2))
	csize := int(u32le(data, 4))
	if ctype != 0x0002 {
		return nil, fmt.Errorf("不是 resources.arsc")
	}
	limit := csize
	if limit <= 0 || limit > len(data) {
		limit = len(data)
	}
	table := &ArscTable{Packages: map[uint32]*ArscPackage{}}
	pos := hsize
	table.Strings = parseStringPool(data, pos)
	if len(table.Strings) > 0 {
		pos += int(u32le(data, pos+4))
	}
	for pos+8 <= limit {
		ctype := u16le(data, pos)
		chsize := int(u16le(data, pos+2))
		chunk := int(u32le(data, pos+4))
		if chunk < 8 {
			break
		}
		if ctype == 0x0200 {
			func() {
				defer func() { _ = recover() }()
				parseArscPackage(table, data, pos, chsize, chunk)
			}()
		}
		pos += chunk
	}
	return table, nil
}

func salvagePools(pkg *ArscPackage, data []byte, pos, end int) {
	var found []int
	for pos+8 <= end && len(found) < 2 {
		ctype := u16le(data, pos)
		chunk := int(u32le(data, pos+4))
		if chunk < 8 {
			break
		}
		if ctype == 0x0001 {
			found = append(found, pos)
		} else if len(found) > 0 {
			break
		}
		pos += chunk
	}
	if len(found) > 0 {
		pkg.TypeNames = parseStringPool(data, found[0])
	}
	if len(found) > 1 {
		pkg.KeyNames = parseStringPool(data, found[1])
	}
}

func parseArscPackage(table *ArscTable, data []byte, start, hsize, size int) {
	if start+12 > len(data) {
		return
	}
	pid := u32le(data, start+8)
	nameRaw := make([]byte, 0, 256)
	nameEnd := start + 12 + 256
	if nameEnd > len(data) {
		nameEnd = len(data)
	}
	if start+12 < nameEnd {
		nameRaw = data[start+12 : nameEnd]
	}
	name := decodeUTF16LE(nameRaw)
	if i := strings.IndexByte(name, 0); i >= 0 {
		name = name[:i]
	}
	pkg := &ArscPackage{
		ID:      pid,
		Name:    name,
		Entries: map[uint32][]*ResEntry{},
		ByName:  map[[2]string][2]uint32{},
	}
	if hsize >= 156 && start+156 <= len(data) {
		tstr := int(u32le(data, start+140))
		kstr := int(u32le(data, start+148))
		if tstr != 0 {
			pkg.TypeNames = parseStringPool(data, start+tstr)
		}
		if kstr != 0 {
			pkg.KeyNames = parseStringPool(data, start+kstr)
		}
	}
	end := start + size
	if end > len(data) {
		end = len(data)
	}
	if len(pkg.TypeNames) == 0 && len(pkg.KeyNames) == 0 {
		salvagePools(pkg, data, start+hsize, end)
	}
	pos := start + hsize
	for pos+8 <= end {
		ctype := u16le(data, pos)
		chsize := int(u16le(data, pos+2))
		chunk := int(u32le(data, pos+4))
		if chunk < 8 {
			break
		}
		if ctype == 0x0201 {
			func() {
				defer func() { _ = recover() }()
				parseArscType(pkg, data, pos, chsize, chunk)
			}()
		}
		pos += chunk
	}
	refreshNameIndex(pkg)
	table.Packages[pkg.ID] = pkg
}

type arscPair struct {
	entryID uint32
	off     int
	valid   bool
}

func parseArscType(pkg *ArscPackage, data []byte, start, hsize, size int) {
	if start+20 > len(data) {
		return
	}
	typeID := uint32(data[start+8])
	flags := data[start+9]
	entryCount := int(u32le(data, start+12))
	entriesStart := int(u32le(data, start+16))
	cfg := parseResConfig(data, start+20)
	offsetsAt := start + hsize
	entriesAt := start + entriesStart
	chunkEnd := start + size
	if chunkEnd > len(data) {
		chunkEnd = len(data)
	}
	if entryCount < 0 || entryCount > 1<<22 {
		return
	}
	var pairs []arscPair
	if flags&arscTypeFlagSparse != 0 {
		if offsetsAt+entryCount*4 > len(data) {
			return
		}
		for i := 0; i < entryCount; i++ {
			idx := uint32(binary.LittleEndian.Uint16(data[offsetsAt+4*i : offsetsAt+4*i+2]))
			off := int(binary.LittleEndian.Uint16(data[offsetsAt+4*i+2:offsetsAt+4*i+4])) * 4
			pairs = append(pairs, arscPair{idx, off, true})
		}
	} else if flags&arscTypeFlagOff16 != 0 {
		if offsetsAt+entryCount*2 > len(data) {
			return
		}
		for i := 0; i < entryCount; i++ {
			off := int(binary.LittleEndian.Uint16(data[offsetsAt+2*i : offsetsAt+2*i+2]))
			if off == arscEmptyOffset16 {
				pairs = append(pairs, arscPair{uint32(i), 0, false})
			} else {
				pairs = append(pairs, arscPair{uint32(i), off * 4, true})
			}
		}
	} else {
		if offsetsAt+entryCount*4 > len(data) {
			return
		}
		for i := 0; i < entryCount; i++ {
			off := u32le(data, offsetsAt+4*i)
			if off == ArscNoEntry {
				pairs = append(pairs, arscPair{uint32(i), 0, false})
			} else {
				pairs = append(pairs, arscPair{uint32(i), int(off), true})
			}
		}
	}
	for _, pr := range pairs {
		if !pr.valid {
			continue
		}
		p := entriesAt + pr.off
		if p < 0 || p+8 > chunkEnd {
			continue
		}
		eflags := binary.LittleEndian.Uint16(data[p+2 : p+4])
		key := u32le(data, p+4)
		entryName := ""
		if int(key) < len(pkg.KeyNames) {
			entryName = pkg.KeyNames[key]
		}
		var entry *ResEntry
		if eflags&arscFlagComplex != 0 {
			if p+16 > chunkEnd {
				continue
			}
			count := int(u32le(data, p+12))
			var maps []ResMap
			q := p + 16
			for i := 0; i < count; i++ {
				if q+12 > chunkEnd {
					break
				}
				mname := u32le(data, q)
				vtype := data[q+7]
				vdata := u32le(data, q+8)
				maps = append(maps, ResMap{Name: mname, Value: ResValue{vtype, vdata}})
				q += 12
			}
			entry = &ResEntry{Config: cfg, Complex: true, Maps: maps, Name: entryName}
		} else {
			if p+16 > chunkEnd {
				continue
			}
			vtype := data[p+11]
			vdata := u32le(data, p+12)
			entry = &ResEntry{Config: cfg, Complex: false, Value: &ResValue{vtype, vdata}, Name: entryName}
		}
		k := resKey(typeID, pr.entryID)
		pkg.Entries[k] = append(pkg.Entries[k], entry)
	}
}

func refreshNameIndex(pkg *ArscPackage) {
	for k, metas := range pkg.Entries {
		if len(metas) == 0 || metas[0].Name == "" {
			continue
		}
		tid := (k >> 16) & 0xFFFF
		eid := k & 0xFFFF
		tname := pkg.TypeName(tid)
		key := [2]string{tname, metas[0].Name}
		if _, ok := pkg.ByName[key]; !ok {
			pkg.ByName[key] = [2]uint32{tid, eid}
		}
	}
}

// Pkg returns the package owning rid.
func (t *ArscTable) Pkg(rid uint32) *ArscPackage {
	if t == nil {
		return nil
	}
	return t.Packages[(rid>>24)&0xFF]
}

// Entries returns all configuration entries for a resource id.
func (t *ArscTable) Entries(rid uint32) []*ResEntry {
	pkg := t.Pkg(rid)
	if pkg == nil {
		return nil
	}
	return pkg.Entries[resKey((rid>>16)&0xFF, rid&0xFFFF)]
}

// Label returns "mipmap/ic_launcher" style names.
func (t *ArscTable) Label(rid uint32) string {
	pkg := t.Pkg(rid)
	if pkg == nil {
		return fmt.Sprintf("0x%08x", rid)
	}
	name := pkg.label((rid>>16)&0xFF, rid&0xFFFF)
	if name == "" {
		return fmt.Sprintf("0x%08x", rid)
	}
	return name
}

func (t *ArscTable) NameOf(rid uint32) string {
	metas := t.Entries(rid)
	if len(metas) == 0 {
		return ""
	}
	return metas[0].Name
}

// FindByName locates a resource id by entry name (e.g. android:icon="@mipmap/ic_launcher").
func (t *ArscTable) FindByName(name string, prefer ...string) uint32 {
	if t == nil {
		return 0
	}
	if len(prefer) == 0 {
		prefer = []string{"mipmap", "drawable", "mipmap-anydpi"}
	}
	target := strings.ToLower(strings.TrimSpace(name))
	if target == "" {
		return 0
	}
	type hit struct {
		prio int
		pid  uint32
		tid  uint32
		eid  uint32
	}
	var hits []hit
	for _, pkg := range t.Packages {
		for key, val := range pkg.ByName {
			if strings.ToLower(key[1]) != target {
				continue
			}
			prio := 3
			tl := strings.ToLower(key[0])
			for i, p := range prefer {
				if strings.HasPrefix(tl, p) {
					prio = i
					break
				}
			}
			hits = append(hits, hit{prio, pkg.ID, val[0], val[1]})
		}
	}
	if len(hits) == 0 {
		return 0
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].prio != hits[j].prio {
			return hits[i].prio < hits[j].prio
		}
		if hits[i].pid != hits[j].pid {
			return hits[i].pid < hits[j].pid
		}
		if hits[i].tid != hits[j].tid {
			return hits[i].tid < hits[j].tid
		}
		return hits[i].eid < hits[j].eid
	})
	h := hits[0]
	return (h.pid << 24) | (h.tid << 16) | h.eid
}

func (t *ArscTable) String(idx uint32) string {
	if t != nil && int(idx) < len(t.Strings) {
		return t.Strings[idx]
	}
	return ""
}

func (t *ArscTable) TextOf(v *ResValue) string {
	if v == nil {
		return ""
	}
	switch v.Type {
	case ArscTypeString:
		return t.String(v.Data)
	case ArscTypeIntDec, ArscTypeIntHex:
		return fmtUint(v.Data)
	}
	return ""
}

// ColorOf converts color-typed values to RGB.
func (t *ArscTable) ColorOf(v *ResValue) ([3]uint8, bool) {
	if v == nil {
		return [3]uint8{}, false
	}
	raw := v.Data
	switch v.Type {
	case arscTypeColorARGB8, arscTypeColorRGB8:
		return [3]uint8{uint8((raw >> 16) & 0xFF), uint8((raw >> 8) & 0xFF), uint8(raw & 0xFF)}, true
	case arscTypeColorARGB4, arscTypeColorRGB4:
		r := uint8(((raw >> 8) & 0xF) * 17)
		g := uint8(((raw >> 4) & 0xF) * 17)
		b := uint8((raw & 0xF) * 17)
		return [3]uint8{r, g, b}, true
	}
	return [3]uint8{}, false
}
