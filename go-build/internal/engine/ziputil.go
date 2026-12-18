package engine

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
)

type archive struct {
	files  []*zip.File
	byName map[string]*zip.File
}

func newArchive(r *zip.Reader) *archive {
	a := &archive{files: r.File, byName: make(map[string]*zip.File, len(r.File))}
	for _, f := range r.File {
		a.byName[f.Name] = f
	}
	return a
}

func openArchiveFile(path string) (*archive, *zip.ReadCloser, error) {
	rc, err := zip.OpenReader(path)
	if err != nil {
		return nil, nil, err
	}
	return newArchive(&rc.Reader), rc, nil
}

func openArchiveBytes(data []byte) (*archive, error) {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	return newArchive(r), nil
}

func (a *archive) names() []string {
	out := make([]string, 0, len(a.files))
	for _, f := range a.files {
		out = append(out, f.Name)
	}
	return out
}

func (a *archive) has(name string) bool {
	_, ok := a.byName[name]
	return ok
}

func (a *archive) readFile(f *zip.File) []byte {
	if f == nil {
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil
	}
	return data
}

func (a *archive) read(name string) ([]byte, bool) {
	f := a.byName[name]
	if f == nil {
		return nil, false
	}
	return a.readFile(f), true
}

func (a *archive) readBytes(name string) []byte {
	data, _ := a.read(name)
	return data
}

func (a *archive) head(name string, n int) []byte {
	f := a.byName[name]
	if f == nil {
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	buf := make([]byte, n)
	k, _ := io.ReadFull(rc, buf)
	return buf[:k]
}

func fileSize(path string) (int64, error) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}
