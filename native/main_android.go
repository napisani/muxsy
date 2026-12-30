//go:build android

package main

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// A shared library's main is never called, so Wails' activity is given it. It
// calls it for each activity, but Back ends only the activity: the next one
// joins the app that still runs in the process.
func init() { application.RegisterAndroidMain(sync.OnceFunc(main)) }
