package engine

import (
	"fmt"
	"image"
	"sort"
)

// ExtractError is an error message that can be shown to the user directly.
type ExtractError struct{ Msg string }

func (e *ExtractError) Error() string { return e.Msg }

func newErr(format string, a ...any) error {
	return &ExtractError{Msg: fmt.Sprintf(format, a...)}
}

const (
	AppFormatsText   = "apk / ipa / exe / dll / msi / ico"
	ImageFormatsText = "png / jpg / webp / bmp / tif / svg"
	SupportedText    = AppFormatsText + " / " + ImageFormatsText
)

// IconResult is the result of extracting an icon from any supported file.
type IconResult struct {
	Image    *image.NRGBA
	Kind     string
	Source   string
	Width    int
	Height   int
	Variants map[int]*image.NRGBA // keyed by max side
}

func newIconResult(img *image.NRGBA, kind, source string, variants []*image.NRGBA) *IconResult {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	r := &IconResult{
		Image:    img,
		Kind:     kind,
		Source:   source,
		Width:    w,
		Height:   h,
		Variants: make(map[int]*image.NRGBA),
	}
	for _, v := range variants {
		if v == nil {
			continue
		}
		r.Variants[maxInt(v.Bounds().Dx(), v.Bounds().Dy())] = v
	}
	k := maxInt(w, h)
	if _, ok := r.Variants[k]; !ok {
		r.Variants[k] = img
	}
	return r
}

// NativeFor returns the original bitmap for the given max side, or nil.
// size <= 0 means the largest native variant.
func (r *IconResult) NativeFor(size int) *image.NRGBA {
	if len(r.Variants) == 0 {
		return nil
	}
	if size <= 0 {
		best := 0
		for k := range r.Variants {
			if k > best {
				best = k
			}
		}
		return r.Variants[best]
	}
	return r.Variants[size]
}

func (r *IconResult) NativeSizes() []int {
	out := make([]int, 0, len(r.Variants))
	for k := range r.Variants {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func (r *IconResult) IsAppPackage() bool {
	switch r.Kind {
	case "APK", "IPA", "EXE", "DLL", "MSI":
		return true
	}
	return false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
