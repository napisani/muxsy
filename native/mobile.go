//go:build ios || android

package main

import (
	"fmt"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/napisani/muxsy/native/start"
)

func platform() string { return runtime.GOOS }

// localDaemon is nil: a phone runs none.
func localDaemon() start.Local { return nil }

// app is the native side of a phone, which shows one window.
type app struct{ window *application.WebviewWindow }

func newApp(_ *application.App, window *application.WebviewWindow) *app { return &app{window: window} }

func (*app) show() {}

// A phone's icon takes a count only with leave to notify, which nothing here
// asks for yet.
func (*app) badge(int) {}

func (*app) open(url string) { application.Mobile.OpenURL(url) }

func (a *app) home(reason string) {
	if runtime.GOOS == "android" {
		// SetURL does nothing on Android, whose activity owns navigation.
		a.window.ExecJS(fmt.Sprintf("location.href = %q", "https://wails.localhost"+startPage(reason)))
		return
	}
	a.window.SetURL(startPage(reason))
}
