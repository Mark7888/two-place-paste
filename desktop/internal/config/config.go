// Package config holds the desktop service's non-secret settings: the port it
// binds, whether it watches the clipboard, whether it applies other devices'
// entries to it, and whether it starts at login.
//
// Nothing secret is stored here. The device private key, the group key and the
// group identifiers live in the keystore (/spec/crypto.md §10); this file is
// an ordinary user-readable JSON file and must stay that way, because SPEC
// §7.2 requires the port to be overridable by hand after a bind failure — a
// user cannot edit what they cannot read.
//
// The sensitive-content filters are the one place a user may put something
// private here: a "contains" filter's value is whatever they typed. That is
// why an exact-match filter, the kind meant for a literal secret, keeps only
// a salted hash (internal/sensitive), and why the documentation recommends it.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Mark7888/two-place-paste/desktop/internal/sensitive"
)

// DefaultPort is the fixed localhost port of SPEC §7.2: dynamic/private range,
// low collision risk. It is overridable precisely because a fixed port can
// still be taken.
const DefaultPort = 47821

// DefaultDir names the per-user directory the settings file lives in, under
// os.UserConfigDir.
const DefaultDir = "TwoPlacePaste"

// FileName is the settings file inside DefaultDir.
const FileName = "desktop.json"

// Settings is the whole of the service's configuration.
//
// Every toggle defaults to false and stay false until the user says otherwise
// (SPEC §7.2): a clipboard watcher, a clipboard that changes by itself and a
// login item are things a user opts into, never things an installer decides
// for them. The exceptions protect rather than act: password-manager
// detection and the private-key detector are on unless turned off, because a
// protection a user has to discover first is one most users never get.
type Settings struct {
	// Port overrides DefaultPort. Zero means the default.
	Port int `json:"port"`

	// AutoWatch enables clipboard polling. Off by default.
	AutoWatch bool `json:"auto_watch"`

	// AutoApply writes an entry another device uploads to the local
	// clipboard as soon as the relay announces it. Off by default.
	AutoApply bool `json:"auto_apply"`

	// AutoUploadMaxBytes bounds what AutoWatch uploads on its own: a clipboard
	// change larger than this is left for the user to send with Upload.
	// Absent means DefaultAutoMaxBytes; zero means no limit. Measured on the
	// clipboard content.
	AutoUploadMaxBytes *int64 `json:"auto_upload_max_bytes,omitempty"`

	// AutoDownloadMaxBytes bounds what AutoApply fetches on its own: an
	// announced entry larger than this is left for the user to fetch with
	// Download or from History. Absent means DefaultAutoMaxBytes; zero means
	// no limit. Measured on the entry as the relay reports it, which is the
	// content plus a few dozen bytes of encryption.
	AutoDownloadMaxBytes *int64 `json:"auto_download_max_bytes,omitempty"`

	// Autostart records the user's intent for the login item. The truth lives
	// in launchd or the registry; this is what the UI shows and what a
	// reinstall restores.
	Autostart bool `json:"autostart"`

	// DeviceName is what this device is called in another device's revocation
	// dialog (SPEC §3.3 step 2). Not a secret.
	DeviceName string `json:"device_name"`

	// UpdateChannel is where updates come from: ChannelStable (the default,
	// also when empty), ChannelBeta or ChannelNightly
	// (docs/internal/plans/versioning-releases-and-updates.md §3).
	UpdateChannel string `json:"update_channel"`

	// AutoUpdate installs Stable and Beta updates without asking. Off by
	// default, like every other toggle. Nightly never installs on its own.
	AutoUpdate bool `json:"auto_update"`

	// NightlyCommit is the full SHA of the commit whose build the Nightly
	// channel installs. Only meaningful on ChannelNightly.
	NightlyCommit string `json:"nightly_commit"`

	// DetectSensitive marks content that a password manager or another
	// application flagged as private, keeping it out of auto-upload. Absent
	// means on.
	DetectSensitive *bool `json:"detect_sensitive,omitempty"`

	// Detectors names the built-in sensitive-content detectors that are on.
	// Absent means sensitive.DefaultDetectors; an empty list means none.
	Detectors *[]string `json:"detectors,omitempty"`

	// Filters are the user's own sensitive-content rules.
	Filters []sensitive.Filter `json:"filters,omitempty"`

	// MultiGroup lets this installation keep several groups and switch
	// between them from a Groups tab (docs/internal/plans/multi-group-desktop.md).
	// Off by default. Turning it off hides the tab and keeps every group: the
	// active one stays active and the parked ones stay in the keystore.
	MultiGroup bool `json:"multi_group"`

	// HideSpaceBanners hides the out-of-space banners: the store being nearly
	// full and history entries removed early to make room. Those are advice
	// and nothing failed. A refused upload or save is still shown, as a
	// popup. Off by default.
	HideSpaceBanners bool `json:"hide_space_banners,omitempty"`

	// Language is the app's language, a tag that names a catalog in
	// internal/i18n. Empty until the user picks one; what that means is
	// i18n.Catalogs.Resolve's to say.
	Language string `json:"language,omitempty"`

	// SetupDone records that the first-run setup in the UI was finished. Until
	// it is, an unpaired install opens the setup wizard over the app.
	SetupDone bool `json:"setup_done"`

	// FilterSalt is the install-wide salt exact-match filters are hashed
	// with, base64. Created the first time one is saved.
	FilterSalt string `json:"filter_salt,omitempty"`
}

