package resurrect

import (
	"context"

	"github.com/atomicstack/tmux-popup-control/internal/tmux"
)

// with* helpers replace the package-level vars for the duration of a test and
// return a restore function.

func withCreateSessionFn(fn func(tmux.SessionSpec) error) func() {
	orig := restoreDeps.CreateSession
	// A stub has no server to hand out a session id, so the run falls back
	// to targeting the session by name.
	restoreDeps.CreateSession = func(spec tmux.SessionSpec) (string, error) { return "", fn(spec) }
	return func() { restoreDeps.CreateSession = orig }
}

func withCreateWindowFn(fn func(tmux.WindowSpec) error) func() {
	orig := restoreDeps.CreateWindow
	restoreDeps.CreateWindow = fn
	return func() { restoreDeps.CreateWindow = orig }
}

func withRenameWindowFn(fn func(string, string, string) error) func() {
	orig := restoreDeps.RenameWindow
	restoreDeps.RenameWindow = fn
	return func() { restoreDeps.RenameWindow = orig }
}

func withSplitPaneFn(fn func(tmux.PaneSpec) error) func() {
	orig := restoreDeps.SplitPane
	restoreDeps.SplitPane = fn
	return func() { restoreDeps.SplitPane = orig }
}

func withSelectLayoutTargetFn(fn func(string, string, string) error) func() {
	orig := restoreDeps.SelectLayoutTarget
	restoreDeps.SelectLayoutTarget = fn
	return func() { restoreDeps.SelectLayoutTarget = orig }
}

func withRespawnPaneFn(fn func(tmux.PaneSpec) error) func() {
	orig := restoreDeps.RespawnPane
	restoreDeps.RespawnPane = fn
	return func() { restoreDeps.RespawnPane = orig }
}

func withWaitForFn(fn func(ctx context.Context, socketPath, channel string) error) func() {
	orig := restoreDeps.WaitFor
	restoreDeps.WaitFor = fn
	return func() { restoreDeps.WaitFor = orig }
}

func withSelectPaneFn(fn func(string, string) error) func() {
	orig := restoreDeps.SelectPane
	restoreDeps.SelectPane = fn
	return func() { restoreDeps.SelectPane = orig }
}

func withSelectWindowFn(fn func(string, string) error) func() {
	orig := restoreDeps.SelectWindow
	restoreDeps.SelectWindow = fn
	return func() { restoreDeps.SelectWindow = orig }
}

func withSwitchClientFn(fn func(string, string, string) error) func() {
	orig := restoreDeps.SwitchClient
	restoreDeps.SwitchClient = fn
	return func() { restoreDeps.SwitchClient = orig }
}

func withExistingSessionsFn(fn func(string) (tmux.SessionSnapshot, error)) func() {
	orig := restoreDeps.ExistingSessions
	restoreDeps.ExistingSessions = fn
	return func() { restoreDeps.ExistingSessions = orig }
}

func withDefaultCommandFn(fn func(string) string) func() {
	orig := restoreDeps.DefaultCommand
	restoreDeps.DefaultCommand = fn
	return func() { restoreDeps.DefaultCommand = orig }
}

func withExistingWindowIndicesFn(fn func(string, string) (map[int]bool, error)) func() {
	orig := restoreDeps.ExistingWindowIndices
	restoreDeps.ExistingWindowIndices = fn
	return func() { restoreDeps.ExistingWindowIndices = orig }
}

func withSessionOptionNamesFn(fn func(string, string) ([]string, error)) func() {
	orig := restoreDeps.SessionOptionNames
	restoreDeps.SessionOptionNames = fn
	return func() { restoreDeps.SessionOptionNames = orig }
}

func withSetSessionOptionFn(fn func(string, string, string, string) error) func() {
	orig := restoreDeps.SetSessionOption
	restoreDeps.SetSessionOption = fn
	return func() { restoreDeps.SetSessionOption = orig }
}
