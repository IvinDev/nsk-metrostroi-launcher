package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/IvinDev/nsk-metrostroi-launcher/internal/a2s"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/config"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/diag"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/instance"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/launch"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/manifest"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/patchset"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/selfupdate"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/steam"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/winutil"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/workshop"
)

// ---------------------------------------------------------------- state sent to the UI

type SteamInfo struct {
	Found   bool   `json:"found"`
	Running bool   `json:"running"`
	Path    string `json:"path"`
}

type GmodInfo struct {
	Found  bool   `json:"found"`
	Path   string `json:"path"`
	Build  string `json:"build"`
	Branch string `json:"branch"`
	State  string `json:"state"` // stock | patched | mixed | unknown
}

type InstanceInfo struct {
	Path      string `json:"path"`
	Exists    bool   `json:"exists"`
	Status    string `json:"status"` // missing | ready | sync | stale | broken
	Build     string `json:"build"`
	Patch     string `json:"patch"`
	SizeBytes int64  `json:"sizeBytes"`
	FreeBytes uint64 `json:"freeBytes"`
	NeedBytes int64  `json:"needBytes"`
	Message   string `json:"message"`
}

type PatchInfo struct {
	Available bool   `json:"available"`
	Name      string `json:"name"`
	Note      string `json:"note"`
}

type AddonsInfo struct {
	Checked    bool            `json:"checked"`
	Have       int             `json:"have"`
	Total      int             `json:"total"`
	Missing    []workshop.Item `json:"missing"`
	Collection string          `json:"collection"`
}

type MapInfo struct {
	Name      string `json:"name"`
	Title     string `json:"title"`
	Installed bool   `json:"installed"`
}

type UpdateInfo struct {
	Available bool   `json:"available"`
	Version   string `json:"version"`
	Notes     string `json:"notes"`
}

type GameInfo struct {
	Running bool `json:"running"`
}

type State struct {
	Version  string          `json:"version"`
	Steam    SteamInfo       `json:"steam"`
	Gmod     GmodInfo        `json:"gmod"`
	Instance InstanceInfo    `json:"instance"`
	Patch    PatchInfo       `json:"patch"`
	Addons   AddonsInfo      `json:"addons"`
	Server   manifest.Server `json:"server"`
	Maps     []MapInfo       `json:"maps"`
	Settings config.Settings `json:"settings"`
	Game     GameInfo        `json:"game"`
	Update   UpdateInfo      `json:"update"`
	News     []manifest.News `json:"news"`
	Busy     bool            `json:"busy"`
}

type Step struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type TaskEvent struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Steps    []Step `json:"steps"`
	Step     int    `json:"step"`
	Text     string `json:"text"`
	Done     int64  `json:"done"`
	Total    int64  `json:"total"`
	Unit     string `json:"unit"`
	Finished bool   `json:"finished"`
	Error    string `json:"error,omitempty"`
}

type ServerStatus struct {
	Online     bool   `json:"online"`
	Name       string `json:"name"`
	Map        string `json:"map"`
	Players    int    `json:"players"`
	MaxPlayers int    `json:"maxPlayers"`
	Ping       int    `json:"ping"`
	VAC        bool   `json:"vac"`
	Address    string `json:"address"`
	Error      string `json:"error,omitempty"`
}

// ---------------------------------------------------------------- core

type Core struct {
	mu        sync.Mutex
	settings  config.Settings
	man       *manifest.Manifest
	manSource string
	rels      []patchset.Release

	emit func(event string, data any)

	busy      bool
	cancel    context.CancelFunc
	gameCmd   *exec.Cmd
	gameOn    bool
	addons    AddonsInfo
	update    UpdateInfo
	latest    *selfupdate.Release
	needBytes int64
	quitAfter func()
	bgStarted bool
}

func NewCore(emit func(string, any)) *Core {
	if emit == nil {
		emit = func(string, any) {}
	}
	c := &Core{emit: emit, settings: config.Load()}
	c.rels, _ = patchset.Load(c.patchDir())
	m, src, err := manifest.Fetch(context.Background(), "", c.manifestCache(), builtinManifest)
	if err != nil {
		log.Printf("manifest: %v", err)
		m = &manifest.Manifest{Schema: 1}
	}
	c.man, c.manSource = m, src
	return c
}