// SensitiveDetection is whether OS markers are honoured.
func (s Settings) SensitiveDetection() bool {
	return s.DetectSensitive == nil || *s.DetectSensitive
}

// EnabledDetectors resolves the detectors that are on.
func (s Settings) EnabledDetectors() []string {
	if s.Detectors == nil {
		return sensitive.DefaultDetectors()
	}
	return append([]string(nil), *s.Detectors...)
}

// SensitiveConfig is what a sensitive.Classifier is built from.
func (s Settings) SensitiveConfig() (sensitive.Config, error) {
	cfg := sensitive.Config{
		DetectOS:  s.SensitiveDetection(),
		Detectors: s.EnabledDetectors(),
		Filters:   s.Filters,
	}
	if s.FilterSalt != "" {
		salt, err := sensitive.DecodeSalt(s.FilterSalt)
		if err != nil {
			return sensitive.Config{}, fmt.Errorf("config: %w", err)
		}
		cfg.Salt = salt
	}
	return cfg, nil
}

// Clone returns a copy that shares no slices with s, so a caller can change
// one without the other seeing it.
func (s Settings) Clone() Settings {
	if s.Detectors != nil {
		d := append([]string(nil), *s.Detectors...)
		s.Detectors = &d
	}
	s.Filters = append([]sensitive.Filter(nil), s.Filters...)
	if s.DetectSensitive != nil {
		v := *s.DetectSensitive
		s.DetectSensitive = &v
	}
	return s
}

// DefaultAutoMaxBytes is the automatic transfer limit when the settings file
// names none: big enough for any screenshot or document a clipboard usually
// carries, small enough that a video copied by accident does not travel on
// its own.
const DefaultAutoMaxBytes int64 = 25 << 20

// MaxAutoLimitBytes bounds what the limits may be set to. Nothing larger can
// travel at all: it is far above any relay's per-entry cap.
const MaxAutoLimitBytes int64 = 1 << 40

// AutoUploadLimit is the effective auto-upload limit; zero is no limit.
func (s Settings) AutoUploadLimit() int64 { return autoLimit(s.AutoUploadMaxBytes) }

// AutoDownloadLimit is the effective auto-download limit; zero is no limit.
func (s Settings) AutoDownloadLimit() int64 { return autoLimit(s.AutoDownloadMaxBytes) }

