// Command native is muxsy's native app: a web view on the page the daemon
// serves, with what only a native app can add around it. The page, and every
// decision, stay the daemon's.
package main

import (
	"log"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/napisani/muxsy/native/start"
)

// ground is the page's background, shown until it draws.
var ground = application.NewRGB(0x12, 0x12, 0x0f)

func main() {
	token := start.NewToken()
	assets, err := start.Handler(platform(), token, localDaemon())
	if err != nil {
		log.Fatal(err)
	}
	// Nil until the window exists, which a second launch may not wait for.
	var native atomic.Pointer[app]
	wails := application.New(application.Options{
		Name:        "muxsy",
		Description: "Sessions and agents on every linked host",
		Assets:      application.AssetOptions{Handler: assets, DisableLogging: true},
		RawMessageHandler: func(_ application.Window, text string, _ *application.OriginInfo) {
			// The text and its origin can hold a pairing code: never log them.
			message, err := start.Parse(text, token)
			a := native.Load()
			if err != nil || a == nil {
				return
			}
			switch message.Type {
			case start.Badge:
				a.badge(message.Count)
			case start.Open:
				a.open(message.URL)
			case start.Home:
				a.home(message.Reason)
			}
		},
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
		// A Wayland desktop finds a window's launcher entry and icon by this ID.
		Linux: application.LinuxOptions{ApplicationID: identifier, DisableQuitOnLastWindowClosed: true},
		IOS:   application.IOSOptions{BackgroundColour: ground, DisableInputAccessoryView: true, DisableBounce: true},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: identifier,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if a := native.Load(); a != nil {
					a.show()
				}
			},
		},
	})
	native.Store(newApp(wails, wails.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "muxsy",
		Width:            1280,
		Height:           840,
		MinWidth:         360,
		MinHeight:        480,
		BackgroundColour: ground,
		URL:              "/",
	})))
	if err := wails.Run(); err != nil {
		log.Fatal(err)
	}
}

// identifier names the app to the system.
const identifier = "com.napisani.muxsy"

// startPage is the start page's address, shown for reason.
func startPage(reason string) string { return "/#" + reason }
