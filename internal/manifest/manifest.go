// Package manifest reads the launcher manifest: which server to play on,
// patches for newer Garry's Mod builds, maps, optional files and news. It is a
// JSON file in the repository, so publishing an update is a commit.
package manifest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Server struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

type Patch struct {
	Name   string `json:"name"` // file name without .glp
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Note   string `json:"note,omitempty"`
}

type Map struct {
	Name   string `json:"name"` // without .bsp
	Title  string `json:"title"`
	URL    string `json:"url,omitempty"` // empty: the map comes from the server (FastDL / workshop)
	SHA256 string `json:"sha256,omitempty"`
	Size   int64  `json:"size,omitempty"`
}

// Extra is a file put into the game copy, e.g. a binary Lua module.
type Extra struct {
	Path   string `json:"path"` // relative to the GarrysMod root, forward slashes
	Title  string `json:"title"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

type News struct {
	Date  string `json:"date"`
	Tag   string `json:"tag"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

type Manifest struct {
	Schema     int     `json:"schema"`
	Repo       string  `json:"repo"` // owner/name on GitHub, for launcher self-update
	Server     Server  `json:"server"`
	Collection string  `json:"collection"`
	Patches    []Patch `json:"patches"`
	Maps       []Map   `json:"maps"`
	Extras     []Extra `json:"extras"`
	News       []News  `json:"news"`
}

func Parse(b []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if m.Schema != 1 {
		return nil, fmt.Errorf("manifest schema %d is not supported", m.Schema)
	}
	return &m, nil
}

var Client = &http.Client{Timeout: 30 * time.Second}

// UserAgent is set by main to "NSKMetroLauncher/<version>".
var UserAgent = "NSKMetroLauncher"

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := Client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return resp, nil
}

// Fetch downloads the manifest and keeps a copy in cacheFile. When offline it
// returns the cached copy; when there is none, the built-in one.
func Fetch(ctx context.Context, url, cacheFile string, builtin []byte) (*Manifest, string, error) {
	if url != "" {
		resp, err := get(ctx, url)
		if err == nil {
			b, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			resp.Body.Close()
			if rerr == nil {
				if m, perr := Parse(b); perr == nil {
					os.WriteFile(cacheFile, b, 0o644)
					return m, "online", nil
				}
			}
		}
	}
	if b, err := os.ReadFile(cacheFile); err == nil {
		if m, err := Parse(b); err == nil {
			return m, "cache", nil
		}
	}
	m, err := Parse(builtin)
	return m, "built-in", err
}

// Download fetches url into dst, checking sha256 (hex) when given. progress
// gets (done, total); total is -1 when unknown.
func Download(ctx context.Context, url, dst, sha string, progress func(done, total int64)) error {
	if !strings.HasPrefix(url, "https://") {
		return errors.New("только https-ссылки: " + url)
	}
	resp, err := get(ctx, url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".download"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	var done int64
	buf := make([]byte, 1<<20)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				f.Close()
				os.Remove(tmp)
				return err
			}
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil {
				progress(done, resp.ContentLength)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(tmp)
			return rerr
		}
		if ctx.Err() != nil {
			f.Close()
			os.Remove(tmp)
			return ctx.Err()
		}
	}
	f.Close()
	if sha != "" && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), sha) {
		os.Remove(tmp)
		return fmt.Errorf("%s: контрольная сумма не совпала", filepath.Base(dst))
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