func autoLimit(v *int64) int64 {
	if v == nil {
		return DefaultAutoMaxBytes
	}
	return *v
}

// Update channels.
const (
	ChannelStable  = "stable"
	ChannelBeta    = "beta"
	ChannelNightly = "nightly"
)

// Channel resolves the update channel, an empty one being Stable.
func (s Settings) Channel() string {
	if s.UpdateChannel == "" {
		return ChannelStable
	}
	return s.UpdateChannel
}

// ErrNotFound reports that no settings file exists yet, which is the state of
// a fresh install rather than a failure.
var ErrNotFound = errors.New("config: no settings file")

// Path returns the settings file's location. An empty dir resolves the
// per-user default.
func Path(dir string) (string, error) {
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("config: locate the user configuration directory: %w", err)
		}
		dir = filepath.Join(base, DefaultDir)
	}
	return filepath.Join(dir, FileName), nil
}

// Load reads the settings file. A missing file is ErrNotFound; the caller
// starts from Settings{} rather than refusing to run.
func Load(dir string) (Settings, error) {
	path, err := Path(dir)
	if err != nil {
		return Settings{}, err
	}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Settings{}, ErrNotFound
	case err != nil:
		return Settings{}, fmt.Errorf("config: read %s: %w", path, err)
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if err := s.Validate(); err != nil {
		return Settings{}, fmt.Errorf("config: %s: %w", path, err)
	}
	return s, nil
}

// Save writes the settings file, creating its directory. The write goes
// through a temporary file in the same directory so a crash cannot leave half
// a settings file behind.
func Save(dir string, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	path, err := Path(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("config: create %s: %w", filepath.Dir(path), err)
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode settings: %w", err)
	}
	b = append(b, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), FileName+".*")
	if err != nil {
		return fmt.Errorf("config: create a temporary file next to %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()
	if _, err := tmp.Write(b); err != nil {
		return fmt.Errorf("config: write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("config: sync %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("config: replace %s: %w", path, err)
	}
	return nil
}

// Validate rejects a settings file a human edited into something unusable.
func (s Settings) Validate() error {
	if s.Port < 0 || s.Port > 65535 {
		return fmt.Errorf("config: port %d is outside 0-65535", s.Port)
	}
	if s.Port > 0 && s.Port < 1024 {
		// A privileged port would need the service to run as root, which a
		// per-user clipboard agent never should.
		return fmt.Errorf("config: port %d is privileged; use 1024-65535", s.Port)
	}
	switch s.UpdateChannel {
	case "", ChannelStable, ChannelBeta, ChannelNightly:
	default:
		return fmt.Errorf("config: update channel %q is not stable, beta or nightly", s.UpdateChannel)
	}
	for _, lim := range []struct {
		name string
		v    *int64
	}{{"auto_upload_max_bytes", s.AutoUploadMaxBytes}, {"auto_download_max_bytes", s.AutoDownloadMaxBytes}} {
		if lim.v != nil && (*lim.v < 0 || *lim.v > MaxAutoLimitBytes) {
			return fmt.Errorf("config: %s must be between 0 (no limit) and %d, got %d", lim.name, MaxAutoLimitBytes, *lim.v)
		}
	}
	if s.NightlyCommit != "" && !IsFullSHA(s.NightlyCommit) {
		return fmt.Errorf("config: nightly commit %q is not a full 40-character commit hash", s.NightlyCommit)
	}
	if err := sensitive.ValidateList(s.Filters); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	// Built from the settings, the classifier is what checks that exact
	// filters have a salt to be compared with.
	cfg, err := s.SensitiveConfig()
	if err != nil {
		return err
	}
	if _, err := sensitive.New(cfg); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	return nil
}

// IsFullSHA reports whether s is a full, lowercase, 40-character commit hash.
func IsFullSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ListenPort resolves the port to bind.
func (s Settings) ListenPort() int {
	if s.Port == 0 {
		return DefaultPort
	}
	return s.Port
}
