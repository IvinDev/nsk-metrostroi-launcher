// Package instance maintains the launcher's own copy of Garry's Mod.
//
// The copy holds real files only for what the patch and the game version
// depend on (binaries, VPKs, Lua, HTML menu); everything that is user data or
// big shared content (addons, workshop cache, maps, saves, sourceengine...) is
// a directory junction to the Steam install. The patch is applied to the copy
// only, so Garry's Mod in Steam stays untouched, and a Steam update does not
// break the copy: until a patch for the new build exists the old copy keeps
// working.
package instance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/IvinDev/nsk-metrostroi-launcher/internal/patchset"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/winutil"
)

const (
	StateFile = "nskmetro-instance.json"
	format    = 1
	tmpSuffix = ".nsktmp"
)

// Folders copied as real files (forward slashes, relative to the GMod root).
var copyDirs = []string{"bin", "garrysmod/bin", "garrysmod/lua", "garrysmod/gamemodes", "garrysmod/html", "garrysmod/resource"}

// Root folders linked to the Steam install. Every garrysmod/<dir> that is not
// in copyDirs is linked too.
var rootLinks = []string{"platform", "sourceengine"}

// Never copied: patch backups, crash dumps, logs, temp files.
var skipExt = map[string]bool{".stock": true, ".mdmp": true, ".log": true, ".tmp": true, ".old": true, ".bat": true, tmpSuffix: true}

// garrysmod/*.ext kept in sync with Steam, and files copied only once (user data).
var gameTrackExt = map[string]bool{".vpk": true, ".inf": true, ".ver": true, ".vbsp": true, ".rad": true}
var gameTrackName = map[string]bool{"gameinfo.txt": true}
var gameOnceExt = map[string]bool{".db": true, ".dt": true}

type Stamp struct {
	Size int64 `json:"s"`
	Mod  int64 `json:"m"`
}

type State struct {
	Format    int               `json:"format"`
	Source    string            `json:"source"`
	Build     string            `json:"build"`
	Branch    string            `json:"branch"`
	SteamInf  string            `json:"steamInf"`
	Patch     string            `json:"patch"`
	PatchNote string            `json:"patchNote"`
	SyncedAt  time.Time         `json:"syncedAt"`
	Size      int64             `json:"size"`
	Index     map[string]Stamp  `json:"index"`   // source files mirrored at the last sync
	Targets   map[string]string `json:"targets"` // patched files written, rel -> sha256
	Extras    map[string]string `json:"extras"`  // files the launcher added (maps, modules), rel -> sha256
	Links     []string          `json:"links"`
}

type Instance struct {
	Root string // the copy
	Src  string // GarrysMod folder of the Steam install
}

type Progress struct {
	Step  int // 1 copy, 2 links, 3 patch
	Text  string
	Done  int64
	Total int64
}

func (in *Instance) statePath() string { return filepath.Join(in.Root, StateFile) }

// Load returns the saved state, or nil when there is no copy.
func (in *Instance) Load() *State {
	b, err := os.ReadFile(in.statePath())
	if err != nil {
		return nil
	}
	var st State
	if json.Unmarshal(b, &st) != nil || st.Format != format {
		return nil
	}
	return &st
}

func (in *Instance) save(st *State) error {
	b, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		return err
	}
	return writeAtomic(in.statePath(), b, time.Time{})
}

