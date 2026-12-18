package ui

import (
	"reflect"
	"strings"
	"testing"
)

func runeWidth(s string) int { return len([]rune(s)) * 10 }

func TestWrapTextLinesNewline(t *testing.T) {
	got := wrapTextLines("ab\ncd", 100, runeWidth)
	if !reflect.DeepEqual(got, []string{"ab", "cd"}) {
		t.Fatalf("got %q", got)
	}
}

func TestWrapTextLinesCJKWidth(t *testing.T) {
	got := wrapTextLines("一二三四五六七八九十", 50, runeWidth)
	if !reflect.DeepEqual(got, []string{"一二三四五", "六七八九十"}) {
		t.Fatalf("got %q", got)
	}
	for _, ln := range got {
		if runeWidth(ln) > 50 {
			t.Fatalf("line %q overflows", ln)
		}
	}
}

func TestWrapTextLinesPunctuationHanging(t *testing.T) {
	got := wrapTextLines("一二三。四五六", 30, runeWidth)
	if len(got) != 2 || got[0] != "一二三。" || got[1] != "四五六" {
		t.Fatalf("got %q", got)
	}
	for _, ln := range got[1:] {
		if strings.ContainsAny(string([]rune(ln)[0]), noLineStart) {
			t.Fatalf("line %q starts with forbidden punctuation", ln)
		}
	}
}

func TestWrapTextLinesOpeningBracketNotAtLineEnd(t *testing.T) {
	got := wrapTextLines("一二（三）", 30, runeWidth)
	if len(got) != 2 {
		t.Fatalf("got %q", got)
	}
	for _, ln := range got {
		rs := []rune(ln)
		if len(rs) > 0 && strings.ContainsRune(noLineEnd, rs[len(rs)-1]) {
			t.Fatalf("line %q ends with opening bracket", ln)
		}
	}
	if got[0] != "一二" || got[1] != "（三）" {
		t.Fatalf("got %q", got)
	}
}

func TestWrapTextLinesASCIIWords(t *testing.T) {
	got := wrapTextLines("hello world", 50, runeWidth)
	if !reflect.DeepEqual(got, []string{"hello", "world"}) {
		t.Fatalf("got %q", got)
	}
}

func TestWrapTextLinesLongTokenBreaks(t *testing.T) {
	got := wrapTextLines("abcdef", 30, runeWidth)
	if !reflect.DeepEqual(got, []string{"abc", "def"}) {
		t.Fatalf("got %q", got)
	}
}

func TestWrapTextLinesEmptyAndSpaces(t *testing.T) {
	if got := wrapTextLines("", 100, runeWidth); len(got) != 0 {
		t.Fatalf("empty got %q", got)
	}
	if got := wrapTextLines("   \n  ", 100, runeWidth); len(got) != 0 {
		t.Fatalf("spaces got %q", got)
	}
	got := wrapTextLines("不支持的文件格式：.txt\n支持：apk / ipa / png", 200, runeWidth)
	if len(got) != 2 || !strings.HasPrefix(got[0], "不支持的文件格式") || !strings.HasPrefix(got[1], "支持：") {
		t.Fatalf("toast newline wrap got %q", got)
	}
}
