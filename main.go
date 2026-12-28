package main

import (
	"embed"
	"os"
	"strings"

	"MyRreader/internal/paths"
	"MyRreader/internal/profiles"
	"MyRreader/internal/server"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// ADR-002: Wails v2.17.1 host_guard rejects wails.localhost during wails dev.
	if allowed := os.Getenv("WAILS_DEV_ALLOWED_HOSTS"); allowed == "" {
		_ = os.Setenv("WAILS_DEV_ALLOWED_HOSTS", "wails.localhost")
	} else if !strings.Contains(allowed, "wails.localhost") {
		_ = os.Setenv("WAILS_DEV_ALLOWED_HOSTS", allowed+",wails.localhost")
	}

	requestedProfile := profiles.ParseProfileFlag(os.Args[1:])
	appPaths, err := paths.ResolveForProfile(requestedProfile)
	if err != nil {
		println("Error resolving paths:", err.Error())
		return
	}

	app := NewApp(appPaths)
	initialWin := app.PrepareWindowState()
	startState := options.Normal
	if initialWin.Maximised {
		startState = options.Maximised
	}

	err = wails.Run(&options.App{
		Title:            "Источник",
		Width:            initialWin.Width,
		Height:           initialWin.Height,
		MinWidth:         800,
		MinHeight:        600,
		WindowStartState: startState,
		AssetServer: &assetserver.Options{
			Assets: assets,
			// ADR-004: Serve chapter assets, covers, and fonts via HTTP handler instead of IPC/base64.
			Handler: server.NewAssetHandlerFull(appPaths.FontsDir, appPaths.CoversDir, app.lookupBookAsset, app.lookupOPDSCover, app.lookupATCover),
		},
		// ADR-002: Do not set DisableWebViewDrop: true when EnableFileDrop is enabled.
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:  true,
			CSSDropProperty: "--wails-drop-target",
			CSSDropValue:    "drop",
		},
		BackgroundColour: &options.RGBA{R: 251, G: 248, B: 241, A: 1},
		Windows: &windows.Options{
			Theme: windows.Dark,
			CustomTheme: &windows.ThemeSettings{
				DarkModeTitleBar:           windows.RGB(52, 31, 20),
				DarkModeTitleBarInactive:   windows.RGB(38, 21, 12),
				DarkModeTitleText:          windows.RGB(236, 212, 169),
				DarkModeTitleTextInactive:  windows.RGB(168, 142, 106),
				DarkModeBorder:             windows.RGB(132, 99, 62),
				DarkModeBorderInactive:     windows.RGB(74, 51, 33),
				LightModeTitleBar:          windows.RGB(52, 31, 20),
				LightModeTitleBarInactive:  windows.RGB(38, 21, 12),
				LightModeTitleText:         windows.RGB(236, 212, 169),
				LightModeTitleTextInactive: windows.RGB(168, 142, 106),
				LightModeBorder:            windows.RGB(132, 99, 62),
				LightModeBorderInactive:    windows.RGB(74, 51, 33),
			},
		},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
