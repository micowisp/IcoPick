package engine

import (
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"unicode/utf16"
)

const (
	cfbEndOfChain = 0xFFFFFFFE
	cfbFreeSect   = 0xFFFFFFFF
	cfbTypeStore  = 1
	cfbTypeStream = 2
	cfbTypeRoot   = 5
)

type cfbEntry struct {
	name  string
	etype byte
	left  uint32
	right uint32
	child uint32
	start uint32
	size  uint64
}

// CFBStream describes a stream inside an OLE compound file.
type CFBStream struct {
	Name string
	Size uint64
}

// CompoundFile is a read-only OLE Compound File (MSI, doc, ...) reader.
type CompoundFile struct {
	data       []byte
	f          *os.File
	size       int64
	head       []byte
	index      map[string]*cfbEntry
	major      uint16
	sectorSize int
	miniSize   int
	miniCutoff uint32
	fat        []uint32
	entries    []*cfbEntry
	minifat    []uint32
	miniStream []byte
}

// OpenCompoundFile opens a compound file and reads its sectors lazily.
func OpenCompoundFile(path string) (*CompoundFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	cf, err := parseCompoundFile(f, nil, st.Size())
	if err != nil {
		f.Close()
		return nil, err
	}
	return cf, nil
}

// Close releases the underlying file handle of a lazily opened compound file.
func (cf *CompoundFile) Close() {
	if cf.f != nil {
		cf.f.Close()
		cf.f = nil
	}
}

// ParseCompoundFile parses an in-memory OLE compound file.
func ParseCompoundFile(data []byte) (*CompoundFile, error) {
	return parseCompoundFile(nil, data, int64(len(data)))
}

func parseCompoundFile(f *os.File, data []byte, size int64) (*CompoundFile, error) {
	if size < 8 {
		return nil, errors.New("不是 OLE 复合文档")
	}
	var head []byte
	if data != nil {
		head = data
	} else {
		head = make([]byte, 512)
		if size < 512 {
			return nil, errors.New("文件过短")
		}
		if _, err := f.ReadAt(head, 0); err != nil {
			return nil, err
		}
	}
	if !(head[0] == 0xD0 && head[1] == 0xCF && head[2] == 0x11 && head[3] == 0xE0 &&
		head[4] == 0xA1 && head[5] == 0xB1 && head[6] == 0x1A && head[7] == 0xE1) {
		return nil, errors.New("不是 OLE 复合文档")
	}
	if len(head) < 512 {
		return nil, errors.New("文件过短")
	}
	cf := &CompoundFile{data: data, f: f, size: size, head: head[:512]}
	cf.major = binary.LittleEndian.Uint16(head[26:28])
	secShift := binary.LittleEndian.Uint16(head[30:32])
	miniShift := binary.LittleEndian.Uint16(head[32:34])
	if secShift != 9 && secShift != 12 {
		return nil, newErr("扇区大小异常：2^%d", secShift)
	}
	if miniShift < 1 || miniShift > 12 {
		return nil, newErr("扇区大小异常：2^%d", miniShift)
	}
	cf.sectorSize = 1 << secShift
	cf.miniSize = 1 << miniShift
	firstDir := binary.LittleEndian.Uint32(head[48:52])
	cf.miniCutoff = binary.LittleEndian.Uint32(head[56:60])
	firstMinifat := binary.LittleEndian.Uint32(head[60:64])
	firstDifat := binary.LittleEndian.Uint32(head[68:72])
	cf.fat = cf.loadFAT(firstDifat)
	cf.entries = cf.loadDir(firstDir)
	cf.minifat = cf.loadMinifat(firstMinifat)
	if len(cf.entries) > 0 && cf.entries[0] != nil && cf.entries[0].etype == cfbTypeRoot {
		root := cf.entries[0]
		if root.size > 0 && root.start != cfbEndOfChain && root.start != cfbFreeSect {
			cf.miniStream = cf.readChain(root.start, root.size)
		}
	}
	return cf, nil
}

func (cf *CompoundFile) sector(sid uint32) []byte {
	ss := uint64(cf.sectorSize)
	off := (uint64(sid) + 1) * ss
	total := uint64(len(cf.data))
	if cf.data == nil {
		total = uint64(cf.size)
	}
	if off+ss > total {
		return make([]byte, cf.sectorSize)
	}
	if cf.data != nil {
		return cf.data[off : off+ss]
	}
	buf := make([]byte, cf.sectorSize)
	r, _ := cf.f.ReadAt(buf, int64(off))
	for i := r; i < len(buf); i++ {
		buf[i] = 0
	}
	return buf
}

