//go:build linux || windows || (darwin && cgo)

package main

import (
	"context"
	_ "embed"
	"runtime"

	"fyne.io/systray"
)

const hasTray = true

//go:embed assets/tray.png
var trayPNG []byte

//go:embed assets/tray.ico
var trayICO []byte

func runTray(ctx context.Context, a *App, w *Web) {
	systray.Run(func() {
		if runtime.GOOS == "windows" {
			systray.SetIcon(trayICO)
		} else {
			systray.SetIcon(trayPNG)
		}
		systray.SetTooltip("Capri")
		open := systray.AddMenuItem("Open Capri", "Open the consent page")
		stop := systray.AddMenuItem("Stop everything now", "Cancel every permission and job")
		quit := systray.AddMenuItem("Quit", "Close Capri host")
		go func() {
			for {
				select {
				case <-open.ClickedCh:
					openBrowser(w.URL())
				case <-stop.ClickedCh:
					a.killSwitch()
				case <-quit.ClickedCh:
					systray.Quit()
				case <-ctx.Done():
					systray.Quit()
					return
				}
			}
		}()
	}, nil)
}
