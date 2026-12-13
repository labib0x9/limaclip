package main

import (
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The Wails build puts the compiled frontend here before `go build` runs.
//
//go:embed all:frontend/dist
var assets embed.FS

// The window is a small floating Sync button. Its size matches the layout in
// frontend/public/style.css: a drag grip on the left and the button.
const (
	windowWidth  = 116
	windowHeight = 44
)

func main() {
	// Errors go to stderr. The service manager collects them:
	// launchd writes the file named in the plist, systemd writes the journal.
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags)
	log.SetPrefix("limaclip: ")

	app := application.New(application.Options{
		Name:        "LimaClip",
		Description: "Clipboard sync between two machines",
		Services: []application.Service{
			application.NewService(NewLimaClipService()),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			// No Dock icon and no menu bar, so there is no Quit menu.
			// The app stops only when the service is stopped (SIGTERM).
			ActivationPolicy: application.ActivationPolicyAccessory,
		},
	})

	// Frameless: no title bar, so no minimise, maximise or close buttons.
	// AlwaysOnTop keeps it above other windows. KDE on Wayland may ignore it;
	// see README for the Keep Above Others window rule.
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:          "LimaClip",
		Width:          windowWidth,
		Height:         windowHeight,
		MinWidth:       windowWidth,
		MinHeight:      windowHeight,
		MaxWidth:       windowWidth,
		MaxHeight:      windowHeight,
		DisableResize:  true,
		Frameless:      true,
		AlwaysOnTop:    true,
		BackgroundType: application.BackgroundTypeTransparent,
		URL:            "/",
		Mac: application.MacWindow{
			WindowLevel: application.MacWindowLevelFloating,
			// Show on every Space and above full-screen apps.
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary |
				application.MacWindowCollectionBehaviorIgnoresCycle,
		},
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
