package config

import (
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
)

// ErrVersionRequested is returned by Load when --version is passed.
var ErrVersionRequested = errors.New("version requested")

// Config captures runtime configuration for the application.
type Config struct {
	App      AppConfig
	Logging  Logging
	Features Features
	Flags    map[string]string
	Args     []string
	Command  []string

	// explicit records the settings a flag or env var set, which
	// ApplyPluginOptions must leave alone.
	explicit map[string]bool
}

type Logging struct {
	FilePath      string
	Trace         bool
	DebugToSQLite bool
}

type Features struct {
	Verbose bool
}

const (
	envSocketPath          = "TMUX_POPUP_CONTROL_SOCKET"
	envWidth               = "TMUX_POPUP_CONTROL_WIDTH"
	envHeight              = "TMUX_POPUP_CONTROL_HEIGHT"
	envShowFooter          = "TMUX_POPUP_CONTROL_FOOTER"
	envVerbose             = "TMUX_POPUP_CONTROL_VERBOSE"
	envTrace               = "TMUX_POPUP_CONTROL_TRACE"
	envLogFile             = "TMUX_POPUP_CONTROL_LOG_FILE"
	envRootMenu            = "TMUX_POPUP_CONTROL_ROOT_MENU"
	envMenuArgs            = "TMUX_POPUP_CONTROL_MENU_ARGS"
	envClient              = "TMUX_POPUP_CONTROL_CLIENT"
	envSession             = "TMUX_POPUP_CONTROL_SESSION"
	envSessionStorageDir   = "TMUX_POPUP_CONTROL_SESSION_STORAGE_DIR"
	envRestorePaneContents = "TMUX_POPUP_CONTROL_RESTORE_PANE_CONTENTS"
	envNoPreview           = "TMUX_POPUP_CONTROL_NO_PREVIEW"
	envTreeStyle           = "TMUX_POPUP_CONTROL_TREE_STYLE"
	envMenuStyle           = "TMUX_POPUP_CONTROL_MENU_STYLE"
)

// Load parses configuration from CLI arguments and environment variables.
func Load() (Config, error) {
	return LoadArgs(os.Args[1:], os.Environ())
}

// LoadArgs allows tests to supply specific args/environment.
func LoadArgs(args []string, environ []string) (Config, error) {
	env := parseEnv(environ)

	fs := flag.NewFlagSet("tmux-popup-control", flag.ContinueOnError)
	fs.SetOutput(new(strings.Builder))

	socket := fs.String("socket", envOrDefault(env, envSocketPath, ""), "path to the tmux socket (overrides environment detection)")
	width := fs.Int("width", envOrInt(env, envWidth, 0), "desired viewport width in cells (0 uses terminal width)")
	height := fs.Int("height", envOrInt(env, envHeight, 0), "desired viewport height in rows (0 uses terminal height)")
	footer := fs.Bool("footer", envOrBool(env, envShowFooter, false), "enable footer hint row (disabled by default)")
	trace := fs.Bool("trace", envOrBool(env, envTrace, false), "enable verbose JSON trace logging")
	debugToSQLite := fs.Bool("debug-to-sqlite", false, "write structured debug events and spans to a sqlite database next to the binary (requires a build with -tags sqlitedebug)")
	verbose := fs.Bool("verbose", envOrBool(env, envVerbose, false), "print success messages for actions")
	noPreview := fs.Bool("no-preview", envOrBool(env, envNoPreview, false), "disable the preview panel")
	treeStyle := fs.String("tree-style", envOrDefault(env, envTreeStyle, ""), "session tree connector style: classic, arrow, box, compact, rounded")
	menuStyle := fs.String("menu-style", envOrDefault(env, envMenuStyle, ""), "root menu style: nested (default) or flat (every action in one list)")
	logFile := fs.String("log-file", envOrDefault(env, envLogFile, ""), "path to the log file")
	rootMenu := fs.String("root-menu", envOrDefault(env, envRootMenu, ""), "open directly into the specified menu path")
	menuArgs := fs.String("menu-args", envOrDefault(env, envMenuArgs, ""), "arguments for the target menu (e.g. 'expanded' for session:tree)")
	showVersion := fs.Bool("version", false, "print version and exit")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	for name, key := range map[string]string{"footer": envShowFooter, "tree-style": envTreeStyle, "no-preview": envNoPreview, "menu-style": envMenuStyle} {
		if strings.TrimSpace(env[key]) != "" {
			explicit[name] = true
		}
	}

	if *showVersion {
		return Config{}, ErrVersionRequested
	}

	if *width < 0 {
		return Config{}, fmt.Errorf("width must be >= 0 (got %d)", *width)
	}
	if *height < 0 {
		return Config{}, fmt.Errorf("height must be >= 0 (got %d)", *height)
	}

	cfg := Config{
		App: AppConfig{
			SocketPath:          *socket,
			Width:               *width,
			Height:              *height,
			ShowFooter:          *footer,
			Verbose:             *verbose,
			RootMenu:            strings.TrimSpace(*rootMenu),
			MenuArgs:            strings.TrimSpace(*menuArgs),
			ClientID:            envOrDefault(env, envClient, ""),
			SessionName:         envOrDefault(env, envSession, ""),
			SessionStorageDir:   envOrDefault(env, envSessionStorageDir, ""),
			RestorePaneContents: envOrBool(env, envRestorePaneContents, false),
			NoPreview:           *noPreview,
			TreeStyle:           strings.TrimSpace(*treeStyle),
			MenuStyle:           strings.TrimSpace(*menuStyle),
		},
		Logging: Logging{
			FilePath:      *logFile,
			Trace:         *trace,
			DebugToSQLite: *debugToSQLite,
		},
		Features: Features{
			Verbose: *verbose,
		},
		Flags: map[string]string{
			"socket":        *socket,
			"width":         strconv.Itoa(*width),
			"height":        strconv.Itoa(*height),
			"footer":        strconv.FormatBool(*footer),
			"trace":         strconv.FormatBool(*trace),
			"debugToSQLite": strconv.FormatBool(*debugToSQLite),
			"verbose":       strconv.FormatBool(*verbose),
			"logFile":       *logFile,
			"rootMenu":      strings.TrimSpace(*rootMenu),
			"menuArgs":      strings.TrimSpace(*menuArgs),
			"treeStyle":     strings.TrimSpace(*treeStyle),
		},
		Args:     slices.Clone(args),
		Command:  slices.Clone(fs.Args()),
		explicit: explicit,
	}

	return cfg, nil
}

