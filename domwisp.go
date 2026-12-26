// Package domwisp provides a non-visual browser for Go programs.
// Create a session per user and close it when done.
// The worker and cmd subpackages provide optional JSON Lines and CLI adapters.
package domwisp

import "github.com/crzptn/domwisp/core"

// These aliases keep the public API interchangeable with the core engine.
type (
	Config           = core.Config
	BrowserConfig    = core.BrowserConfig
	JavaScriptConfig = core.JavaScriptConfig
	Screen           = core.Screen
	Viewport         = core.Viewport
	SnapshotConfig   = core.SnapshotConfig
	UploadConfig     = core.UploadConfig
	UploadFile       = core.UploadFile
	Session          = core.Session
	Action           = core.Action
	Snapshot         = core.Snapshot
	Element          = core.Element
	Control          = core.Control
	Option           = core.Option
)

var (
	ErrOrigin      = core.ErrOrigin
	ErrPost        = core.ErrPost
	ErrTarget      = core.ErrTarget
	ErrNoHistory   = core.ErrNoHistory
	ErrPostReplay  = core.ErrPostReplay
	ErrSelector    = core.ErrSelector
	ErrAmbiguous   = core.ErrAmbiguous
	ErrWaitTimeout = core.ErrWaitTimeout
)

// New creates a browser session for the configured origin.
func New(cfg Config) (*Session, error) {
	return core.New(cfg)
}
