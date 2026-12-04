// NSK Metrostroi launcher: keeps a patched copy of Garry's Mod next to the
// Steam one and starts it on the Novosibirsk Metrostroi server or in single
// player. See README.md.
package main

import (
	"embed"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/IvinDev/nsk-metrostroi-launcher/internal/config"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/manifest"
	"github.com/IvinDev/nsk-metrostroi-launcher/internal/selfupdate"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

// set with -ldflags "-X main.version=1.2.3" by the build
var version = "dev"

const defaultManifestURL = "https://raw.githubusercontent.com/IvinDev/nsk-metrostroi-launcher/main/manifest/manifest.json"

//go:embed all:frontend/dist
var assets embed.FS

//go:embed manifest/manifest.json
var builtinManifest []byte

func setupLog() {
	p := filepath.Join(config.Dir(), "launcher.log")
	if fi, err := os.Stat(p); err == nil && fi.Size() > 2<<20 {
		os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.SetOutput(io.Discard)
		return
	}
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags)
	log.Printf("---- NSK Metrostroi launcher %s", version)
}

func main() {
	setupLog()
	manifest.UserAgent = "NSKMetroLauncher/" + version
	selfupdate.Cleanup()

	if len(os.Args) > 2 && os.Args[1] == "--cli" {
		os.Exit(runCLI(os.Args[2:]))
	}

	app := NewApp()
	err := wails.Run(&options.App{
		Title:            "Novosibirsk Metrostroi",
		Width:            1200,
		Height:           720,
		MinWidth:         1100,
		MinHeight:        680,
		Frameless:        true,
		BackgroundColour: &options.RGBA{R: 8, G: 11, B: 16, A: 255},
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup,
		Bind:             []interface{}{app},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "nsk-metrostroi-launcher-6f1c2b",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) { app.onSecondInstance() },
		},
		Windows: &windows.Options{
			Theme:                windows.Dark,
			WebviewUserDataPath:  filepath.Join(config.Dir(), "webview"),
			DisableWindowIcon:    false,
			IsZoomControlEnabled: false,
		},
	})
	if err != nil {
		log.Printf("wails: %v", err)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
