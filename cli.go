package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/IvinDev/nsk-metrostroi-launcher/internal/winutil"
)

const cliHelp = `NSKMetro.exe --cli <command>

  status               state as JSON
  prepare              create or update the game copy and apply the patch
  play server          start the game and connect to the server
  play single <map>    start a local game on <map>
  server               query the server (A2S_INFO)
  logs                 pack a report zip
  remove               delete the game copy (links only, never the Steam files)
`

// runCLI is the console mode, handy for scripts and for testing without the
// window. Output goes to the console the exe was started from.
func runCLI(args []string) int {
	winutil.AttachParentConsole()
	done := make(chan struct{})
	var lastErr string
	c := NewCore(func(ev string, data any) {
		if t, ok := data.(TaskEvent); ok {
			if t.Finished {
				lastErr = t.Error
				close(done)
				return
			}
			label := ""
			if t.Step < len(t.Steps) {
				label = t.Steps[t.Step].Label
			}
			if t.Total > 0 {
				fmt.Printf("\r%-36s %5.1f%%  %-60.60s", label, float64(t.Done)*100/float64(t.Total), t.Text)
			} else {
				fmt.Printf("\r%-36s %-68.68s", label, t.Text)
			}
		}
		if ev == "game" {
			b, _ := json.Marshal(data)
			fmt.Printf("\ngame: %s\n", b)
		}
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() { <-ctx.Done(); c.CancelTask() }()
	c.refreshOnline(context.Background())

	wait := func(err error) int {
		if err != nil {
			fmt.Println("error:", err)
			return 1
		}
		<-done
		fmt.Println()
		if lastErr != "" {
			fmt.Println("error:", lastErr)
			return 1
		}
		fmt.Println("ok")
		return 0
	}
	switch args[0] {
	case "status":
		b, _ := json.MarshalIndent(c.State(), "", "  ")
		fmt.Println(string(b))
	case "prepare":
		return wait(c.Prepare())
	case "repair":
		return wait(c.Repair())
	case "play":
		if len(args) < 2 {
			fmt.Print(cliHelp)
			return 2
		}
		m := ""
		if len(args) > 2 {
			m = args[2]
		}
		code := wait(c.Play(args[1], m))
		if code == 0 {
			// stay while the game runs so the exit code is reported
			for c.isGameOn() {
				time.Sleep(time.Second)
			}
		}
		return code
	case "server":
		b, _ := json.MarshalIndent(c.QueryServer(), "", "  ")
		fmt.Println(string(b))
	case "logs":
		p, err := c.CollectLogs()
		if err != nil {
			fmt.Println("error:", err)
			return 1
		}
		fmt.Println(p)
	case "remove":
		if err := c.RemoveInstance(); err != nil {
			fmt.Println("error:", err)
			return 1
		}
		fmt.Println("removed")
	default:
		fmt.Print(strings.TrimSpace(cliHelp) + "\n")
		return 2
	}
	return 0
}
