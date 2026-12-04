// Package steam finds Steam and Garry's Mod, reads the app manifest and starts
// the Steam client when it is not running.
package steam

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/IvinDev/nsk-metrostroi-launcher/internal/winutil"
)

const AppID = "4000"

var (
	libRe   = regexp.MustCompile(`"path"\s*"([^"]+)"`)
	kvRe    = regexp.MustCompile(`"(\w+)"\s+"([^"]*)"`)
	betaRe  = regexp.MustCompile(`(?s)"UserConfig"\s*\{[^}]*"BetaKey"\s+"([^"]*)"`)
	mountRe = regexp.MustCompile(`(?s)"MountedConfig"\s*\{[^}]*"BetaKey"\s+"([^"]*)"`)
)

// Path returns the Steam client folder from the registry, or "".
func Path() string {
	for _, p := range []string{
		winutil.RegString(false, `Software\Valve\Steam`, "SteamPath"),
		winutil.RegString(true, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"),
		winutil.RegString(true, `SOFTWARE\Valve\Steam`, "InstallPath"),
	} {
		if p == "" {
			continue
		}
		p = filepath.Clean(filepath.FromSlash(p))
		if len(p) >= 2 && p[1] == ':' {
			p = strings.ToUpper(p[:1]) + p[1:] // the registry often has "d:/steam"
		}
		if _, err := os.Stat(filepath.Join(p, "steam.exe")); err == nil {
			return p
		}
	}
	return ""
}

func roots() []string {
	var out []string
	if p := Path(); p != "" {
		out = append(out, p)
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if v := os.Getenv(env); v != "" {
			out = append(out, filepath.Join(v, "Steam"))
		}
	}
	for _, d := range "CDEFGH" {
		for _, s := range []string{`:\Steam`, `:\SteamLibrary`, `:\Games\Steam`, `:\Program Files (x86)\Steam`} {
			out = append(out, string(d)+s)
		}
	}
	return out
}

// FindGMod returns the GarrysMod folder from Steam's libraries, or "".
func FindGMod() string {
	var cands []string
	for _, root := range roots() {
		cands = append(cands, filepath.Join(root, "steamapps", "common", "GarrysMod"))
		b, err := os.ReadFile(filepath.Join(root, "steamapps", "libraryfolders.vdf"))
		if err != nil {
			continue
		}
		for _, m := range libRe.FindAllStringSubmatch(string(b), -1) {
			lib := strings.ReplaceAll(m[1], `\\`, `\`)
			cands = append(cands, filepath.Join(lib, "steamapps", "common", "GarrysMod"))
		}
	}
	for _, c := range cands {
		if IsGMod(c) {
			return c
		}
	}
	return ""
}

// IsGMod reports whether dir is a Garry's Mod client install.
func IsGMod(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "garrysmod", "gameinfo.txt")); err != nil {
		return false
	}
	for _, exe := range []string{"gmod_win64.exe", "gmod.exe", "hl2.exe"} {
		if _, err := os.Stat(filepath.Join(dir, exe)); err == nil {
			return true
		}
	}
	return false
}

// SteamApps returns the steamapps folder that holds a GarrysMod install.
func SteamApps(gmod string) string {
	return filepath.Dir(filepath.Dir(gmod)) // ...\steamapps\common\GarrysMod -> ...\steamapps
}

type Manifest struct {
	BuildID string
	Branch  string // BetaKey; "" or "public" for the default branch
	Updated time.Time
}

// ReadManifest reads appmanifest_4000.acf next to a GarrysMod install.
func ReadManifest(gmod string) Manifest {
	var m Manifest
	b, err := os.ReadFile(filepath.Join(SteamApps(gmod), "appmanifest_"+AppID+".acf"))
	if err != nil {
		return m
	}
	s := string(b)
	for _, kv := range kvRe.FindAllStringSubmatch(s, -1) {
		switch kv[1] {
		case "buildid":
			if m.BuildID == "" {
				m.BuildID = kv[2]
			}
		}
	}
	if x := mountRe.FindStringSubmatch(s); x != nil {
		m.Branch = x[1]
	} else if x := betaRe.FindStringSubmatch(s); x != nil {
		m.Branch = x[1]
	}
	if m.Branch == "" {
		m.Branch = "public"
	}
	return m
}

// SteamInf returns PatchVersion from garrysmod/steam.inf of an install.
func SteamInf(gmod string) string {
	b, err := os.ReadFile(filepath.Join(gmod, "garrysmod", "steam.inf"))
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "PatchVersion="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Running reports whether the Steam client runs with a user logged in.
func Running() bool {
	pid := winutil.RegDword(`Software\Valve\Steam\ActiveProcess`, "pid")
	user := winutil.RegDword(`Software\Valve\Steam\ActiveProcess`, "ActiveUser")
	if pid == 0 || user == 0 {
		return false
	}
	for _, p := range winutil.Processes("steam.exe") {
		if uint64(p.PID) == pid {
			return true
		}
	}
	return false
}

// Start launches Steam (minimised) and waits until a user is logged in.
func Start(ctx context.Context, timeout time.Duration) error {
	if Running() {
		return nil
	}
	p := Path()
	if p == "" {
		return errNoSteam
	}
	if len(winutil.Processes("steam.exe")) == 0 {
		cmd := winutil.HiddenCmd(filepath.Join(p, "steam.exe"), "-silent")
		cmd.Dir = p
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if Running() {
			time.Sleep(3 * time.Second) // let it finish logging in before the game asks for it
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return errSteamTimeout
}

type steamErr string

func (e steamErr) Error() string { return string(e) }

const (
	errNoSteam      = steamErr("Steam не найден")
	errSteamTimeout = steamErr("Steam не запустился: войдите в аккаунт и попробуйте ещё раз")
)

// WorkshopInstalled returns the ids of Garry's Mod workshop items on disk.
func WorkshopInstalled(gmod string) map[string]bool {
	out := map[string]bool{}
	ents, err := os.ReadDir(filepath.Join(SteamApps(gmod), "workshop", "content", AppID))
	if err != nil {
		return out
	}
	for _, e := range ents {
		if e.IsDir() {
			out[e.Name()] = true
		}
	}
	return out
}
