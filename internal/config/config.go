// Package config reads and writes the desktop app's settings file.
//
// The file is small, hand-editable and strictly parsed: an unknown key is
// an error rather than a silently ignored line, because a typo that does
// nothing is worse than a startup message that says which key is wrong.
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Limits. A settings file is a few lines: anything larger is not the file
// this app wrote, and reading it would be doing what an attacker asks.
const (
	// MaxFileSize bounds the file read at startup.
	MaxFileSize = 1 << 20 // 1 MiB
	// MinRefreshInterval and MaxRefreshInterval bound auto-refresh.
	MinRefreshInterval = 500 * time.Millisecond
	MaxRefreshInterval = 5 * time.Minute
	// Window size limits, in device-independent pixels.
	MinWindowWidth     = 720
	MinWindowHeight    = 480
	MaxWindowDimension = 10000
)

// DefaultRefreshInterval is the period live data collects at, chosen from a
// measured cost: one overview collection is about 320 ms of CPU here, so one
// second would keep a third of a core busy and two seconds a sixth.
const DefaultRefreshInterval = 2 * time.Second

// Window is the size a window opens at, and the size it is remembered with.
type Window struct {
	Width  int `yaml:"width"`
	Height int `yaml:"height"`
}

// Config is the whole settings file.
type Config struct {
	// AutoRefresh starts the app collecting periodically. On by default: a
	// system tool that shows a still picture while the machine moves is
	// reporting history. Collection pauses while the window is hidden or in
	// the background, so being live costs nothing while nobody is looking.
	AutoRefresh bool `yaml:"auto_refresh"`
	// RefreshInterval is the period of auto-refresh.
	RefreshInterval Duration `yaml:"refresh_interval"`
	// Tab is the page the app opens on, by the sidebar's ID.
	Tab string `yaml:"tab"`
	// Theme is the appearance: "system", "light" or "dark". System follows
	// the desktop, which is what most people want and what the OS sets at
	// night.
	Theme string `yaml:"theme"`
	// Language is the interface language's BCP 47 tag, or "" to follow the
	// user's languages.
	Language string `yaml:"language"`
	// Window is the size the app opens its window at.
	Window Window `yaml:"window"`
}

// Theme values the file may hold.
const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Themes are the choices a settings page offers.
var Themes = []string{ThemeSystem, ThemeLight, ThemeDark}

// Default returns the settings the app uses when it has no file.
//
// Live data is on by default: a system inspector that only updates when
// asked shows history while claiming to show the machine. The refresh pauses
// whenever the window is hidden or inactive, so being live costs nothing
// while nobody is looking.
//
// The period is two seconds because the cost was measured rather than
// guessed. One collection of the overview - every process, every socket -
// takes about 120 ms of wall time and 320 ms of CPU on a machine with 650
// processes, so at one second the tool holds a third of a core to watch the
// machine, and at two seconds a sixth. That is the difference between a
// monitor and the load it reports.
func Default() Config {
	return Config{
		AutoRefresh:     true,
		RefreshInterval: Duration(DefaultRefreshInterval),
		Tab:             "overview",
		Theme:           ThemeSystem,
		Language:        "",
		Window:          Window{Width: 1180, Height: 760},
	}
}

// Duration is a time.Duration written in the file as "2s" rather than as a
// number of nanoseconds, which nobody can read.
type Duration time.Duration

// Duration returns the value as a time.Duration.
func (d Duration) Duration() time.Duration { return time.Duration(d) }

// UnmarshalYAML reads "2s", "1m30s" and the other forms time.ParseDuration
// accepts.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var text string
	if err := node.Decode(&text); err != nil {
		return fmt.Errorf("refresh_interval must be a duration such as 2s: %w", err)
	}
	parsed, err := time.ParseDuration(text)
	if err != nil {
		return fmt.Errorf("refresh_interval %q is not a duration: %w", text, err)
	}
	*d = Duration(parsed)
	return nil
}

// MarshalYAML writes the duration back in the form it is read in.
func (d Duration) MarshalYAML() (any, error) {
	return time.Duration(d).String(), nil
}

// Normalised fills the values a file may leave out, so that the rest of the
// app reads one shape. It runs after loading and before saving.
func (c Config) Normalised() Config {
	if c.Theme == "" {
		c.Theme = ThemeSystem
	}
	if c.RefreshInterval <= 0 {
		c.RefreshInterval = Duration(DefaultRefreshInterval)
	}
	if c.Tab == "" {
		c.Tab = "overview"
	}
	return c
}