func (c *Core) patchDir() string {
	d := filepath.Join(config.Dir(), "patches")
	os.MkdirAll(d, 0o755)
	return d
}
func (c *Core) cacheDir() string {
	d := filepath.Join(config.Dir(), "cache")
	os.MkdirAll(d, 0o755)
	return d
}
func (c *Core) manifestCache() string { return filepath.Join(config.Dir(), "manifest.json") }

func (c *Core) manifestURL() string {
	if c.settings.ManifestURL != "" {
		return c.settings.ManifestURL
	}
	return defaultManifestURL
}

// Background refreshes what needs the network: manifest, patches, addons
// list, launcher update. Safe to call more than once.
func (c *Core) Background() {
	c.mu.Lock()
	if c.bgStarted {
		c.mu.Unlock()
		return
	}
	c.bgStarted = true
	c.mu.Unlock()
	go func() {
		c.refreshOnline(context.Background())
		c.emit("state", c.State())
	}()
	go c.watchGame()
}

func (c *Core) refreshOnline(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if m, src, err := manifest.Fetch(ctx, c.manifestURL(), c.manifestCache(), builtinManifest); err == nil {
		c.mu.Lock()
		c.man, c.manSource = m, src
		c.mu.Unlock()
		log.Printf("manifest: %s, %d patches, %d maps", src, len(m.Patches), len(m.Maps))
	}
	c.fetchPatches(ctx)
	c.checkAddons(ctx)
	c.checkLauncherUpdate(ctx)
}

func (c *Core) fetchPatches(ctx context.Context) {
	c.mu.Lock()
	m := c.man
	c.mu.Unlock()
	got := false
	for _, p := range m.Patches {
		if p.Name == "" || p.URL == "" || p.SHA256 == "" || strings.ContainsAny(p.Name, `/\:`) {
			continue
		}
		if patchset.Find(c.rels, p.Name) != nil {
			continue
		}
		dst := filepath.Join(c.patchDir(), p.Name+".glp")
		if err := manifest.Download(ctx, p.URL, dst, p.SHA256, nil); err != nil {
			log.Printf("patch %s: %v", p.Name, err)
			continue
		}
		log.Printf("patch %s downloaded", p.Name)
		got = true
	}
	if got {
		if rels, err := patchset.Load(c.patchDir()); err == nil {
			c.mu.Lock()
			c.rels = rels
			c.mu.Unlock()
		}
	}
}

func (c *Core) checkAddons(ctx context.Context) {
	c.mu.Lock()
	coll := c.man.Collection
	c.mu.Unlock()
	gm := c.gmodPath()
	if coll == "" || gm == "" {
		return
	}
	items, err := workshop.Collection(ctx, coll)
	if err != nil {
		log.Printf("collection %s: %v", coll, err)
		return
	}
	if len(items) == 0 {
		log.Printf("collection %s: no items visible to the public API", coll)
		return
	}
	have := steam.WorkshopInstalled(gm)
	a := AddonsInfo{Checked: true, Total: len(items), Collection: coll, Missing: []workshop.Item{}}
	for _, it := range items {
		if have[it.ID] {
			a.Have++
		} else {
			a.Missing = append(a.Missing, it)
		}
	}
	c.mu.Lock()
	c.addons = a
	c.mu.Unlock()
}

func (c *Core) checkLauncherUpdate(ctx context.Context) {
	c.mu.Lock()
	repo := c.man.Repo
	c.mu.Unlock()
	if repo == "" || version == "dev" {
		return
	}
	rel, err := selfupdate.Latest(ctx, repo)
	if err != nil {
		log.Printf("update check: %v", err)
		return
	}
	c.mu.Lock()
	c.latest = rel
	c.update = UpdateInfo{Available: selfupdate.Newer(rel.Version, version), Version: rel.Version, Notes: rel.Notes}
	c.mu.Unlock()
}

