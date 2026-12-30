//go:build !ios && !android

package main

import (
	_ "embed"
	"log"
	"runtime"
	"strconv"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/dock"

	"github.com/napisani/muxsy/native/start"
)

//go:embed assets/tray.png
var trayIcon []byte

func platform() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

// localDaemon is nil when this user's runtime directory cannot be told; the
// app still opens other hosts.
func localDaemon() start.Local {
	daemon, err := start.FindDaemon()
	if err != nil {
		log.Print(err)
		return nil
	}
	return daemon
}

// app is the native side of a computer: a tray icon that shows how many agents
// wait, and a window that hides into it instead of closing, so its page keeps
// counting.
type app struct {
	wails  *application.App
	window *application.WebviewWindow
	tray   *application.SystemTray
	dock   *dock.DockService
}

func newApp(wails *application.App, window *application.WebviewWindow) *app {
	a := &app{wails: wails, window: window, tray: wails.SystemTray.New(), dock: dock.New()}
	wails.RegisterService(application.NewService(a.dock))
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if !hasTray() {
			go wails.Quit()
			return
		}
		window.Hide()
		event.Cancel()
	})
	menu := wails.NewMenu()
	menu.Add("Open muxsy").OnClick(func(*application.Context) { a.show() })
	// The way back from a page that did not load, which has no such button.
	menu.Add("Switch host").OnClick(func(*application.Context) { a.home(start.Choose); a.show() })
	menu.AddSeparator()
	menu.Add("Quit muxsy").OnClick(func(*application.Context) { wails.Quit() })
	a.tray.SetTemplateIcon(trayIcon)
	a.tray.SetTooltip("muxsy")
	a.tray.SetMenu(menu)
	a.tray.OnClick(a.show)
	a.tray.OnRightClick(a.tray.OpenMenu)
	return a
}

func (a *app) show() {
	a.window.UnMinimise()
	a.window.Show().Focus()
}

func (a *app) badge(count int) {
	// An empty badge would draw as a dot.
	label, tooltip, mark := "", "muxsy", a.dock.RemoveBadge
	if count > 0 {
		label = strconv.Itoa(count)
		tooltip = "muxsy: " + label + " waiting"
		mark = func() error { return a.dock.SetBadge(label) }
	}
	a.tray.SetLabel(label)
	// Many Linux trays show an icon and nothing beside it.
	a.tray.SetTooltip(tooltip)
	if err := mark(); err != nil {
		log.Printf("badge: %v", err)
	}
}

func (a *app) open(url string) {
	if err := a.wails.Browser.OpenURL(url); err != nil {
		log.Printf("open a link: %v", err)
	}
}

func (a *app) home(reason string) {
	a.badge(0)
	a.window.SetURL(startPage(reason))
}
