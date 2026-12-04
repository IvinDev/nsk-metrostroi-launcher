// Package launch starts Garry's Mod from the game copy.
package launch

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/IvinDev/nsk-metrostroi-launcher/internal/config"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/winutil"
)

type Mode string

const (
	Server Mode = "server"
	Single Mode = "single"
)

// Exe returns the game executable inside the copy.
func Exe(root string) string {
	for _, n := range []string{"gmod_win64.exe", "gmod.exe"} {
		p := filepath.Join(root, n)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join(root, "gmod_win64.exe")
}

// Args builds the command line.
func Args(s config.Settings, mode Mode, server, mapName string) ([]string, error) {
	a := []string{"-steam", "-game", "garrysmod", "-condebug"}
	if s.Insecure {
		a = append(a, "-insecure")
	}
	if s.NoVideo {
		a = append(a, "-novid")
	}
	if s.Windowed {
		a = append(a, "-windowed", "-noborder")
	}
	if w, h, ok := strings.Cut(s.Resolution, "x"); ok && isNum(w) && isNum(h) {
		a = append(a, "-w", w, "-h", h)
	}
	a = append(a, SplitArgs(s.ExtraArgs)...)
	switch mode {
	case Server:
		if server == "" {
			return nil, errors.New("адрес сервера не задан")
		}
		a = append(a, "+connect", server)
	case Single:
		if mapName == "" {
			return nil, errors.New("карта не выбрана")
		}
		mp := s.SingleMaxPlayers
		if !isNum(mp) {
			mp = "1"
		}
		a = append(a, "+gamemode", "sandbox", "+maxplayers", mp, "+map", mapName)
	default:
		return nil, errors.New("неизвестный режим " + string(mode))
	}
	return a, nil
}

func isNum(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// SplitArgs splits a command line on spaces, keeping "quoted parts" together.
func SplitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	inQ, has := false, false
	for _, r := range s {
		switch {
		case r == '"':
			inQ = !inQ
			has = true
		case unicode.IsSpace(r) && !inQ:
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has {
		out = append(out, cur.String())
	}
	return out
}

// Start runs the game from root. The returned command is already started.
func Start(root string, args []string) (*exec.Cmd, error) {
	cmd := exec.Command(Exe(root), args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "SteamAppId=4000", "SteamGameId=4000")
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

// Running returns the pids of game processes started from root.
func Running(root string) []uint32 {
	var out []uint32
	r := strings.ToLower(filepath.Clean(root)) + `\`
	for _, p := range winutil.Processes("gmod_win64.exe", "gmod.exe", "hl2.exe") {
		if strings.HasPrefix(strings.ToLower(p.Exe), r) {
			out = append(out, p.PID)
		}
	}
	return out
}