// ---------------------------------------------------------------- paths

func (c *Core) gmodPath() string {
	c.mu.Lock()
	p := c.settings.GmodPath
	c.mu.Unlock()
	if p != "" && steam.IsGMod(p) {
		return p
	}
	return steam.FindGMod()
}

func (c *Core) instancePath() string {
	c.mu.Lock()
	p := c.settings.InstancePath
	c.mu.Unlock()
	if p != "" {
		return p
	}
	if gm := c.gmodPath(); gm != "" {
		return filepath.Join(filepath.VolumeName(gm)+`\`, "NSKMetro", "game")
	}
	base, _ := os.UserCacheDir()
	return filepath.Join(base, "NSKMetro", "game")
}

func (c *Core) inst() *instance.Instance {
	return &instance.Instance{Root: c.instancePath(), Src: c.gmodPath()}
}

func (c *Core) reportsDir() string {
	return filepath.Join(filepath.Dir(c.instancePath()), "reports")
}

// ---------------------------------------------------------------- state

func (c *Core) State() State {
	c.mu.Lock()
	s := State{
		Version:  version,
		Settings: c.settings,
		Addons:   c.addons,
		Update:   c.update,
		News:     c.man.News,
		Busy:     c.busy,
		Game:     GameInfo{Running: c.gameOn},
	}
	man := c.man
	rels := c.rels
	c.mu.Unlock()
	if s.Addons.Missing == nil {
		s.Addons.Missing = []workshop.Item{}
	}
	if s.News == nil {
		s.News = []manifest.News{}
	}

	sp := steam.Path()
	s.Steam = SteamInfo{Found: sp != "", Running: steam.Running(), Path: sp}

	gm := c.gmodPath()
	in := c.inst()
	s.Instance.Path = in.Root
	s.Instance.FreeBytes, _ = winutil.FreeSpace(in.Root)
	s.Server = man.Server
	if s.Settings.ServerAddress != "" {
		s.Server.Address = s.Settings.ServerAddress
	}
	s.Maps = c.maps(man, gm)

	var rel *patchset.Release
	var files []patchset.File
	ok := false
	if gm != "" {
		mf := steam.ReadManifest(gm)
		s.Gmod = GmodInfo{Found: true, Path: gm, Build: mf.BuildID, Branch: mf.Branch, State: "unknown"}
		rel, files, ok = patchset.Pick(gm, rels)
		if ok {
			s.Patch = PatchInfo{Available: true, Name: rel.Name, Note: rel.Patch.Note}
			var stock, patched int
			for _, f := range files {
				if f.State == patchset.Stock {
					stock++
				} else if f.State == patchset.Patched {
					patched++
				}
			}
			switch {
			case stock == len(files):
				s.Gmod.State = "stock"
			case patched == len(files):
				s.Gmod.State = "patched"
			default:
				s.Gmod.State = "mixed"
			}
		}
	}

	st := in.Load()
	if st == nil {
		s.Instance.Status = "missing"
		s.Instance.NeedBytes = c.estimateNeed()
		return s
	}
	s.Instance.Exists = true
	s.Instance.Build, s.Instance.Patch, s.Instance.SizeBytes = st.Build, st.Patch, st.Size
	if gm == "" {
		s.Instance.Status = "ready"
		return s
	}
	if msg := in.Verify(st); msg != "" {
		s.Instance.Status, s.Instance.Message = "broken", "Копия игры повреждена: "+msg
		return s
	}
	switch {
	case ok:
		if up, err := in.UpToDate(st, rel, files); err == nil && up {
			s.Instance.Status = "ready"
		} else {
			s.Instance.Status = "sync"
		}
	case in.SourceChanged(st):
		s.Instance.Status = "stale"
		s.Instance.Message = fmt.Sprintf("Garry's Mod в Steam обновился (сборка %s), а патча для этой сборки пока нет. Игра запускается с сохранённой копией сборки %s.", s.Gmod.Build, st.Build)
	default:
		s.Instance.Status = "ready"
	}
	return s
}

func (c *Core) estimateNeed() int64 {
	c.mu.Lock()
	n := c.needBytes
	c.mu.Unlock()
	if n > 0 {
		return n
	}
	gm := c.gmodPath()
	if gm == "" {
		return 0
	}
	var total int64
	for _, d := range []string{"bin", `garrysmod\bin`, `garrysmod\lua`, `garrysmod\gamemodes`, `garrysmod\html`, `garrysmod\resource`} {
		filepath.Walk(filepath.Join(gm, d), func(p string, fi os.FileInfo, err error) error {
			if err == nil && fi.Mode().IsRegular() {
				total += fi.Size()
			}
			return nil
		})
	}
	vpks, _ := filepath.Glob(filepath.Join(gm, "garrysmod", "*.vpk"))
	for _, v := range vpks {
		if fi, err := os.Stat(v); err == nil {
			total += fi.Size()
		}
	}
	c.mu.Lock()
	c.needBytes = total
	c.mu.Unlock()
	return total
}

func (c *Core) maps(man *manifest.Manifest, gm string) []MapInfo {
	out := []MapInfo{}
	seen := map[string]bool{}
	mapsDir := filepath.Join(c.instancePath(), "garrysmod", "maps")
	if gm != "" {
		mapsDir = filepath.Join(gm, "garrysmod", "maps") // the copy links to it
	}
	for _, m := range man.Maps {
		_, err := os.Stat(filepath.Join(mapsDir, m.Name+".bsp"))
		out = append(out, MapInfo{Name: m.Name, Title: m.Title, Installed: err == nil})
		seen[strings.ToLower(m.Name)] = true
	}
	// other NSK maps the player has locally
	local, _ := filepath.Glob(filepath.Join(mapsDir, "*nsk*.bsp"))
	sort.Strings(local)
	for _, p := range local {
		n := strings.TrimSuffix(filepath.Base(p), ".bsp")
		if !seen[strings.ToLower(n)] {
			out = append(out, MapInfo{Name: n, Title: n, Installed: true})
		}
	}
	return out
}

// ---------------------------------------------------------------- tasks

var prepareSteps = []Step{
	{"check", "Проверка Garry's Mod в Steam"},
	{"copy", "Копирование файлов игры"},
	{"link", "Ссылки на аддоны, кэш и контент"},
	{"patch", "Патч 483k"},
	{"extras", "Карты и дополнения"},
}

func (c *Core) begin() (context.Context, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy {
		return nil, errors.New("лаунчер уже занят — дождитесь окончания")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.busy, c.cancel = true, cancel
	return ctx, nil
}

func (c *Core) end() {
	c.mu.Lock()
	if c.cancel != nil {
		c.cancel()
	}
	c.busy, c.cancel = false, nil
	c.mu.Unlock()
}

func (c *Core) CancelTask() {
	c.mu.Lock()
	if c.cancel != nil {
		c.cancel()
	}
	c.mu.Unlock()
}

func errText(err error) string {
	if errors.Is(err, context.Canceled) {
		return "Отменено"
	}
	return err.Error()
}

// sync brings the copy up to date and applies the patch, reporting progress
// under task id. Used by Prepare, Repair and Play.
func (c *Core) sync(ctx context.Context, id, title string) error {
	ev := TaskEvent{ID: id, Title: title, Steps: prepareSteps}
	send := func() { c.emit("task", ev) }
	send()
	if len(launch.Running(c.instancePath())) > 0 {
		return errors.New("игра запущена из копии — закройте её")
	}
	gm := c.gmodPath()
	if gm == "" {
		return errors.New("Garry's Mod не найден — укажите папку в настройках")
	}
	c.mu.Lock()
	rels := c.rels
	c.mu.Unlock()
	rel, files, ok := patchset.Pick(gm, rels)
	if !ok {
		mf := steam.ReadManifest(gm)
		return fmt.Errorf("для сборки Garry's Mod %s пока нет патча. Как только его выпустят, лаунчер скачает его сам", mf.BuildID)
	}
	mf := steam.ReadManifest(gm)
	in := c.inst()
	log.Printf("sync %s -> %s, patch %s, build %s", in.Src, in.Root, rel.Name, mf.BuildID)
	err := in.Sync(ctx, rel, files, mf.BuildID, mf.Branch, steam.SteamInf(gm), func(p instance.Progress) {
		ev.Step, ev.Text, ev.Done, ev.Total = p.Step, p.Text, p.Done, p.Total
		ev.Unit = ""
		if p.Step == 1 {
			ev.Unit = "bytes"
		}
		send()
	})
	if err != nil {
		return err
	}
	ev.Step, ev.Text, ev.Done, ev.Total, ev.Unit = 4, "", 0, 0, ""
	send()
	if err := c.installExtras(ctx, func(text string, done, total int64) {
		ev.Text, ev.Done, ev.Total, ev.Unit = text, done, total, "bytes"
		send()
	}); err != nil {
		return err
	}
	return nil
}

// installExtras downloads manifest maps (into the shared maps folder) and
// extra files (into the copy).
func (c *Core) installExtras(ctx context.Context, progress func(string, int64, int64)) error {
	c.mu.Lock()
	man := c.man
	c.mu.Unlock()
	in := c.inst()
	st := in.Load()
	if st == nil {
		return nil
	}
	for _, e := range man.Extras {
		rel := filepath.ToSlash(filepath.Clean(filepath.FromSlash(e.Path)))
		if e.URL == "" || e.SHA256 == "" || strings.HasPrefix(rel, "..") || filepath.IsAbs(e.Path) {
			continue
		}
		dst := filepath.Join(in.Root, filepath.FromSlash(rel))
		if h, err := instance.SHA256File(dst); err == nil && strings.EqualFold(h, e.SHA256) {
			continue
		}
		if err := manifest.Download(ctx, e.URL, dst, e.SHA256, func(d, t int64) { progress(e.Title, d, t) }); err != nil {
			return fmt.Errorf("%s: %w", e.Title, err)
		}
		in.AddExtra(rel, strings.ToLower(e.SHA256))
	}
	mapsDir := filepath.Join(in.Root, "garrysmod", "maps")
	for _, m := range man.Maps {
		if m.URL == "" || strings.ContainsAny(m.Name, `/\:`) {
			continue
		}
		dst := filepath.Join(mapsDir, m.Name+".bsp")
		if fi, err := os.Stat(dst); err == nil && (m.Size == 0 || fi.Size() == m.Size) {
			if m.SHA256 == "" || st.Extras["garrysmod/maps/"+m.Name+".bsp"] == strings.ToLower(m.SHA256) {
				continue
			}
			if h, err := instance.SHA256File(dst); err == nil && strings.EqualFold(h, m.SHA256) {
				in.AddExtra("garrysmod/maps/"+m.Name+".bsp", strings.ToLower(m.SHA256))
				continue
			}
		}
		if err := manifest.Download(ctx, m.URL, dst, m.SHA256, func(d, t int64) { progress(m.Title, d, t) }); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// the server can still send the map; a missing download only
			// matters for single player, where the map list shows it
			log.Printf("map %s: %v", m.Name, err)
			continue
		}
		in.AddExtra("garrysmod/maps/"+m.Name+".bsp", strings.ToLower(m.SHA256))
	}
	return nil
}

func (c *Core) runTask(id, title string, fn func(ctx context.Context) error) error {
	ctx, err := c.begin()
	if err != nil {
		return err
	}
	go func() {
		defer c.end()
		err := fn(ctx)
		ev := TaskEvent{ID: id, Title: title, Steps: prepareSteps, Step: len(prepareSteps), Finished: true}
		if err != nil {
			log.Printf("%s: %v", id, err)
			ev.Error = errText(err)
		} else {
			log.Printf("%s: done", id)
		}
		c.emit("task", ev)
		c.emit("state", c.State())
	}()
	return nil
}

func (c *Core) Prepare() error {
	return c.runTask("prepare", "Подготовка копии игры", func(ctx context.Context) error {
		return c.sync(ctx, "prepare", "Подготовка копии игры")
	})
}

func (c *Core) Repair() error {
	return c.runTask("repair", "Проверка копии игры", func(ctx context.Context) error {
		return c.sync(ctx, "repair", "Проверка копии игры")
	})
}

func (c *Core) Play(mode, mapName string) error {
	return c.runTask("play", "Запуск", func(ctx context.Context) error {
		if c.isGameOn() {
			return errors.New("игра уже запущена")
		}
		s := c.State()
		switch s.Instance.Status {
		case "missing", "sync", "broken":
			if !s.Patch.Available {
				if s.Instance.Status == "missing" {
					return fmt.Errorf("для сборки Garry's Mod %s пока нет патча", s.Gmod.Build)
				}
				if s.Instance.Status == "broken" {
					return errors.New(s.Instance.Message)
				}
			} else if err := c.sync(ctx, "play", "Обновление копии игры"); err != nil {
				return err
			}
		}
		steps := []Step{{"steam", "Steam"}, {"game", "Запуск Garry's Mod"}}
		ev := TaskEvent{ID: "launch", Title: "Запуск", Steps: steps}
		if !steam.Running() {
			ev.Text = "Запуск Steam…"
			c.emit("task", ev)
			if err := steam.Start(ctx, 120*time.Second); err != nil {
				return err
			}
		}
		ev.Step, ev.Text = 1, "Запуск Garry's Mod…"
		c.emit("task", ev)
		c.mu.Lock()
		set := c.settings
		addr := set.ServerAddress
		if addr == "" {
			addr = c.man.Server.Address
		}
		c.mu.Unlock()
		args, err := launch.Args(set, launch.Mode(mode), addr, mapName)
		if err != nil {
			return err
		}
		root := c.instancePath()
		log.Printf("launch %s %s", launch.Exe(root), strings.Join(args, " "))
		cmd, err := launch.Start(root, args)
		if err != nil {
			return err
		}
		c.mu.Lock()
		c.gameCmd, c.gameOn = cmd, true
		c.mu.Unlock()
		c.emit("game", map[string]any{"running": true})
		go func() {
			err := cmd.Wait()
			code := 0
			if ee, ok := err.(*exec.ExitError); ok {
				code = int(int32(ee.ExitCode())) // 0xFFFFFFFF -> -1
			}
			log.Printf("game exited, code %d", code)
			// the exe may hand over to a second process; the watcher picks that up
			time.Sleep(2 * time.Second)
			running := len(launch.Running(root)) > 0
			c.mu.Lock()
			c.gameCmd, c.gameOn = nil, running
			c.mu.Unlock()
			if !running {
				c.emit("game", map[string]any{"running": false, "code": code})
			}
		}()
		return nil
	})
}

func (c *Core) isGameOn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gameOn
}

// watchGame notices games started or ended outside our own child process.
func (c *Core) watchGame() {
	for {
		time.Sleep(4 * time.Second)
		running := len(launch.Running(c.instancePath())) > 0
		c.mu.Lock()
		changed := running != c.gameOn && c.gameCmd == nil
		if changed {
			c.gameOn = running
		}
		c.mu.Unlock()
		if changed {
			c.emit("game", map[string]any{"running": running})
		}
	}
}

func (c *Core) RemoveInstance() error {
	if c.isGameOn() || len(launch.Running(c.instancePath())) > 0 {
		return errors.New("сначала закройте игру")
	}
	c.mu.Lock()
	busy := c.busy
	c.mu.Unlock()
	if busy {
		return errors.New("лаунчер занят")
	}
	in := c.inst()
	log.Printf("remove instance %s", in.Root)
	return in.Remove()
}

func (c *Core) QueryServer() ServerStatus {
	c.mu.Lock()
	addr := c.settings.ServerAddress
	if addr == "" {
		addr = c.man.Server.Address
	}
	name := c.man.Server.Name
	c.mu.Unlock()
	st := ServerStatus{Address: addr, Name: name}
	if addr == "" {
		st.Error = "адрес не задан"
		return st
	}
	if !strings.Contains(addr, ":") {
		addr += ":27015"
	}
	info, err := a2s.Query(addr, 2500*time.Millisecond)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	st.Online = true
	st.Name, st.Map, st.Players, st.MaxPlayers, st.Ping, st.VAC = info.Name, info.Map, info.Players, info.MaxPlayers, info.Ping, info.VAC
	return st
}

func (c *Core) SaveSettings(patch map[string]any) (State, error) {
	c.mu.Lock()
	s := c.settings
	if err := s.Apply(patch); err != nil {
		c.mu.Unlock()
		return State{}, err
	}
	c.settings = s
	c.mu.Unlock()
	if err := config.Save(s); err != nil {
		return c.State(), err
	}
	return c.State(), nil
}

func (c *Core) SetGmodPath(p string) error {
	if !steam.IsGMod(p) {
		if alt := filepath.Join(p, "GarrysMod"); steam.IsGMod(alt) {
			p = alt
		} else {
			return errors.New("в этой папке нет Garry's Mod (нужна папка GarrysMod с gmod_win64.exe)")
		}
	}
	_, err := c.SaveSettings(map[string]any{"gmodPath": p})
	return err
}

func (c *Core) SetInstancePath(p string) error {
	if c.inst().Load() != nil {
		return errors.New("сначала удалите текущую копию игры (Настройки → Удалить копию), потом выберите новую папку")
	}
	if ents, err := os.ReadDir(p); err == nil && len(ents) > 0 {
		p = filepath.Join(p, "NSKMetro-game")
	}
	in := &instance.Instance{Root: p, Src: c.gmodPath()}
	if err := in.CheckPaths(); err != nil {
		return err
	}
	_, err := c.SaveSettings(map[string]any{"instancePath": p})
	return err
}

func (c *Core) CollectLogs() (string, error) {
	in := c.inst()
	s := c.State()
	sb := &strings.Builder{}
	fmt.Fprintf(sb, "launcher %s (%s/%s)\nmanifest: %s\n", version, runtime.GOOS, runtime.GOARCH, c.manSource)
	b, _ := json.MarshalIndent(s, "", "  ")
	sb.Write(b)
	entries := []diag.Entry{
		{Name: "state.txt", Data: []byte(sb.String())},
		{Name: "launcher.log", Path: filepath.Join(config.Dir(), "launcher.log")},
		{Name: "instance.json", Path: filepath.Join(in.Root, instance.StateFile)},
		{Name: "console.log", Path: filepath.Join(in.Root, "garrysmod", "console.log")},
		{Name: "clientside_errors.txt", Path: filepath.Join(in.Root, "garrysmod", "clientside_errors.txt"), MaxSize: 2 << 20},
	}
	for _, d := range diag.Newest(filepath.Join(in.Root, "*.mdmp"), 2) {
		if fi, err := os.Stat(d); err == nil && fi.Size() < 64<<20 {
			entries = append(entries, diag.Entry{Name: filepath.Base(d), Path: d, MaxSize: 64 << 20})
		}
	}
	return diag.Collect(c.reportsDir(), entries)
}

func (c *Core) CheckUpdates() State {
	c.refreshOnline(context.Background())
	return c.State()
}

// SelfUpdate replaces the launcher with the newest release and starts it.
func (c *Core) SelfUpdate() error {
	c.mu.Lock()
	rel := c.latest
	c.mu.Unlock()
	if rel == nil || !selfupdate.Newer(rel.Version, version) {
		return errors.New("обновлений нет")
	}
	return c.runTask("selfupdate", "Обновление лаунчера", func(ctx context.Context) error {
		ev := TaskEvent{ID: "selfupdate", Title: "Обновление лаунчера", Steps: []Step{{"dl", "Загрузка v" + rel.Version}}, Unit: "bytes"}
		err := selfupdate.Apply(ctx, rel, func(d, t int64) { ev.Done, ev.Total = d, t; c.emit("task", ev) })
		if err != nil {
			return err
		}
		if c.quitAfter != nil {
			go func() { time.Sleep(500 * time.Millisecond); c.quitAfter() }()
		}
		return nil
	})
}
