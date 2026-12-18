package engine

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func itoa(v int) string { return strconv.Itoa(v) }

func fmtInt(v int) string { return strconv.Itoa(v) }

func basename(path string) string { return filepath.Base(path) }

func extLower(path string) string { return strings.ToLower(filepath.Ext(path)) }

func readFileLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if limit <= 0 {
		return io.ReadAll(f)
	}
	lr := io.LimitReader(f, limit)
	return io.ReadAll(lr)
}

func readFileAll(path string) ([]byte, error) {
	return os.ReadFile(path)
}

var errNotFound = errors.New("not found")

func fmtUint[T ~uint32 | ~uint64](v T) string { return fmt.Sprintf("%d", v) }

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func hasPrefixFold(s, prefix string) bool {
	return strings.HasPrefix(strings.ToLower(s), strings.ToLower(prefix))
}

func hasSuffixFold(s, suffix string) bool {
	return strings.HasSuffix(strings.ToLower(s), strings.ToLower(suffix))
}

func padRight(s string, n int) string {
	for len(s) < n {
		s += " "
	}
	return s
}