func (cf *CompoundFile) readChain(start uint32, size uint64) []byte {
	if size > 512<<20 {
		size = 512 << 20
	}
	out := make([]byte, 0, size)
	sid := start
	seen := map[uint32]bool{}
	if cf.data != nil {
		for sid != cfbEndOfChain && sid != cfbFreeSect && int(sid) < len(cf.fat) {
			if seen[sid] {
				break
			}
			seen[sid] = true
			out = append(out, cf.sector(sid)...)
			if uint64(len(out)) >= size {
				break
			}
			sid = cf.fat[sid]
		}
	} else {
		ss := uint64(cf.sectorSize)
		for sid != cfbEndOfChain && sid != cfbFreeSect && int(sid) < len(cf.fat) && uint64(len(out)) < size {
			if seen[sid] {
				break
			}
			runStart := sid
			runLen := 1
			seen[sid] = true
			next := cf.fat[sid]
			for next != cfbEndOfChain && next != cfbFreeSect && int(next) < len(cf.fat) && !seen[next] && next == sid+1 {
				sid = next
				runLen++
				seen[sid] = true
				next = cf.fat[sid]
			}
			remain := size - uint64(len(out))
			wantSectors := runLen
			if uint64(wantSectors)*ss > remain {
				wantSectors = int((remain + ss - 1) / ss)
			}
			buf := make([]byte, wantSectors*cf.sectorSize)
			r, _ := cf.f.ReadAt(buf, int64(uint64(runStart+1)*ss))
			for i := r; i < len(buf); i++ {
				buf[i] = 0
			}
			out = append(out, buf...)
			sid = next
		}
	}
	if uint64(len(out)) > size {
		out = out[:size]
	}
	return out
}

func (cf *CompoundFile) loadFAT(firstDifat uint32) []uint32 {
	var difat []uint32
	for i := 0; i < 109; i++ {
		difat = append(difat, binary.LittleEndian.Uint32(cf.head[76+i*4:80+i*4]))
	}
	sid := firstDifat
	seen := map[uint32]bool{}
	for sid != cfbEndOfChain && sid != cfbFreeSect && sid < 0xFFFFFFF0 && !seen[sid] {
		seen[sid] = true
		chunk := cf.sector(sid)
		per := cf.sectorSize/4 - 1
		for i := 0; i < per; i++ {
			difat = append(difat, binary.LittleEndian.Uint32(chunk[i*4:i*4+4]))
		}
		sid = binary.LittleEndian.Uint32(chunk[per*4 : per*4+4])
	}
	fat := make([]uint32, 0, len(difat)*(cf.sectorSize/4))
	for _, fsid := range difat {
		if fsid == cfbFreeSect || fsid == cfbEndOfChain || fsid >= 0xFFFFFFF0 {
			continue
		}
		chunk := cf.sector(fsid)
		for i := 0; i < cf.sectorSize/4; i++ {
			fat = append(fat, binary.LittleEndian.Uint32(chunk[i*4:i*4+4]))
		}
	}
	return fat
}

func (cf *CompoundFile) loadMinifat(first uint32) []uint32 {
	var out []uint32
	sid := first
	seen := map[uint32]bool{}
	for sid != cfbEndOfChain && sid != cfbFreeSect && int(sid) < len(cf.fat) && !seen[sid] {
		seen[sid] = true
		chunk := cf.sector(sid)
		for i := 0; i < cf.sectorSize/4; i++ {
			out = append(out, binary.LittleEndian.Uint32(chunk[i*4:i*4+4]))
		}
		sid = cf.fat[sid]
	}
	return out
}

func decodeUTF16LE(raw []byte) string {
	n := len(raw) / 2
	u16 := make([]uint16, n)
	for i := 0; i < n; i++ {
		u16[i] = binary.LittleEndian.Uint16(raw[i*2 : i*2+2])
	}
	return string(utf16.Decode(u16))
}

func (cf *CompoundFile) loadDir(firstDir uint32) []*cfbEntry {
	raw := cf.readChain(firstDir, uint64(cf.sectorSize)*4*1024)
	var entries []*cfbEntry
	for off := 0; off+128 <= len(raw); off += 128 {
		etype := raw[off+66]
		if etype == 0 {
			entries = append(entries, nil)
			continue
		}
		nameLen := int(binary.LittleEndian.Uint16(raw[off+64 : off+66]))
		end := nameLen - 2
		if end < 0 {
			end = 0
		}
		if end > 64 {
			end = 64
		}
		name := decodeUTF16LE(raw[off : off+end])
		left := binary.LittleEndian.Uint32(raw[off+68 : off+72])
		right := binary.LittleEndian.Uint32(raw[off+72 : off+76])
		child := binary.LittleEndian.Uint32(raw[off+76 : off+80])
		start := binary.LittleEndian.Uint32(raw[off+116 : off+120])
		size := binary.LittleEndian.Uint64(raw[off+120 : off+128])
		if cf.major == 3 {
			size &= 0xFFFFFFFF
		}
		entries = append(entries, &cfbEntry{name: name, etype: etype, left: left, right: right, child: child, start: start, size: size})
	}
	return entries
}

