package resurrect

import "time"

// withTmuxOptionFn replaces tmuxOptionFn for the duration of a test and
// returns a restore function.
func withTmuxOptionFn(fn func(socket, opt string) string) func() {
	orig := storageDeps.ShowOption
	storageDeps.ShowOption = fn
	return func() { storageDeps.ShowOption = orig }
}

func withAutosaveNowFn(fn func() time.Time) func() {
	orig := autosaveNowFn
	autosaveNowFn = fn
	return func() { autosaveNowFn = orig }
}

func withAutosaveSleepFn(fn func(time.Duration)) func() {
	orig := autosaveSleepFn
	autosaveSleepFn = fn
	return func() { autosaveSleepFn = orig }
}

func withWithAutosaveLockFn(fn func(string, func() error) error) func() {
	orig := withAutosaveLockFn
	withAutosaveLockFn = fn
	return func() { withAutosaveLockFn = orig }
}
