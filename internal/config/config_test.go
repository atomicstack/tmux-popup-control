package config

import "testing"

func TestMenuArgsFlag(t *testing.T) {
	cfg, err := LoadArgs([]string{"--menu-args", "expanded"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.App.MenuArgs != "expanded" {
		t.Fatalf("expected MenuArgs=expanded, got %q", cfg.App.MenuArgs)
	}
}

func TestMenuArgsEnvVar(t *testing.T) {
	cfg, err := LoadArgs(nil, []string{"TMUX_POPUP_CONTROL_MENU_ARGS=expanded"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.App.MenuArgs != "expanded" {
		t.Fatalf("expected MenuArgs=expanded, got %q", cfg.App.MenuArgs)
	}
}

func TestDebugToSQLiteFlag(t *testing.T) {
	cfg, err := LoadArgs([]string{"--debug-to-sqlite"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Logging.DebugToSQLite {
		t.Fatalf("expected DebugToSQLite=true")
	}
}

func TestCommandArgsRetainedAfterGlobalFlags(t *testing.T) {
	cfg, err := LoadArgs([]string{"--debug-to-sqlite", "install-and-init-plugins"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Command) != 1 || cfg.Command[0] != "install-and-init-plugins" {
		t.Fatalf("expected command [install-and-init-plugins], got %#v", cfg.Command)
	}
}

func TestFlagsOverrideEnvironment(t *testing.T) {
	cfg, err := LoadArgs(
		[]string{"--menu-args", "flag-value", "--width", "80", "--trace"},
		[]string{
			"TMUX_POPUP_CONTROL_MENU_ARGS=env-value",
			"TMUX_POPUP_CONTROL_WIDTH=20",
			"TMUX_POPUP_CONTROL_TRACE=false",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.App.MenuArgs != "flag-value" {
		t.Fatalf("expected flag to override env menu args, got %q", cfg.App.MenuArgs)
	}
	if cfg.App.Width != 80 {
		t.Fatalf("expected flag to override env width, got %d", cfg.App.Width)
	}
	if !cfg.Logging.Trace {
		t.Fatal("expected trace flag to override env")
	}
}

func TestNegativeDimensionsRejected(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "width", args: []string{"--width", "-1"}},
		{name: "height", args: []string{"--height", "-1"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := LoadArgs(tt.args, nil); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestInvalidEnvironmentValuesFallBackToDefaults(t *testing.T) {
	cfg, err := LoadArgs(nil, []string{
		"TMUX_POPUP_CONTROL_WIDTH=oops",
		"TMUX_POPUP_CONTROL_HEIGHT=",
		"TMUX_POPUP_CONTROL_FOOTER=maybe",
		"TMUX_POPUP_CONTROL_TRACE=wat",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.App.Width != 0 || cfg.App.Height != 0 {
		t.Fatalf("invalid numeric env vars should fall back to 0, got width=%d height=%d", cfg.App.Width, cfg.App.Height)
	}
	if cfg.App.ShowFooter {
		t.Fatal("invalid footer env var should fall back to false")
	}
	if cfg.Logging.Trace {
		t.Fatal("invalid trace env var should fall back to false")
	}
}

func TestVersionRequested(t *testing.T) {
	if _, err := LoadArgs([]string{"--version"}, nil); err != ErrVersionRequested {
		t.Fatalf("expected ErrVersionRequested, got %v", err)
	}
}

func TestTreeStyleFlagAndEnvVar(t *testing.T) {
	cfg, err := LoadArgs(nil, []string{"TMUX_POPUP_CONTROL_TREE_STYLE=arrow"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.App.TreeStyle != "arrow" {
		t.Fatalf("expected TreeStyle=arrow from env, got %q", cfg.App.TreeStyle)
	}
	cfg, err = LoadArgs([]string{"--tree-style", "box"}, []string{"TMUX_POPUP_CONTROL_TREE_STYLE=arrow"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.App.TreeStyle != "box" {
		t.Fatalf("expected flag to win with TreeStyle=box, got %q", cfg.App.TreeStyle)
	}
}

func TestApplyPluginOptionsFillsUnsetSettings(t *testing.T) {
	cfg, err := LoadArgs(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg = cfg.ApplyPluginOptions(map[string]string{
		"@tmux-popup-control-footer":     "on",
		"@tmux-popup-control-tree-style": "rounded",
		"@tmux-popup-control-no-preview": "1",
	})
	if !cfg.App.ShowFooter || cfg.App.TreeStyle != "rounded" || !cfg.App.NoPreview {
		t.Fatalf("options not applied: %+v", cfg.App)
	}
}

func TestApplyPluginOptionsKeepsFlagsAndEnv(t *testing.T) {
	cfg, err := LoadArgs([]string{"--footer=false", "--tree-style", "box"},
		[]string{"TMUX_POPUP_CONTROL_NO_PREVIEW=0"})
	if err != nil {
		t.Fatal(err)
	}
	cfg = cfg.ApplyPluginOptions(map[string]string{
		"@tmux-popup-control-footer":     "on",
		"@tmux-popup-control-tree-style": "rounded",
		"@tmux-popup-control-no-preview": "on",
	})
	if cfg.App.ShowFooter || cfg.App.TreeStyle != "box" || cfg.App.NoPreview {
		t.Fatalf("explicit settings were overridden: %+v", cfg.App)
	}
}

func TestApplyPluginOptionsIgnoresUnparsableBool(t *testing.T) {
	cfg, _ := LoadArgs(nil, nil)
	cfg = cfg.ApplyPluginOptions(map[string]string{"@tmux-popup-control-footer": "maybe"})
	if cfg.App.ShowFooter {
		t.Fatal("an unparsable option must leave the default")
	}
}

func TestMenuStyleFlagEnvAndOption(t *testing.T) {
	cfg, err := LoadArgs(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.App.MenuStyle != "" {
		t.Fatalf("default MenuStyle = %q, want empty (nested)", cfg.App.MenuStyle)
	}
	if got := cfg.ApplyPluginOptions(map[string]string{"@tmux-popup-control-menu-style": "flat"}).App.MenuStyle; got != "flat" {
		t.Errorf("MenuStyle from the option = %q, want flat", got)
	}

	cfg, err = LoadArgs(nil, []string{"TMUX_POPUP_CONTROL_MENU_STYLE=flat"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.App.MenuStyle != "flat" {
		t.Errorf("MenuStyle from env = %q, want flat", cfg.App.MenuStyle)
	}

	cfg, err = LoadArgs([]string{"--menu-style", "nested"}, []string{"TMUX_POPUP_CONTROL_MENU_STYLE=flat"})
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ApplyPluginOptions(map[string]string{"@tmux-popup-control-menu-style": "flat"}).App.MenuStyle; got != "nested" {
		t.Errorf("MenuStyle with an explicit flag = %q, want nested", got)
	}
}
