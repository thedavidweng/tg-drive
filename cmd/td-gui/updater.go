//go:build gui

package main

import (
	"context"
	_ "embed"
	"net"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/endpoint"
)

//go:embed updater.pub
var updaterPublicKey []byte

// updateManifestURL is the signed update.json attached to every release by
// the gui-update-manifest workflow job (ADR 0061).
const updateManifestURL = "https://github.com/thedavidweng/tg-drive/releases/latest/download/update.json"

// updatesSupported reports whether this build can swap itself. On Linux
// only the AppImage is a single replaceable file; a .deb install is the
// package manager's territory, so the updater stays off unless the
// AppImage runtime exported $APPIMAGE.
func updatesSupported() bool {
	return runtime.GOOS != "linux" || os.Getenv("APPIMAGE") != ""
}

// readIdleTimeout bounds how long a download connection may go without a
// single byte before it is dropped. A total timeout cannot work: the
// artifact is ~93 MB, so any fixed budget either cuts slow connections
// short or never fires. An idle deadline lets a healthy download of any
// size run to completion while a stalled connection dies within a minute
// and the user can retry.
const readIdleTimeout = time.Minute

type idleDeadlineConn struct {
	net.Conn
}

func (c idleDeadlineConn) Read(b []byte) (int, error) {
	_ = c.Conn.SetReadDeadline(time.Now().Add(readIdleTimeout))
	return c.Conn.Read(b)
}

func updateHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 30 * time.Second}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return idleDeadlineConn{conn}, nil
	}
	transport.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: transport}
}

func initUpdater(app *application.App, version string) error {
	ep, err := endpoint.New(endpoint.Config{
		URL:        updateManifestURL,
		HTTPClient: updateHTTPClient(),
	})
	if err != nil {
		return err
	}
	return app.Updater.Init(updater.Config{
		CurrentVersion: version,
		Providers:      []updater.Provider{ep},
		PublicKey:      updaterPublicKey,
	})
}

// checkForUpdatesOnStartup runs one background check at launch. When an
// update exists it hands over to CheckAndInstall, which opens the
// framework's update window and asks the user; nothing installs silently.
func checkForUpdatesOnStartup(app *application.App) {
	go func() {
		ctx := context.Background()
		rel, err := app.Updater.Check(ctx)
		if err != nil {
			app.Logger.Error("update check", "error", err)
			return
		}
		if rel == nil {
			return
		}
		if err := app.Updater.CheckAndInstall(ctx); err != nil {
			app.Logger.Error("update flow", "error", err)
		}
	}()
}

// installUpdateMenu adds the "Check for td-gui Updates…" item: on macOS in
// the app menu after About, elsewhere in Help. The item triggers the full
// framework flow in the background.
func installUpdateMenu(app *application.App) {
	menu := app.Menu.New()
	if runtime.GOOS == "darwin" {
		appMenu := menu.AddSubmenu("td-gui")
		appMenu.AddRole(application.About)
		addUpdateMenuItem(appMenu, app)
		appMenu.AddSeparator()
		appMenu.AddRole(application.ServicesMenu)
		appMenu.AddSeparator()
		appMenu.AddRole(application.Hide)
		appMenu.AddRole(application.HideOthers)
		appMenu.AddRole(application.UnHide)
		appMenu.AddSeparator()
		appMenu.AddRole(application.Quit)
	} else {
		help := menu.AddSubmenu("Help")
		addUpdateMenuItem(help, app)
	}
	app.Menu.SetApplicationMenu(menu)
}

func addUpdateMenuItem(menu *application.Menu, app *application.App) {
	menu.Add("Check for td-gui Updates…").OnClick(func(*application.Context) {
		go func() {
			if err := app.Updater.CheckAndInstall(context.Background()); err != nil {
				app.Logger.Error("update flow", "error", err)
			}
		}()
	})
}
