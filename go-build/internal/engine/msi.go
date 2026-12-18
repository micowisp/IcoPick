package engine

import (
	"image"
	"os"
	"sort"
)

type msiStream struct {
	size uint64
	name string
}

func msiStreams(path string) (*CompoundFile, []msiStream, []msiStream, error) {
	cf, err := OpenCompoundFile(path)
	if err != nil {
		return nil, nil, nil, newErr("MSI 容器解析失败：%v", err)
	}
	var icos, pes []msiStream
	for _, st := range cf.Walk() {
		if st.Name == "" || st.Name[0] == 0x05 {
			continue
		}
		if st.Size < 256 || st.Size > 256*1024*1024 {
			continue
		}
		head := cf.Head(st.Name, 8)
		if len(head) >= 4 && head[0] == 0 && head[1] == 0 && head[2] == 1 && head[3] == 0 {
			icos = append(icos, msiStream{st.Size, st.Name})
		} else if len(head) >= 2 && head[0] == 'M' && head[1] == 'Z' {
			pes = append(pes, msiStream{st.Size, st.Name})
		}
	}
	bySize := func(list []msiStream) {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].size != list[j].size {
				return list[i].size > list[j].size
			}
			return list[i].name > list[j].name
		})
	}
	bySize(icos)
	bySize(pes)
	return cf, icos, pes, nil
}

// ExtractMSI extracts icons from an MSI installer package.
func ExtractMSI(path string) (*image.NRGBA, []*image.NRGBA, string, error) {
	cf, icos, pes, err := msiStreams(path)
	if err != nil {
		return nil, nil, "", err
	}
	defer cf.Close()
	var bestImg *image.NRGBA
	var bestFrames []*image.NRGBA
	bestArea := -1
	limit := minInt(24, len(icos))
	for _, st := range icos[:limit] {
		data, err := cf.Read(st.name)
		if err != nil {
			continue
		}
		frames, err := DecodeICOFrames(data)
		if err != nil || len(frames) == 0 {
			continue
		}
		top := frames[0]
		for _, f := range frames[1:] {
			if area(f) > area(top) {
				top = f
			}
		}
		a := area(top)
		if bestImg == nil || a > bestArea {
			bestArea = a
			bestImg = top
			bestFrames = frames
		}
	}
	if bestImg != nil {
		return bestImg, bestFrames,
			"MSI 内嵌图标（" + itoa(bestImg.Bounds().Dx()) + "×" + itoa(bestImg.Bounds().Dy()) + "）", nil
	}
	plim := minInt(4, len(pes))
	for _, st := range pes[:plim] {
		data, err := cf.Read(st.name)
		if err != nil {
			continue
		}
		tmp, err := os.CreateTemp("", "icopick-*.exe")
		if err != nil {
			continue
		}
		tmpName := tmp.Name()
		_, werr := tmp.Write(data)
		tmp.Close()
		if werr != nil {
			os.Remove(tmpName)
			continue
		}
		img, variants, src, perr := extractPEIcon(tmpName)
		os.Remove(tmpName)
		if perr == nil && img != nil {
			return img, variants, "MSI 内嵌程序 → " + src, nil
		}
	}
	return nil, nil, "", newErr("该安装包内没有可用的图标资源")
}

func msiInfo(path string) ([]InfoField, string, error) {
	cf, icos, pes, err := msiStreams(path)
	if err != nil {
		return nil, basename(path), err
	}
	defer cf.Close()
	best := 0
	limit := minInt(24, len(icos))
	for _, st := range icos[:limit] {
		data, err := cf.Read(st.name)
		if err != nil {
			continue
		}
		frames, err := DecodeICOFrames(data)
		if err != nil {
			continue
		}
		for _, frame := range frames {
			if s := maxSide(frame); s > best {
				best = s
			}
		}
	}
	icoText := itoa(len(icos)) + " 个"
	if best > 0 {
		icoText += "，最大 " + itoa(best) + "×" + itoa(best)
	}
	fields := []InfoField{
		{"类型", "Windows Installer 包"},
		{"内嵌图标", icoText},
		{"内嵌程序", itoa(len(pes)) + " 个"},
	}
	return fields, basename(path), nil
}
