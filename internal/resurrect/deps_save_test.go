package resurrect

import "github.com/atomicstack/tmux-popup-control/internal/tmux"

// with* helpers replace the package-level vars for the duration of a test and
// return a restore function.

func withFetchSessionsFn(fn func(string) (tmux.SessionSnapshot, error)) func() {
	orig := saveDeps.FetchSessions
	saveDeps.FetchSessions = fn
	return func() { saveDeps.FetchSessions = orig }
}

func withFetchWindowsFn(fn func(string) (tmux.WindowSnapshot, error)) func() {
	orig := saveDeps.FetchWindows
	saveDeps.FetchWindows = fn
	return func() { saveDeps.FetchWindows = orig }
}

func withFetchPanesFn(fn func(string) (tmux.PaneSnapshot, error)) func() {
	orig := saveDeps.FetchPanes
	saveDeps.FetchPanes = fn
	return func() { saveDeps.FetchPanes = orig }
}

func withWritePaneArchiveFn(fn func(path string, contents map[string]string) error) func() {
	orig := saveDeps.WritePaneArchive
	saveDeps.WritePaneArchive = fn
	return func() { saveDeps.WritePaneArchive = orig }
}

func withCapturePaneContentsFn(fn func(socket, target string) (string, error)) func() {
	orig := saveDeps.CapturePaneContents
	saveDeps.CapturePaneContents = fn
	return func() { saveDeps.CapturePaneContents = orig }
}

func withClientInfoFn(fn func(string, string) (string, string)) func() {
	orig := saveDeps.ClientInfo
	saveDeps.ClientInfo = fn
	return func() { saveDeps.ClientInfo = orig }
}
