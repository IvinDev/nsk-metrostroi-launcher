// Package diag packs logs into one zip for bug reports.
package diag

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Entry struct {
	Name    string // inside the zip
	Path    string // on disk ("" when Data is used)
	Data    []byte
	MaxSize int64 // only the tail of bigger files is packed; 0 = 8 MB
}

// Collect writes a zip with the entries to dir and returns its path.
func Collect(dir string, entries []Entry) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	out := filepath.Join(dir, "nskmetro-report-"+time.Now().Format("20060102-150405")+".zip")
	f, err := os.Create(out)
	if err != nil {
		return "", err
	}
	zw := zip.NewWriter(f)
	var missing []string
	for _, e := range entries {
		w, err := zw.Create(e.Name)
		if err != nil {
			continue
		}
		if e.Path == "" {
			w.Write(e.Data)
			continue
		}
		src, err := os.Open(e.Path)
		if err != nil {
			missing = append(missing, e.Name+": "+err.Error())
			continue
		}
		max := e.MaxSize
		if max == 0 {
			max = 8 << 20
		}
		if st, err := src.Stat(); err == nil && st.Size() > max {
			src.Seek(-max, io.SeekEnd)
			fmt.Fprintf(w, "[... first %d bytes skipped ...]\n", st.Size()-max)
		}
		io.Copy(w, src)
		src.Close()
	}
	if len(missing) > 0 {
		if w, err := zw.Create("missing.txt"); err == nil {
			w.Write([]byte(strings.Join(missing, "\n")))
		}
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return "", err
	}
	return out, f.Close()
}

// Newest returns up to n files matching pattern, newest first.
func Newest(pattern string, n int) []string {
	files, _ := filepath.Glob(pattern)
	sort.Slice(files, func(i, j int) bool {
		a, _ := os.Stat(files[i])
		b, _ := os.Stat(files[j])
		return a != nil && b != nil && a.ModTime().After(b.ModTime())
	})
	if len(files) > n {
		files = files[:n]
	}
	return files
}
