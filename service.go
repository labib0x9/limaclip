package main

import (
	"context"

	"limaclip/internal/limaclip"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// LimaClipService is the small Wails-facing wrapper around the sync engine.
// SyncNow and GetStatus are exposed to JavaScript by Wails. The startup and
// shutdown hooks are recognized by Wails and are not exposed as buttons.
type LimaClipService struct {
	engine *limaclip.Engine
}

func NewLimaClipService() *LimaClipService {
	return &LimaClipService{engine: limaclip.NewEngine()}
}

func (s *LimaClipService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	s.engine.SetStatusHandler(func(status limaclip.Status) {
		if app := application.Get(); app != nil {
			app.Event.Emit("status", status)
		}
	})
	s.engine.Start()
	return nil
}

func (s *LimaClipService) ServiceShutdown() error {
	s.engine.Stop()
	return nil
}

// SyncNow pulls the peer clipboard immediately.
func (s *LimaClipService) SyncNow() limaclip.Status {
	return s.engine.SyncNow()
}

// GetStatus is called once by the UI on load.
func (s *LimaClipService) GetStatus() limaclip.Status {
	return s.engine.Status()
}