// Validate checks the values a file may hold. It runs on load, so that a
// value out of range is reported rather than half applied.
func (c Config) Validate() error {
	switch {
	case c.RefreshInterval.Duration() < MinRefreshInterval:
		return fmt.Errorf("refresh_interval %v is below the %v minimum", c.RefreshInterval.Duration(), MinRefreshInterval)
	case c.RefreshInterval.Duration() > MaxRefreshInterval:
		return fmt.Errorf("refresh_interval %v is above the %v maximum", c.RefreshInterval.Duration(), MaxRefreshInterval)
	}
	if c.Window.Width < MinWindowWidth || c.Window.Width > MaxWindowDimension {
		return fmt.Errorf("window.width %d is outside %d–%d", c.Window.Width, MinWindowWidth, MaxWindowDimension)
	}
	if c.Window.Height < MinWindowHeight || c.Window.Height > MaxWindowDimension {
		return fmt.Errorf("window.height %d is outside %d–%d", c.Window.Height, MinWindowHeight, MaxWindowDimension)
	}
	if strings.TrimSpace(c.Tab) == "" {
		return errors.New("tab must not be blank")
	}
	// An empty theme means "follow the desktop", which is what a file
	// written before themes existed says, and what a hand-written one that
	// omits the key says.
	switch c.Theme {
	case "", ThemeSystem, ThemeLight, ThemeDark:
	default:
		return fmt.Errorf("theme %q is not one of %s, %s, %s", c.Theme, ThemeSystem, ThemeLight, ThemeDark)
	}
	// An empty language means "follow the system", so only a non-empty one
	// has to be a language this build knows.
	if c.Language != "" && c.Language != "en" && c.Language != "zh-Hans" && c.Language != "zh" {
		return fmt.Errorf("language %q is not one this build speaks", c.Language)
	}
	return nil
}

// Store is one settings file.
type Store struct {
	Path string
}

// DefaultStore is the settings file of this user, beside the other
// configuration of the desktop rather than inside the workspace.
func DefaultStore() (Store, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return Store{}, fmt.Errorf("locate the configuration directory: %w", err)
	}
	return Store{Path: filepath.Join(dir, "syskit", "config.yaml")}, nil
}

// Load reads the file. A missing file is not an error: it returns the
// defaults, which is what a first run has. A file that exists must parse,
// contain only known keys and hold values in range.
func (s Store) Load() (Config, error) {
	if s.Path == "" {
		return Config{}, errors.New("config: no path")
	}
	info, err := os.Stat(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", s.Path, err)
	}
	if info.IsDir() {
		return Config{}, fmt.Errorf("read %s: it is a directory", s.Path)
	}
	if info.Size() > MaxFileSize {
		return Config{}, fmt.Errorf("read %s: %d bytes is larger than the %d byte limit", s.Path, info.Size(), MaxFileSize)
	}

	file, err := os.Open(s.Path)
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", s.Path, err)
	}
	defer file.Close()

	decoder := yaml.NewDecoder(io.LimitReader(file, MaxFileSize))
	decoder.KnownFields(true)

	config := Default()
	if err := decoder.Decode(&config); err != nil {
		if errors.Is(err, io.EOF) {
			// An empty file is a file with every default in it.
			return Default(), nil
		}
		return Config{}, fmt.Errorf("parse %s: %w", s.Path, err)
	}
	if err := config.Validate(); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", s.Path, err)
	}
	return config.Normalised(), nil
}

// Save writes the file atomically: a temporary file beside it, then a
// rename, so that a crash mid-write leaves the previous settings rather
// than half of the new ones.
func (s Store) Save(config Config) error {
	if s.Path == "" {
		return errors.New("config: no path")
	}
	config = config.Normalised()
	if err := config.Validate(); err != nil {
		return fmt.Errorf("refuse to write %s: %w", s.Path, err)
	}
	data, err := yaml.Marshal(config)
	if err != nil {
		return fmt.Errorf("encode %s: %w", s.Path, err)
	}
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}

	temp, err := os.CreateTemp(dir, ".config-*.yaml")
	if err != nil {
		return fmt.Errorf("write %s: %w", s.Path, err)
	}
	tempName := temp.Name()
	// A failed save must not leave its temporary file behind.
	defer os.Remove(tempName)

	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return fmt.Errorf("write %s: %w", s.Path, err)
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write %s: %w", s.Path, err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("write %s: %w", s.Path, err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", s.Path, err)
	}
	if err := os.Rename(tempName, s.Path); err != nil {
		return fmt.Errorf("replace %s: %w", s.Path, err)
	}
	return nil
}