// ApplyPluginOptions fills the settings that also exist as tmux options
// (@tmux-popup-control-footer, -tree-style, -no-preview, -menu-style) from opts, unless a
// flag or env var already set them.
func (cfg Config) ApplyPluginOptions(opts map[string]string) Config {
	cfg.Flags = maps.Clone(cfg.Flags)
	if cfg.Flags == nil {
		cfg.Flags = map[string]string{}
	}
	if v, ok := parseTmuxBool(opts["@tmux-popup-control-footer"]); ok && !cfg.explicit["footer"] {
		cfg.App.ShowFooter = v
		cfg.Flags["footer"] = strconv.FormatBool(v)
	}
	if v, ok := parseTmuxBool(opts["@tmux-popup-control-no-preview"]); ok && !cfg.explicit["no-preview"] {
		cfg.App.NoPreview = v
	}
	if v := strings.TrimSpace(opts["@tmux-popup-control-tree-style"]); v != "" && !cfg.explicit["tree-style"] {
		cfg.App.TreeStyle = v
		cfg.Flags["treeStyle"] = v
	}
	if v := strings.TrimSpace(opts["@tmux-popup-control-menu-style"]); v != "" && !cfg.explicit["menu-style"] {
		cfg.App.MenuStyle = v
	}
	return cfg
}

// parseTmuxBool accepts tmux flag spellings (on/off) as well as Go's.
func parseTmuxBool(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "yes":
		return true, true
	case "off", "no":
		return false, true
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	return b, err == nil
}

func parseEnv(environ []string) map[string]string {
	values := make(map[string]string, len(environ))
	for _, entry := range environ {
		if entry == "" {
			continue
		}
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		values[key] = value
	}
	return values
}

func envOrDefault(env map[string]string, key, fallback string) string {
	if v, ok := env[key]; ok {
		return v
	}
	return fallback
}

func envOrInt(env map[string]string, key string, fallback int) int {
	v, ok := env[key]
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return parsed
}

func envOrBool(env map[string]string, key string, fallback bool) bool {
	v, ok := env[key]
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return parsed
}

// Validate ensures required minimum configuration is present.
func Validate(cfg Config) error {
	// Additional validation hooks can be placed here as configuration evolves.
	return nil
}

// AppConfig is what the TUI itself is started with: the part of Config that
// internal/app consumes.
type AppConfig struct {
	SocketPath          string
	Width               int
	Height              int
	ShowFooter          bool
	Verbose             bool
	RootMenu            string
	MenuArgs            string
	ClientID            string
	SessionName         string
	SessionStorageDir   string
	RestorePaneContents bool
	NoPreview           bool
	TreeStyle           string
	MenuStyle           string
	// ResurrectOp is set to "save" or "restore" when launched as a popup
	// instance for the save/restore-sessions CLI subcommand.
	ResurrectOp   string
	ResurrectName string // snapshot name (save --name)
	ResurrectFrom string // save file path or name (restore --from)
}
