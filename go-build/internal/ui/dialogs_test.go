package ui

import (
	"strings"
	"testing"
)

func filterPairs(t *testing.T, pairs [][2]string) [][2]string {
	t.Helper()
	got := buildFilter(pairs)
	if len(got) == 0 || got[len(got)-1] != 0 {
		t.Fatalf("filter not terminated: %v", got)
	}
	parts := strings.Split(string(utf16ToRunes(got[:len(got)-1])), "\x00")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if len(parts)%2 != 0 {
		t.Fatalf("filter pair count odd: %q", parts)
	}
	out := make([][2]string, 0, len(parts)/2)
	for i := 0; i < len(parts); i += 2 {
		out = append(out, [2]string{parts[i], parts[i+1]})
	}
	return out
}

func utf16ToRunes(v []uint16) string {
	out := make([]rune, 0, len(v))
	for _, c := range v {
		out = append(out, rune(c))
	}
	return string(out)
}

func TestBuildFilterAppendsExtensionsToLabel(t *testing.T) {
	got := filterPairs(t, [][2]string{
		{"图片", "*.png *.jpg   *.jpeg"},
		{"全部文件", "*.*"},
	})
	want := [][2]string{
		{"图片 (*.png *.jpg *.jpeg)", "*.png;*.jpg;*.jpeg"},
		{"全部文件 (*.*)", "*.*"},
	}
	if len(got) != len(want) {
		t.Fatalf("filter pairs %v != %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("pair %d: got %v want %v", i, got[i], want[i])
		}
	}
}

func TestFileTypesUseOriginalPythonFilters(t *testing.T) {
	if len(fileTypes) == 0 {
		t.Fatal("fileTypes empty")
	}
	all := ""
	for _, p := range fileTypes {
		if strings.Contains(p[1], ";") {
			t.Fatalf("pattern list %q for %q should use Python space notation", p[1], p[0])
		}
		for _, pat := range strings.Fields(p[1]) {
			if !strings.HasPrefix(pat, "*.") {
				t.Fatalf("invalid pattern %q in %q", pat, p[0])
			}
		}
		if p[0] == "所有支持的类型" {
			all = p[1]
		}
	}
	for _, ext := range []string{"apk", "xapk", "ipa", "exe", "dll", "msi", "ico", "png", "jpg", "webp", "svg", "svgz"} {
		if !strings.Contains(all, "*."+ext) {
			t.Fatalf("all-types filter missing *.%s: %s", ext, all)
		}
	}
	for _, p := range filterPairs(t, fileTypes) {
		if !strings.Contains(p[0], "(*.") || !strings.Contains(p[0], ")") {
			t.Fatalf("display label %q missing extensions", p[0])
		}
		for _, pat := range strings.Split(p[1], ";") {
			if !strings.HasPrefix(pat, "*.") {
				t.Fatalf("invalid Win32 pattern %q in %q", pat, p[1])
			}
		}
	}
	// Every label must list exactly the same extensions as its pattern field.
	for _, p := range filterPairs(t, fileTypes) {
		descPats := p[0][strings.LastIndex(p[0], "(")+1 : len(p[0])-1]
		if strings.ReplaceAll(descPats, " ", ";") != p[1] {
			t.Fatalf("label %q does not match patterns %q", p[0], p[1])
		}
	}
}

func TestBuildFilterEmptyPairsTerminated(t *testing.T) {
	got := buildFilter(nil)
	if len(got) != 1 || got[0] != 0 {
		t.Fatalf("empty filter = %v", got)
	}
}