// Walk lists all streams with their full paths and sizes.
func (cf *CompoundFile) Walk() []CFBStream {
	var out []CFBStream
	seen := map[uint32]bool{}
	var visit func(index uint32, prefix string)
	visit = func(index uint32, prefix string) {
		if index == 0xFFFFFFFF || index == cfbFreeSect || int(index) >= len(cf.entries) {
			return
		}
		if seen[index] {
			return
		}
		seen[index] = true
		e := cf.entries[index]
		if e == nil {
			return
		}
		path := prefix + e.name
		switch e.etype {
		case cfbTypeStream:
			out = append(out, CFBStream{Name: path, Size: e.size})
		case cfbTypeStore:
			visit(e.child, path+"/")
		}
		visit(e.left, prefix)
		visit(e.right, prefix)
	}
	if len(cf.entries) == 0 || cf.entries[0] == nil {
		return out
	}
	visit(cf.entries[0].child, "")
	return out
}

func (cf *CompoundFile) find(name string) *cfbEntry {
	if cf.index == nil {
		cf.index = map[string]*cfbEntry{}
		if len(cf.entries) > 0 && cf.entries[0] != nil {
			seen := map[uint32]bool{}
			var visit func(index uint32, prefix string)
			visit = func(index uint32, prefix string) {
				if index == 0xFFFFFFFF || index == cfbFreeSect || int(index) >= len(cf.entries) {
					return
				}
				if seen[index] {
					return
				}
				seen[index] = true
				e := cf.entries[index]
				if e == nil {
					return
				}
				path := prefix + e.name
				switch e.etype {
				case cfbTypeStream:
					cf.index[strings.ToLower(path)] = e
				case cfbTypeStore:
					visit(e.child, path+"/")
				}
				visit(e.left, prefix)
				visit(e.right, prefix)
			}
			visit(cf.entries[0].child, "")
		}
	}
	target := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	return cf.index[target]
}

func (cf *CompoundFile) readMini(start uint32, size uint64) []byte {
	out := make([]byte, 0, size)
	sid := start
	seen := map[uint32]bool{}
	for sid != cfbEndOfChain && sid != cfbFreeSect && int(sid) < len(cf.minifat) {
		if seen[sid] {
			break
		}
		seen[sid] = true
		off := int(sid) * cf.miniSize
		if off < len(cf.miniStream) {
			end := off + cf.miniSize
			if end > len(cf.miniStream) {
				end = len(cf.miniStream)
			}
			out = append(out, cf.miniStream[off:end]...)
		}
		if uint64(len(out)) >= size {
			break
		}
		sid = cf.minifat[sid]
	}
	if uint64(len(out)) > size {
		out = out[:size]
	}
	return out
}

// Read returns the full contents of a stream.
func (cf *CompoundFile) Read(name string) ([]byte, error) {
	e := cf.find(name)
	if e == nil {
		return nil, newErr("没有这条流：%s", name)
	}
	if e.etype != cfbTypeStream {
		return nil, newErr("不是流：%s", name)
	}
	if e.size == 0 {
		return nil, nil
	}
	if uint64(e.size) < uint64(cf.miniCutoff) && len(cf.miniStream) > 0 {
		return cf.readMini(e.start, e.size), nil
	}
	return cf.readChain(e.start, e.size), nil
}

// Head reads only the first limit bytes of a stream.
func (cf *CompoundFile) Head(name string, limit int) []byte {
	e := cf.find(name)
	if e == nil || e.etype != cfbTypeStream || e.size == 0 {
		return nil
	}
	want := uint64(limit)
	if want > e.size {
		want = e.size
	}
	if uint64(e.size) < uint64(cf.miniCutoff) && len(cf.miniStream) > 0 {
		out := cf.readMini(e.start, e.size)
		if uint64(len(out)) > want {
			out = out[:want]
		}
		return out
	}
	out := make([]byte, 0, want)
	sid := e.start
	seen := map[uint32]bool{}
	for sid != cfbEndOfChain && sid != cfbFreeSect && int(sid) < len(cf.fat) {
		if seen[sid] || uint64(len(out)) >= want {
			break
		}
		seen[sid] = true
		out = append(out, cf.sector(sid)...)
		sid = cf.fat[sid]
	}
	if uint64(len(out)) > want {
		out = out[:want]
	}
	return out
}