// CheckPaths refuses layouts that could make the copy overwrite the source.
func (in *Instance) CheckPaths() error {
	r, s := filepath.Clean(in.Root), filepath.Clean(in.Src)
	if r == "" || s == "" {
		return errors.New("путь не задан")
	}
	if filepath.VolumeName(r)+`\` == r || len(r) <= 3 {
		return errors.New("копию нельзя ставить в корень диска")
	}
	if within(r, s) || within(s, r) {
		return errors.New("папка копии не может быть внутри Garry's Mod (и наоборот)")
	}
	if st, err := os.Stat(r); err == nil && st.IsDir() && in.Load() == nil {
		ents, _ := os.ReadDir(r)
		if len(ents) > 0 {
			return fmt.Errorf("папка %s не пустая — выберите пустую или новую", r)
		}
	}
	return nil
}

func within(child, parent string) bool {
	c, p := strings.ToLower(filepath.Clean(child)), strings.ToLower(filepath.Clean(parent))
	return c == p || strings.HasPrefix(c, p+`\`)
}

type entry struct {
	rel   string
	stamp Stamp
}

type scanResult struct {
	files []entry  // mirrored (kept equal to the source)
	once  []entry  // copied only when missing
	links []string // linked to the source
}

func stampOf(fi fs.FileInfo) Stamp { return Stamp{fi.Size(), fi.ModTime().UnixNano()} }

func skipFile(name string) bool {
	if strings.HasPrefix(name, ".gmod483k-") {
		return true
	}
	return skipExt[strings.ToLower(filepath.Ext(name))]
}

// scan lists what the copy is made of. Patch targets are left out of files:
// they are produced by the patch step.
func (in *Instance) scan(targets map[string]bool) (*scanResult, error) {
	res := &scanResult{}
	// root files
	ents, err := os.ReadDir(in.Src)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		if e.Type().IsRegular() && !skipFile(e.Name()) {
			fi, err := e.Info()
			if err == nil {
				res.files = append(res.files, entry{e.Name(), stampOf(fi)})
			}
		}
	}
	for _, l := range rootLinks {
		if _, err := os.Stat(filepath.Join(in.Src, l)); err == nil {
			res.links = append(res.links, l)
		}
	}
	// garrysmod/
	gents, err := os.ReadDir(filepath.Join(in.Src, "garrysmod"))
	if err != nil {
		return nil, err
	}
	copied := map[string]bool{}
	for _, d := range copyDirs {
		copied[d] = true
	}
	for _, e := range gents {
		rel := "garrysmod/" + e.Name()
		lower := strings.ToLower(e.Name())
		ext := strings.ToLower(filepath.Ext(e.Name()))
		switch {
		case e.IsDir() || e.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0:
			if !copied[strings.ToLower(rel)] {
				res.links = append(res.links, rel)
			}
		case e.Type().IsRegular() && (gameTrackExt[ext] || gameTrackName[lower]):
			if fi, err := e.Info(); err == nil {
				res.files = append(res.files, entry{rel, stampOf(fi)})
			}
		case e.Type().IsRegular() && gameOnceExt[ext]:
			if fi, err := e.Info(); err == nil {
				res.once = append(res.once, entry{rel, stampOf(fi)})
			}
		}
	}
	// copied folders
	for _, d := range copyDirs {
		base := filepath.Join(in.Src, filepath.FromSlash(d))
		if _, err := os.Stat(base); err != nil {
			continue
		}
		err := filepath.WalkDir(base, func(p string, de fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if de.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
				if de.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if de.IsDir() || !de.Type().IsRegular() || skipFile(de.Name()) {
				return nil
			}
			r, _ := filepath.Rel(in.Src, p)
			fi, err := de.Info()
			if err != nil {
				return err
			}
			res.files = append(res.files, entry{filepath.ToSlash(r), stampOf(fi)})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	// patch targets are produced, not copied
	out := res.files[:0]
	for _, f := range res.files {
		if !targets[strings.ToLower(f.rel)] {
			out = append(out, f)
		}
	}
	res.files = out
	sort.Slice(res.files, func(i, j int) bool { return res.files[i].rel < res.files[j].rel })
	return res, nil
}

func targetSet(files []patchset.File) map[string]bool {
	m := map[string]bool{}
	for _, f := range files {
		m[strings.ToLower(f.Rel)] = true
	}
	return m
}

func (in *Instance) index(sr *scanResult, files []patchset.File) map[string]Stamp {
	idx := make(map[string]Stamp, len(sr.files)+len(files))
	for _, f := range sr.files {
		idx[f.rel] = f.stamp
	}
	for _, f := range files {
		if fi, err := os.Stat(f.Path); err == nil {
			idx["target:"+f.Rel] = stampOf(fi)
		}
	}
	return idx
}

// UpToDate reports whether the copy still mirrors the source as it is now,
// with the given patch.
func (in *Instance) UpToDate(st *State, rel *patchset.Release, files []patchset.File) (bool, error) {
	if st == nil || rel == nil || st.Patch != rel.Name {
		return false, nil
	}
	sr, err := in.scan(targetSet(files))
	if err != nil {
		return false, err
	}
	idx := in.index(sr, files)
	if len(idx) != len(st.Index) {
		return false, nil
	}
	for k, v := range idx {
		if st.Index[k] != v {
			return false, nil
		}
	}
	return true, nil
}

// SourceChanged reports whether the Steam install differs from what the copy
// was made from, regardless of patches (used when no patch fits the source).
func (in *Instance) SourceChanged(st *State) bool {
	if st == nil {
		return true
	}
	// targets are unknown here, so compare the mirrored files only
	tg := map[string]bool{}
	for k := range st.Index {
		if t, ok := strings.CutPrefix(k, "target:"); ok {
			tg[strings.ToLower(t)] = true
		}
	}
	sr, err := in.scan(tg)
	if err != nil {
		return true
	}
	n := 0
	for _, f := range sr.files {
		if st.Index[f.rel] != f.stamp {
			return true
		}
		n++
	}
	for k := range st.Index {
		if !strings.HasPrefix(k, "target:") {
			n--
		}
	}
	return n != 0
}

// Verify checks that the copy's files are present and the patched files are
// the ones written. It returns a description of the first problem.
func (in *Instance) Verify(st *State) string {
	if st == nil {
		return "копии нет"
	}
	for _, exe := range []string{"gmod_win64.exe", "garrysmod/gameinfo.txt"} {
		if _, err := os.Stat(filepath.Join(in.Root, filepath.FromSlash(exe))); err != nil {
			return "нет файла " + exe
		}
	}
	for rel, want := range st.Targets {
		h, err := patchset.HashFile(filepath.Join(in.Root, filepath.FromSlash(rel)))
		if err != nil {
			return "нет файла " + rel
		}
		if hex.EncodeToString(h[:]) != want {
			return "изменён файл " + rel
		}
	}
	for _, l := range st.Links {
		if !winutil.IsReparsePoint(filepath.Join(in.Root, filepath.FromSlash(l))) {
			if _, err := os.Stat(filepath.Join(in.Root, filepath.FromSlash(l))); err != nil {
				return "нет ссылки " + l
			}
		}
	}
	return ""
}

// Sync makes the copy mirror the source and applies rel. files must be the
// classification of rel against the source (patchset.Pick).
func (in *Instance) Sync(ctx context.Context, rel *patchset.Release, files []patchset.File, build, branch, steamInf string, progress func(Progress)) error {
	if err := in.CheckPaths(); err != nil {
		return err
	}
	if err := os.MkdirAll(in.Root, 0o755); err != nil {
		return err
	}
	st := in.Load()
	if st == nil {
		st = &State{Format: format}
	}
	st.Source = in.Src
	if st.Extras == nil {
		st.Extras = map[string]string{}
	}
	if err := in.save(st); err != nil { // marks the folder as ours before anything else is written
		return err
	}

	tg := targetSet(files)
	sr, err := in.scan(tg)
	if err != nil {
		return fmt.Errorf("чтение Garry's Mod: %w", err)
	}

	// 1. files
	type job struct {
		e    entry
		once bool
	}
	var jobs []job
	var total int64
	for _, f := range sr.files {
		if fi, err := os.Lstat(filepath.Join(in.Root, filepath.FromSlash(f.rel))); err == nil && stampOf(fi) == f.stamp {
			continue
		}
		jobs = append(jobs, job{f, false})
		total += f.stamp.Size
	}
	for _, f := range sr.once {
		if _, err := os.Lstat(filepath.Join(in.Root, filepath.FromSlash(f.rel))); err == nil {
			continue
		}
		jobs = append(jobs, job{f, true})
		total += f.stamp.Size
	}
	if free, err := winutil.FreeSpace(in.Root); err == nil && uint64(total)+256<<20 > free {
		return fmt.Errorf("на диске не хватает места: нужно %d МБ, свободно %d МБ", (total>>20)+256, free>>20)
	}
	var done int64
	last := time.Time{}
	report := func(text string, force bool) {
		if progress != nil && (force || time.Since(last) > 100*time.Millisecond) {
			last = time.Now()
			progress(Progress{Step: 1, Text: text, Done: done, Total: total})
		}
	}
	report("", true)
	for _, j := range jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		src := filepath.Join(in.Src, filepath.FromSlash(j.e.rel))
		dst := filepath.Join(in.Root, filepath.FromSlash(j.e.rel))
		if err := copyFile(ctx, src, dst, func(n int64) { done += n; report(j.e.rel, false) }); err != nil {
			return fmt.Errorf("копирование %s: %w", j.e.rel, err)
		}
	}
	report("", true)

	// stale files inside the copied folders
	keep := map[string]bool{}
	for _, f := range sr.files {
		keep[strings.ToLower(f.rel)] = true
	}
	for k := range tg {
		keep[k] = true
	}
	for k := range st.Extras {
		keep[strings.ToLower(k)] = true
	}
	for _, d := range copyDirs {
		base := filepath.Join(in.Root, filepath.FromSlash(d))
		filepath.WalkDir(base, func(p string, de fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if de.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
				if de.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if de.IsDir() {
				return nil
			}
			r, _ := filepath.Rel(in.Root, p)
			if !keep[strings.ToLower(filepath.ToSlash(r))] {
				os.Remove(p)
			}
			return nil
		})
	}

	// 2. links
	if progress != nil {
		progress(Progress{Step: 2, Text: "ссылки на addons, cache, maps, sourceengine…"})
	}
	var links []string
	for _, l := range sr.links {
		dst := filepath.Join(in.Root, filepath.FromSlash(l))
		src := filepath.Join(in.Src, filepath.FromSlash(l))
		if err := ensureLink(dst, src); err != nil {
			return err
		}
		links = append(links, l)
	}
	st.Links = links

	// 3. patch
	st.Targets = map[string]string{}
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if progress != nil {
			progress(Progress{Step: 3, Text: f.Rel, Done: int64(i), Total: int64(len(files))})
		}
		dst := filepath.Join(in.Root, filepath.FromSlash(f.Rel))
		want := hex.EncodeToString(f.Target.NewHash[:])
		if h, err := patchset.HashFile(dst); err == nil && h == f.Target.NewHash {
			st.Targets[f.Rel] = want
			continue
		}
		b, err := patchset.Produce(f)
		if err != nil {
			return fmt.Errorf("патч %s: %w", f.Rel, err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := writeAtomic(dst, b, time.Time{}); err != nil {
			return fmt.Errorf("запись %s: %w", f.Rel, err)
		}
		if h, err := patchset.HashFile(dst); err != nil || h != f.Target.NewHash {
			return fmt.Errorf("%s записан, но не совпадает с патчем", f.Rel)
		}
		st.Targets[f.Rel] = want
	}
	if progress != nil {
		progress(Progress{Step: 3, Text: "", Done: int64(len(files)), Total: int64(len(files))})
	}

	// Steam identifies the game by steam_appid.txt next to the exe
	if err := os.WriteFile(filepath.Join(in.Root, "steam_appid.txt"), []byte("4000"), 0o644); err != nil {
		return err
	}

	st.Build, st.Branch, st.SteamInf = build, branch, steamInf
	st.Patch, st.PatchNote = rel.Name, rel.Patch.Note
	st.Index = in.index(sr, files)
	st.SyncedAt = time.Now()
	var size int64
	for _, f := range sr.files {
		size += f.stamp.Size
	}
	for _, f := range files {
		size += int64(f.Target.NewSize)
	}
	st.Size = size
	return in.save(st)
}

// AddExtra records a file the launcher put into the copy (kept across syncs).
func (in *Instance) AddExtra(rel, sha string) error {
	st := in.Load()
	if st == nil {
		return errors.New("копии нет")
	}
	if st.Extras == nil {
		st.Extras = map[string]string{}
	}
	st.Extras[rel] = sha
	return in.save(st)
}

// Remove deletes the copy. Links are removed as links: the Steam install's
// addons, cache and the rest are never touched.
func (in *Instance) Remove() error {
	if in.Load() == nil {
		if _, err := os.Stat(in.statePath()); err != nil {
			return errors.New("в этой папке нет копии игры лаунчера — ничего не удалено")
		}
	}
	if err := in.CheckPathsForRemove(); err != nil {
		return err
	}
	return winutil.SafeRemoveAll(in.Root)
}

// CheckPathsForRemove is CheckPaths without the "not empty" rule.
func (in *Instance) CheckPathsForRemove() error {
	r, s := filepath.Clean(in.Root), filepath.Clean(in.Src)
	if len(r) <= 3 {
		return errors.New("отказ: корень диска")
	}
	if s != "" && (within(r, s) || within(s, r)) {
		return errors.New("отказ: папка копии пересекается с Garry's Mod")
	}
	return nil
}

func ensureLink(dst, src string) error {
	if winutil.IsReparsePoint(dst) {
		if t, err := winutil.JunctionTarget(dst); err == nil && strings.EqualFold(filepath.Clean(t), filepath.Clean(src)) {
			return nil
		}
		if err := winutil.RemoveLink(dst); err != nil {
			return fmt.Errorf("ссылка %s: %w", dst, err)
		}
	} else if fi, err := os.Lstat(dst); err == nil {
		if !fi.IsDir() {
			return fmt.Errorf("%s мешает ссылке: это файл", dst)
		}
		ents, _ := os.ReadDir(dst)
		if len(ents) > 0 {
			// the game created this folder before Steam had it; keep its contents
			return nil
		}
		if err := os.Remove(dst); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return winutil.CreateJunction(dst, src)
}

func copyFile(ctx context.Context, src, dst string, add func(int64)) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + tmpSuffix
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	buf := make([]byte, 4<<20)
	for {
		if err := ctx.Err(); err != nil {
			out.Close()
			os.Remove(tmp)
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				out.Close()
				os.Remove(tmp)
				return err
			}
			add(int64(n))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			os.Remove(tmp)
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	os.Chtimes(tmp, fi.ModTime(), fi.ModTime())
	clearReadOnly(dst)
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%w (закройте игру, если она запущена)", err)
	}
	return nil
}

func clearReadOnly(p string) {
	if fi, err := os.Stat(p); err == nil && fi.Mode()&0o200 == 0 {
		os.Chmod(p, fi.Mode()|0o200)
	}
}

func writeAtomic(dst string, b []byte, mod time.Time) error {
	tmp := dst + tmpSuffix
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if !mod.IsZero() {
		os.Chtimes(tmp, mod, mod)
	}
	clearReadOnly(dst)
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%w (закройте игру, если она запущена)", err)
	}
	return nil
}

// SHA256File returns the hex sha256 of a file.
func SHA256File(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
