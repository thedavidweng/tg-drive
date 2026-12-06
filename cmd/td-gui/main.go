//go:build gui

// Command td-gui is the desktop GUI (ADR 0031). It is the only package that
// imports Wails; build it with -tags gui after building the frontend.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/thedavidweng/tg-drive/frontend"
	"github.com/thedavidweng/tg-drive/internal/gui"
	"github.com/thedavidweng/tg-drive/internal/version"
)

func main() {
	// --version answers before any window or display exists, so the
	// packaging scripts can check a release binary's stamp headless.
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(version.Version)
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "td-gui:", err)
		os.Exit(1)
	}
}

// windowsTitleBarTheme tints the Windows title bar to the page: background
// and title text as #RRGGBB, packed into Wails' 0x00BBGGRR.
func windowsTitleBarTheme(background, text uint32) *application.WindowTheme {
	pack := func(rgb uint32) *uint32 {
		bgr := (rgb&0xFF)<<16 | (rgb & 0xFF00) | (rgb>>16)&0xFF
		return &bgr
	}
	return &application.WindowTheme{
		TitleBarColour:  pack(background),
		TitleTextColour: pack(text),
	}
}

// mediaWriteTimeout bounds one media response in server mode: long enough
// for a whole film streamed as a single range response.
const mediaWriteTimeout = 24 * time.Hour

// mediaMiddleware mounts the preview media route (ADR 0046) ahead of the
// embedded frontend in the same asset handler, so desktop builds open no
// extra listener.
func mediaMiddleware(media http.Handler) application.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, gui.MediaRoute) {
				media.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func run() error {
	svc, closeGUI, err := gui.Open()
	if err != nil {
		return err
	}
	defer closeGUI()

	// desk is assigned once the window exists; the app options' callbacks
	// (a second launch, an OS quit request) can only fire after app.Run,
	// so the indirection never observes nil in practice — the guards keep
	// that honest.
	var desk *desktop
	app := application.New(application.Options{
		Name:        "td-gui",
		Description: "Telegram-backed drive",
		Services: []application.Service{
			application.NewService(svc.Drive),
			application.NewService(svc.Auth),
			application.NewService(svc.Channels),
			application.NewService(svc.Transfers),
			application.NewService(svc.Settings),
			application.NewService(svc.Import),
			application.NewService(svc.Maintenance),
		},
		Assets: application.AssetOptions{
			Handler:    application.BundledAssetFileServer(frontend.Assets()),
			Middleware: mediaMiddleware(svc.MediaHandler()),
		},
		// Server mode (UI previews, headless tests) serves the media route
		// over Wails' loopback server, whose default 30s write timeout
		// would cut a video stream mid-playback.
		Server: application.ServerOptions{WriteTimeout: mediaWriteTimeout},
		SingleInstance: singleInstanceOptions(func() {
			if desk != nil {
				desk.show()
			}
		}),
		ShouldQuit: func() bool {
			return desk == nil || desk.shouldQuit()
		},
		Mac: application.MacOptions{
			// The window's close hides to the tray instead of destroying
			// the window, so the app must not quit when the last window
			// closes; quitting is the tray menu's or the OS quit path's
			// job.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})
	// Self-update (ADR 0061): the endpoint provider reads the signed
	// update.json every release publishes. Errors are logged, never fatal —
	// a broken update feed must not keep the app from starting. .deb
	// installs are the package manager's, so Linux only updates as an
	// AppImage.
	if updatesSupported() {
		if err := initUpdater(app, version.Version); err != nil {
			app.Logger.Error("updater init", "error", err)
		} else {
			installUpdateMenu(app)
			checkForUpdatesOnStartup(app)
		}
	}
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "td",
		Width:     960,
		Height:    640,
		MinWidth:  640,
		MinHeight: 420,
		URL:       "/",
		// Files dragged from the OS onto a data-file-drop-target element
		// surface as the window's WindowFilesDropped event.
		EnableFileDrop: true,
		// Windows and Linux only mount the application menu in the window
		// when asked; without this the Help menu's update item never shows.
		UseApplicationMenu: true,
		Mac: application.MacWindow{
			// The inset hidden title bar: the traffic lights float over
			// the frontend's header, which is the window's drag region
			// (--wails-draggable in index.css, padded on darwin).
			TitleBar: application.MacTitleBarHiddenInset,
		},
		Windows: application.WindowsWindow{
			// Tint the title bar to the page's background in both themes
			// (the window frame otherwise stays the OS default).
			CustomTheme: application.ThemeSettings{
				DarkModeActive:    windowsTitleBarTheme(0x1a1a1e, 0xededf1),
				DarkModeInactive:  windowsTitleBarTheme(0x1a1a1e, 0x8b8b94),
				LightModeActive:   windowsTitleBarTheme(0xf4f4f6, 0x1c1c21),
				LightModeInactive: windowsTitleBarTheme(0xf4f4f6, 0x85858d),
			},
		},
	})
	// desk exists before any emitter or the index sync can fire.
	desk = newDesktop(app, win, svc)
	// Clicking "Restart & Apply" consents to quitting, so the transfers
	// quit-confirmation must not deflect the updater's quit: a deflected
	// quit leaves the helper waiting on a process that never exits and the
	// updater wedged against retrying for the rest of the run.
	app.Event.On(updater.EventUserRestart, func(*application.CustomEvent) {
		desk.allowQuit()
	})
	svc.SetPromptEmitter(func(p gui.AuthPrompt) {
		app.Event.Emit(EventAuthPrompt, p)
	})
	svc.SetDriveEmitter(func(name string, data any) {
		app.Event.Emit(name, data)
	})
	svc.SetTransferEmitter(func(name string, data any) {
		app.Event.Emit(name, data)
		desk.observeTransfer(name, data)
	})
	svc.SetFilePicker(newPicker(app))
	svc.SetImportEmitter(func(name string, data any) {
		app.Event.Emit(name, data)
	})
	svc.SetMaintenanceEmitter(func(name string, data any) {
		app.Event.Emit(name, data)
	})
	svc.SetChannelsEmitter(func(name string, data any) {
		app.Event.Emit(name, data)
	})
	syncCtx, stopSync := context.WithCancel(context.Background())
	defer stopSync()
	svc.StartSync(syncCtx, gui.DefaultSyncInterval)
	// The facade never sees the window: a native file drop becomes the
	// typed files-dropped event, and the frontend starts the upload through
	// the Transfers facade like any picker-chosen upload.
	win.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		files := event.Context().DroppedFiles()
		if len(files) == 0 {
			return
		}
		app.Event.Emit(gui.EventFilesDropped, gui.FilesDropped{Paths: files})
	})
	// The facade watches the Omarchy theme; every change reaches the
	// frontend as the typed event.
	if svc.Settings.ThemeChanges != nil {
		go func() {
			for th := range svc.Settings.ThemeChanges {
				app.Event.Emit(gui.OmarchyThemeChangedEvent, th)
			}
		}()
	}
	return app.Run()
}
