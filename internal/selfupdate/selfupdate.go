// Package selfupdate checks GitHub Releases for a newer launcher and replaces
// the running exe with it. A release must carry NSKMetro.exe and
// NSKMetro.exe.sha256 (the release workflow uploads both).
package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/IvinDev/nsk-metrostroi-launcher/internal/manifest"
)

const AssetName = "NSKMetro.exe"

type Release struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	URL     string `json:"-"`
	SHAURL  string `json:"-"`
	Page    string `json:"page"`
}

// Latest returns the newest release of repo (owner/name).
func Latest(ctx context.Context, repo string) (*Release, error) {
	if repo == "" {
		return nil, errors.New("репозиторий не задан")
	}
	resp, err := manifestGet(ctx, "https://api.github.com/repos/"+repo+"/releases/latest")
	if err != nil {
		return nil, err
	}
	defer resp.Close()
	var r struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Page   string `json:"html_url"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp).Decode(&r); err != nil {
		return nil, err
	}
	rel := &Release{Version: strings.TrimPrefix(r.Tag, "v"), Notes: r.Body, Page: r.Page}
	for _, a := range r.Assets {
		switch a.Name {
		case AssetName:
			rel.URL = a.URL
		case AssetName + ".sha256":
			rel.SHAURL = a.URL
		}
	}
	return rel, nil
}

func manifestGet(ctx context.Context, url string) (io.ReadCloser, error) {
	tmp, err := os.CreateTemp("", "nsk-*.json")
	if err != nil {
		return nil, err
	}
	name := tmp.Name()
	tmp.Close()
	if err := manifest.Download(ctx, url, name, "", nil); err != nil {
		os.Remove(name)
		return nil, err
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	return &tempFile{f, name}, nil
}

type tempFile struct {
	*os.File
	name string
}

func (t *tempFile) Close() error { t.File.Close(); return os.Remove(t.name) }

// Newer reports whether version a is newer than b (dotted numbers, an
// optional -suffix is ignored).
func Newer(a, b string) bool {
	pa, pb := parts(a), parts(b)
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func parts(v string) []int {
	v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "-")
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	return out
}

// Apply downloads rel next to the running exe, swaps the files and starts the
// new one. The caller quits afterwards.
func Apply(ctx context.Context, rel *Release, progress func(done, total int64)) error {
	if rel.URL == "" || rel.SHAURL == "" {
		return errors.New("в релизе нет NSKMetro.exe и его контрольной суммы")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(self)
	shaFile := filepath.Join(dir, ".nskmetro.sha256")
	if err := manifest.Download(ctx, rel.SHAURL, shaFile, "", nil); err != nil {
		return err
	}
	b, _ := os.ReadFile(shaFile)
	os.Remove(shaFile)
	fields := strings.Fields(string(b))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return errors.New("неверный файл контрольной суммы")
	}
	newExe := self + ".new"
	if err := manifest.Download(ctx, rel.URL, newExe, fields[0], progress); err != nil {
		return err
	}
	old := self + ".old"
	os.Remove(old)
	if err := os.Rename(self, old); err != nil {
		os.Remove(newExe)
		return fmt.Errorf("не удалось заменить лаунчер: %w", err)
	}
	if err := os.Rename(newExe, self); err != nil {
		os.Rename(old, self)
		return err
	}
	cmd := exec.Command(self, "--updated")
	cmd.Dir = dir
	return cmd.Start()
}

// Cleanup removes the previous exe left by Apply.
func Cleanup() {
	if self, err := os.Executable(); err == nil {
		os.Remove(self + ".old")
		os.Remove(self + ".new")
	}
}
