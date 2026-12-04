package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/IvinDev/nsk-metrostroi-launcher/internal/config"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/winutil"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is what the UI calls (window.go.main.App.*). Every method is a thin
// wrapper over Core; long work runs in the background and reports through
// the "task", "game" and "state" events.
type App struct {
	ctx  context.Context
	core *Core
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.core = NewCore(func(ev string, data any) { wr.EventsEmit(ctx, ev, data) })
	a.core.quitAfter = func() { wr.Quit(ctx) }
	a.core.Background()
}

func (a *App) onSecondInstance() {
	if a.ctx != nil {
		wr.WindowUnminimise(a.ctx)
		wr.WindowShow(a.ctx)
	}
}

func (a *App) GetState() State              { return a.core.State() }
func (a *App) RefreshState() State          { return a.core.State() }
func (a *App) QueryServer() ServerStatus    { return a.core.QueryServer() }
func (a *App) Prepare() error               { return a.core.Prepare() }
func (a *App) Repair() error                { return a.core.Repair() }
func (a *App) CancelTask()                  { a.core.CancelTask() }
func (a *App) RemoveInstance() error        { return a.core.RemoveInstance() }
func (a *App) CollectLogs() (string, error) { return a.core.CollectLogs() }
func (a *App) CheckUpdates() State          { return a.core.CheckUpdates() }
func (a *App) SelfUpdate() error            { return a.core.SelfUpdate() }

func (a *App) Play(mode, mapName string) error {
	if err := a.core.Play(mode, mapName); err != nil {
		return err
	}
	return nil
}

func (a *App) SaveSettings(patch map[string]any) (State, error) { return a.core.SaveSettings(patch) }

// PickFolder asks for the GarrysMod folder ("gmod") or the folder of the
// game copy ("instance").
func (a *App) PickFolder(which string) (State, error) {
	title := "Папка Garry's Mod (steamapps\\common\\GarrysMod)"
	def := a.core.gmodPath()
	if which == "instance" {
		title = "Папка для копии игры (около 1,7 ГБ)"
		def = filepath.Dir(a.core.instancePath())
	}
	if _, err := os.Stat(def); err != nil {
		def = ""
	}
	p, err := wr.OpenDirectoryDialog(a.ctx, wr.OpenDialogOptions{Title: title, DefaultDirectory: def, CanCreateDirectories: true})
	if err != nil || p == "" {
		return a.core.State(), err
	}
	switch which {
	case "gmod":
		err = a.core.SetGmodPath(p)
	case "instance":
		err = a.core.SetInstancePath(p)
	default:
		err = errors.New("unknown folder " + which)
	}
	return a.core.State(), err
}

// OpenFolder opens one of the launcher's folders in Explorer.
func (a *App) OpenFolder(which string) error {
	var p string
	switch which {
	case "instance":
		p = a.core.instancePath()
		if _, err := os.Stat(p); err != nil {
			p = filepath.Dir(p)
		}
	case "reports":
		p = a.core.reportsDir()
	case "config":
		p = config.Dir()
	case "gmod":
		p = a.core.gmodPath()
	default:
		return errors.New("unknown folder " + which)
	}
	os.MkdirAll(p, 0o755)
	return winutil.ShellOpen(p)
}

// OpenURL opens web and steam:// links only.
func (a *App) OpenURL(u string) error {
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "steam://") {
		return errors.New("ссылка не поддерживается")
	}
	return winutil.ShellOpen(u)
}
