package main

import (
	"embed"
	"log"

	"github.com/jeffkarney/go-term/internal/config"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	store, err := config.NewStore("")
	if err != nil {
		log.Fatalf("failed to initialize settings store: %v", err)
	}
	settings, err := store.Load()
	if err != nil {
		log.Printf("warning: failed to load settings, using defaults: %v", err)
	}

	startState := options.Normal
	if settings.Window.Maximized {
		startState = options.Maximised
	}

	bg := &options.RGBA{R: 15, G: 18, B: 24, A: 255}
	if settings.UI.Theme == "light" {
		bg = &options.RGBA{R: 246, G: 248, B: 251, A: 255}
	}

	app := NewApp(store)

	err = wails.Run(&options.App{
		Title:            "go-term",
		Width:            settings.Window.Width,
		Height:           settings.Window.Height,
		MinWidth:         960,
		MinHeight:        620,
		WindowStartState: startState,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: bg,
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		log.Fatalf("go-term exited with error: %v", err)
	}
}
