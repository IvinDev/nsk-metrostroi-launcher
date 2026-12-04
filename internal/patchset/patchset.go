// Package patchset knows every GLP patch the launcher has (built in, plus newer
// ones downloaded from the manifest) and finds the one that fits a Garry's Mod
// install: every target file must be that build's original, the already
// patched result, or patched by an earlier version with the original saved
// next to it as .stock (what the gmod483k patcher leaves behind).
package patchset

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/IvinDev/nsk-metrostroi-launcher/internal/glp"
)

//go:embed patches/*.glp
var embedded embed.FS

type Release struct {
	Name   string // file name without .glp, e.g. 2026-12-03-public
	Patch  *glp.Patch
	Origin string // "built-in" or the path it was loaded from
}

type State int

const (
	Stock   State = iota // this build's original
	Patched              // already the result of this patch
	Older                // live file unknown, but <file>.stock is this build's original
	Unknown
	Missing
)

func (s State) String() string {
	return [...]string{"stock", "patched", "older", "unknown", "missing"}[s]
}

// File is one target of a release as found in a source install.
type File struct {
	Target *glp.Target
	Rel    string // forward slashes
	Path   string // live file in the source install
	State  State
	Hash   [32]byte
}

// Load returns the built-in patches and every *.glp in extraDir; on a name
// clash the downloaded one wins. Newest name first.
func Load(extraDir string) ([]Release, error) {
	byName := map[string]Release{}
	ents, err := fs.ReadDir(embedded, "patches")
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		b, err := embedded.ReadFile("patches/" + e.Name())
		if err != nil {
			return nil, err
		}
		p, err := glp.Parse(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		n := strings.TrimSuffix(e.Name(), ".glp")
		byName[n] = Release{Name: n, Patch: p, Origin: "built-in"}
	}
	if extraDir != "" {
		files, _ := filepath.Glob(filepath.Join(extraDir, "*.glp"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			p, err := glp.Parse(b)
			if err != nil {
				continue // a broken download is ignored, the manifest step re-fetches it
			}
			n := strings.TrimSuffix(filepath.Base(f), ".glp")
			byName[n] = Release{Name: n, Patch: p, Origin: f}
		}
	}
	out := make([]Release, 0, len(byName))
	for _, r := range byName {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// Classify looks at the targets of r inside root (a GarrysMod folder).
func Classify(root string, r *Release) []File {
	var out []File
	for i := range r.Patch.Targets {
		t := &r.Patch.Targets[i]
		f := File{Target: t, Rel: t.Path, Path: filepath.Join(root, filepath.FromSlash(t.Path))}
		h, err := hashFile(f.Path)
		if err != nil {
			f.State = Missing
			out = append(out, f)
			continue
		}
		f.Hash = h
		switch h {
		case t.OldHash:
			f.State = Stock
		case t.NewHash:
			f.State = Patched
		default:
			f.State = Unknown
			if hb, err := hashFile(f.Path + ".stock"); err == nil && hb == t.OldHash {
				f.State = Older
			}
		}
		out = append(out, f)
	}
	return out
}

// Pick returns the newest release that fits root, with its classified files.
func Pick(root string, rels []Release) (*Release, []File, bool) {
	for i := range rels {
		files := Classify(root, &rels[i])
		ok := len(files) > 0
		for _, f := range files {
			if f.State != Stock && f.State != Patched && f.State != Older {
				ok = false
				break
			}
		}
		if ok {
			return &rels[i], files, true
		}
	}
	return nil, nil, false
}

// Find returns the release with the given name.
func Find(rels []Release, name string) *Release {
	for i := range rels {
		if rels[i].Name == name {
			return &rels[i]
		}
	}
	return nil
}

// Produce returns the patched contents of f, built from the source install.
func Produce(f File) ([]byte, error) {
	switch f.State {
	case Patched:
		b, err := os.ReadFile(f.Path)
		if err != nil {
			return nil, err
		}
		if sha256.Sum256(b) != f.Target.NewHash {
			return nil, fmt.Errorf("%s changed while reading", f.Rel)
		}
		return b, nil
	case Stock:
		b, err := os.ReadFile(f.Path)
		if err != nil {
			return nil, err
		}
		return f.Target.Apply(b)
	case Older:
		b, err := os.ReadFile(f.Path + ".stock")
		if err != nil {
			return nil, err
		}
		return f.Target.Apply(b)
	}
	return nil, fmt.Errorf("%s: %s, cannot be patched", f.Rel, f.State)
}

type stamp struct {
	size  int64
	mtime int64
	hash  [32]byte
}

var (
	cacheMu sync.Mutex
	cache   = map[string]stamp{}
)

// hashFile hashes a file, remembering the result for an unchanged size+mtime:
// the status screen classifies ~150 MB of DLLs and should not re-read them.
func hashFile(p string) ([32]byte, error) {
	st, err := os.Stat(p)
	if err != nil {
		return [32]byte{}, err
	}
	cacheMu.Lock()
	c, ok := cache[p]
	cacheMu.Unlock()
	if ok && c.size == st.Size() && c.mtime == st.ModTime().UnixNano() {
		return c.hash, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return [32]byte{}, err
	}
	h := sha256.Sum256(b)
	cacheMu.Lock()
	cache[p] = stamp{st.Size(), st.ModTime().UnixNano(), h}
	cacheMu.Unlock()
	return h, nil
}

// HashFile is exported for callers that verify produced files.
func HashFile(p string) ([32]byte, error) { return hashFile(p) }
