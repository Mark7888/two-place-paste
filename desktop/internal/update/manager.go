package update

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Mark7888/two-place-paste/desktop/internal/buildinfo"
	"github.com/Mark7888/two-place-paste/desktop/internal/config"
	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
	"github.com/Mark7888/two-place-paste/desktop/internal/localui"
)

// stateFile keeps what the manager must remember across restarts: when it
// last checked, and which build the last update replaced. It lives next to
// the settings file but is the manager's alone, so the two never race.
const stateFile = "update-state.json"

// httpTimeout bounds one API request or manifest read. A download has no
// overall deadline, only a stall guard (stallTimeout), so a slow line can
// finish one; installTimeout bounds putting a downloaded build in place.
const (
	httpTimeout    = 30 * time.Second
	installTimeout = 15 * time.Minute
)

// progressInterval is the least time between two progress reports to the UI:
// every report makes it read the update state again.
var progressInterval = 250 * time.Millisecond

// quitDelay is how long the old process keeps running after a relaunch, so
// the HTTP response that asked for the install reaches the page first. A
// variable only so tests need not wait for it.
var quitDelay = time.Second

// Applier replaces the running build. Each platform has its own
// (apply_windows.go, apply_darwin.go); everywhere else nothing can be applied.
type Applier interface {
	// Ready returns nil if this installation can replace itself, or an error
	// saying why not, in words for a person.
	Ready() error
	// Install swaps the verified download at path in for the running build.
	Install(ctx context.Context, path string) error
	// HasPrevious reports whether Rollback has something to restore.
	HasPrevious() bool
	// Rollback restores the build the last Install replaced.
	Rollback(ctx context.Context) error
	// Relaunch starts the installed build with args, which tell it the PID
	// to wait for before it binds the localhost port and whether to open the
	// app once it is up (relaunchArgs).
	Relaunch(args []string) error
}

// Options configures a Manager.
type Options struct {
	// ConfigDir holds update-state.json. Empty means the per-user default.
	ConfigDir string

	// CacheDir holds downloads. Empty means <user cache>/TwoPlacePaste/update.
	CacheDir string

	// Applier swaps a download in. Empty means this platform's own.
	Applier Applier

	// Quit stops this process after a relaunch. Required to install.
	Quit func()

	// OnChange is called whenever the state the UI shows changes.
	OnChange func()

	// Current is the running build. Empty means buildinfo's.
	Current localui.BuildView

	// AllowLocal lets a build from a checkout install updates, which it
	// otherwise refuses: a developer's binary is not swapped out from under
	// them (TPP_DESKTOP_UPDATE_ALLOW_LOCAL=1).
	AllowLocal bool

	// Secrets keeps the Nightly channel's GitHub token. Nil means no token
	// can be stored (one in the environment still works).
	Secrets Secrets

	// LookupEnv reads the environment; tests replace it. Nil is os.LookupEnv.
	LookupEnv func(string) (string, bool)

	// Idle reports whether restarting the service now would interrupt
	// nobody: the screen is locked, or nothing has synced for a while. An
	// automatic update waits for it; one a person asked for does not.
	Idle func() bool

	// The schedule: how long a check stays fresh, how long after start the
	// first one waits, and how often a waiting auto-update re-asks Idle.
	// Zero means the Default* constants.
	CheckInterval time.Duration
	StartDelay    time.Duration
	IdleRetry     time.Duration

	// While a Nightly commit is still building, how often to look again and
	// for how long at most. Zero means DefaultBuildPoll and
	// DefaultBuildPollLimit.
	BuildPoll      time.Duration
	BuildPollLimit time.Duration

	// Tests replace the endpoints, the key, the HTTP client, the clock, and
	// the file this platform installs.
	Asset       string
	ReleaseBase string
	APIBase     string
	Key         ed25519.PublicKey
	Client      *http.Client
	Now         func() time.Time
	Logger      *slog.Logger
}

// Manager is the updater: the localhost UI's update API, and the thing the
// schedule asks to check and install.
type Manager struct {
	opts    Options
	release releaseSource
	asset   string

	mu          sync.Mutex
	prefs       config.Settings
	state       string
	message     i18n.Text
	avail       *candidate
	lastChecked time.Time
	previous    *localui.BuildView
	busy        bool

	// failedRun is the run behind a failed Nightly build, shown with the
	// error; buildingSince is when the offered commit was first seen still
	// building, which bounds how long the schedule polls it.
	failedRun     string
	buildingSince time.Time

	// The download in progress: bytes so far, bytes in all (0 when not
	// known), and when the UI was last told.
	progressDone  int64
	progressTotal int64
	progressAt    time.Time

	// trigger wakes Run's loop; nil until Run starts.
	trigger func()

	// token is what is known about the Nightly token, never the token.
	token tokenState

	// notReady is the applier's last answer to Ready. Asking it means creating
	// a file in the install folder, so the status the UI polls reads this, and
	// only an install asks again.
	notReady error
}

// candidate is an offered build and how to fetch it.
type candidate struct {
	view localui.UpdateCandidate
	// fetch downloads the build into dir and verifies it, returning the path
	// of the file to install. It reports progress as bytes arrive.
	fetch func(ctx context.Context, dir string, progress progressFunc) (string, error)
}

// persisted is the shape of update-state.json.
type persisted struct {
	LastChecked time.Time          `json:"last_checked"`
	Previous    *localui.BuildView `json:"previous,omitempty"`

	// The stored token's expiry, as GitHub last stated it: a date, or
	// TokenNoExpiry for a token made without one. Neither is secret.
	TokenExpiresAt *time.Time `json:"token_expires_at,omitempty"`
	TokenNoExpiry  bool       `json:"token_no_expiry,omitempty"`
}

// New builds a Manager. It does no I/O beyond reading its state file.
func New(opts Options) (*Manager, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if opts.Client == nil {
		opts.Client = &http.Client{Timeout: httpTimeout}
	}
	if opts.CheckInterval <= 0 {
		opts.CheckInterval = DefaultCheckInterval
	}
	if opts.StartDelay <= 0 {
		opts.StartDelay = DefaultStartDelay
	}
	if opts.IdleRetry <= 0 {
		opts.IdleRetry = DefaultIdleRetry
	}
	if opts.BuildPoll <= 0 {
		opts.BuildPoll = DefaultBuildPoll
	}
	if opts.BuildPollLimit <= 0 {
		opts.BuildPollLimit = DefaultBuildPollLimit
	}
	if opts.ReleaseBase == "" {
		opts.ReleaseBase = DefaultReleaseBase
	}
	if opts.APIBase == "" {
		opts.APIBase = DefaultAPIBase
	}
	if opts.LookupEnv == nil {
		opts.LookupEnv = os.LookupEnv
	}
	if opts.Key == nil {
		key, err := SigningKey()
		if err != nil {
			return nil, err
		}
		opts.Key = key
	}
	if opts.Current == (localui.BuildView{}) {
		opts.Current = localui.BuildView{
			Version: buildinfo.Version,
			Channel: buildinfo.Channel,
			Commit:  buildinfo.Commit,
			Stamp:   buildinfo.StampValue(),
		}
	}
	if opts.CacheDir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("update: locate the user cache directory: %w", err)
		}
		opts.CacheDir = filepath.Join(base, config.DefaultDir, "update")
	}
	if opts.Applier == nil {
		opts.Applier = platformApplier()
	}

	m := &Manager{
		opts:    opts,
		release: releaseSource{client: opts.Client, base: opts.ReleaseBase, key: opts.Key},
		state:   localui.UpdateStateIdle,
	}
	m.asset = opts.Asset
	if m.asset == "" {
		m.asset, _ = AssetName()
	}
	m.load()
	m.loadTokenState()
	m.notReady = opts.Applier.Ready()
	return m, nil
}

// SetPreferences gives the manager the user's update settings. The service
// owns the settings file and calls this after loading it and after every save.
func (m *Manager) SetPreferences(s config.Settings) {
	m.mu.Lock()
	changed := s.Channel() != m.prefs.Channel() || s.NightlyCommit != m.prefs.NightlyCommit
	m.prefs = s
	if changed && !m.busy {
		// What was on offer belonged to the old channel.
		m.avail = nil
		m.state = localui.UpdateStateIdle
		m.message = i18n.Text{}
		m.failedRun = ""
		m.buildingSince = time.Time{}
	}
	m.mu.Unlock()
	if changed {
		m.changed()
	}
}

// Status implements the UI's update API.
func (m *Manager) Status(context.Context) localui.UpdateView {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.viewLocked()
}

func (m *Manager) viewLocked() localui.UpdateView {
	v := localui.UpdateView{
		Current:       m.opts.Current,
		Channel:       m.prefs.Channel(),
		AutoUpdate:    m.prefs.AutoUpdate,
		NightlyCommit: m.prefs.NightlyCommit,
		State:         m.state,
		Message:       m.message,
		FailedRun:     m.failedRun,
		Progress:      m.progressLocked(),
		Previous:      m.previous,
		Token:         m.token.view(),
	}
	if m.avail != nil {
		c := m.avail.view
		v.Available = &c
	}
	if !m.lastChecked.IsZero() {
		t := m.lastChecked
		v.LastChecked = &t
	}
	if err := m.readyLocked(); err != nil {
		v.CannotInstall = i18n.TextOf(err)
	} else {
		v.CanInstall = true
	}
	return v
}

// errNoBuilds is a platform CI builds nothing for.
var errNoBuilds = i18n.Errorf(i18n.T("errors.update.noBuilds"), "no builds are published for this platform")

// readyLocked says why this installation cannot replace itself, if it cannot.
func (m *Manager) readyLocked() error {
	if m.opts.Current.Channel == buildinfo.LocalChannel && !m.opts.AllowLocal {
		return i18n.Errorf(i18n.T("errors.update.development"), "a development build never replaces itself")
	}
	if m.asset == "" {
		return errNoBuilds
	}
	if m.notReady != nil {
		return fmt.Errorf("%w", m.notReady)
	}
	return nil
}

// Check asks the channel for its newest build.
func (m *Manager) Check(ctx context.Context) (localui.UpdateView, error) {
	return m.check(ctx, false)
}

// check is Check. A quiet one is the schedule looking again at a commit that
// is still building: the page keeps showing "still building" rather than
// flashing "checking" every time, and a failure that may pass by itself (the
// network, GitHub's rate limit) leaves things as they were for the next try.
func (m *Manager) check(ctx context.Context, quiet bool) (localui.UpdateView, error) {
	m.mu.Lock()
	if m.busy {
		m.mu.Unlock()
		return localui.UpdateView{}, localui.Fail(http.StatusConflict, nil, i18n.T("errors.update.busy"))
	}
	m.busy = true
	if !quiet {
		m.state = localui.UpdateStateChecking
		m.message = i18n.Text{}
		m.failedRun = ""
	}
	prefs := m.prefs
	m.mu.Unlock()
	if !quiet {
		m.changed()
	}

	// A check is rare enough to re-ask the applier too, so a folder that was
	// made writable shows up without a restart.
	notReady := m.opts.Applier.Ready()
	cand, err := m.find(ctx, prefs)

	m.mu.Lock()
	m.busy = false
	m.notReady = notReady
	m.lastChecked = m.opts.Now()
	if quiet && err != nil && isTransient(err) {
		m.saveLocked()
		v := m.viewLocked()
		m.mu.Unlock()
		m.opts.Logger.Warn("could not look at the build again; will retry", "error", err)
		return v, err
	}
	m.failedRun = ""
	var failed *buildFailedError
	switch {
	case errors.Is(err, ErrNoRelease):
		m.avail = nil
		m.state = localui.UpdateStateUpToDate
		m.message = i18n.T("updates.state.nothingPublished").With("channel", prefs.Channel())
		err = nil
	case err != nil:
		m.state = localui.UpdateStateError
		m.message = i18n.TextOf(err)
		if errors.As(err, &failed) {
			m.avail = nil
			m.failedRun = failed.run
		}
	case cand == nil:
		m.avail = nil
		m.state = localui.UpdateStateUpToDate
	default:
		m.avail = cand
		m.state = localui.UpdateStateAvailable
		if cand.view.Building {
			m.state = localui.UpdateStateBuilding
		}
	}
	building := m.state == localui.UpdateStateBuilding
	switch {
	case !building:
		m.buildingSince = time.Time{}
	case m.buildingSince.IsZero():
		m.buildingSince = m.opts.Now()
	}
	m.saveLocked()
	v := m.viewLocked()
	trigger := m.trigger
	m.mu.Unlock()
	m.changed()
	// A build still running is polled by the schedule; a check from the page
	// wakes it so it starts.
	if building && !quiet && trigger != nil {
		trigger()
	}

	if err != nil {
		m.opts.Logger.Warn("update check failed", "channel", prefs.Channel(), "error", err)
		return v, localui.Fail(http.StatusBadGateway, err, i18n.T("errors.update.check").With("reason", i18n.TextOf(err)))
	}
	if cand != nil && !cand.view.Building {
		m.opts.Logger.Info("update available", "channel", prefs.Channel(),
			"version", cand.view.Version, "older", cand.view.Older)
	}
	return v, nil
}

// find returns the build the channel offers, or nil when that is the running
// one.
func (m *Manager) find(ctx context.Context, prefs config.Settings) (*candidate, error) {
	if m.asset == "" {
		return nil, errNoBuilds
	}
	switch ch := prefs.Channel(); ch {
	case config.ChannelStable, config.ChannelBeta:
		return m.findRelease(ctx, ch)
	case config.ChannelNightly:
		return m.findNightly(ctx, prefs.NightlyCommit)
	default:
		return nil, fmt.Errorf("unknown update channel %q", ch)
	}
}

func (m *Manager) findRelease(ctx context.Context, channel string) (*candidate, error) {
	man, dir, err := m.release.latest(ctx, channel)
	if err != nil {
		return nil, err
	}
	file, ok := man.File(m.asset)
	if !ok {
		return nil, i18n.Errorf(i18n.T("errors.update.missingFile").With("version", man.Version).With("file", m.asset),
			"the %s build %s has no %s", channel, man.Version, m.asset)
	}
	cur := m.opts.Current
	older := man.Stamp < cur.Stamp
	switch {
	case man.Stamp == cur.Stamp:
		return nil, nil
	case older && channel == cur.Channel:
		// The channel's newest is behind this build: a re-run of an older
		// commit. Nothing to do.
		return nil, nil
	}
	url := dir + "/" + file.Name
	return &candidate{
		view: localui.UpdateCandidate{
			BuildView: localui.BuildView{
				Version: man.Version, Channel: man.Channel, Commit: man.Commit, Stamp: man.Stamp,
			},
			Older:  older,
			Signed: true,
		},
		fetch: func(ctx context.Context, dir string, progress progressFunc) (string, error) {
			return download(ctx, m.downloadClient(), url, dir, file, progress)
		},
	}, nil
}

// downloadClient is the HTTP client without the per-request timeout, which
// would bound the whole body: a download is bounded by its stall guard
// instead (stallTimeout).
func (m *Manager) downloadClient() *http.Client {
	c := *m.opts.Client
	c.Timeout = 0
	return &c
}

// progressLocked is the download's progress for the UI, or nil when nothing
// is downloading or nothing has arrived yet.
func (m *Manager) progressLocked() *localui.DownloadProgress {
	if m.state != localui.UpdateStateDownloading || m.progressDone == 0 {
		return nil
	}
	return &localui.DownloadProgress{Done: m.progressDone, Total: m.progressTotal}
}

// reportProgress records a download's progress for the UI, telling it at
// most every progressInterval, and always at the end.
func (m *Manager) reportProgress(done, total int64) {
	now := time.Now()
	m.mu.Lock()
	m.progressDone, m.progressTotal = done, total
	due := now.Sub(m.progressAt) >= progressInterval || (total > 0 && done >= total)
	if due {
		m.progressAt = now
	}
	m.mu.Unlock()
	if due {
		m.changed()
	}
}

// Install downloads, verifies and installs the offered build, then restarts
// into it. It is the UI's install: a person asked for it, so the new build
// opens the app when it is up.
func (m *Manager) Install(ctx context.Context, req localui.InstallRequest) (localui.UpdateView, error) {
	return m.installBuild(ctx, req, ShowUpdated)
}

// installBuild is Install, with show passed on to the relaunched build: what
// it opens the app to say, or "" to start quietly into the tray.
func (m *Manager) installBuild(ctx context.Context, req localui.InstallRequest, show string) (localui.UpdateView, error) {
	m.mu.Lock()
	cand, err := m.beginInstallLocked(req)
	if err != nil {
		m.mu.Unlock()
		return localui.UpdateView{}, err
	}
	m.state = localui.UpdateStateDownloading
	m.message = i18n.Text{}
	m.progressDone, m.progressTotal, m.progressAt = 0, 0, time.Time{}
	m.mu.Unlock()
	m.changed()

	if err := m.install(ctx, cand, show); err != nil {
		m.mu.Lock()
		m.busy = false
		m.state = localui.UpdateStateError
		m.message = i18n.TextOf(err)
		v := m.viewLocked()
		m.mu.Unlock()
		m.changed()
		m.opts.Logger.Error("update failed", "version", cand.view.Version, "error", err)
		return v, localui.Fail(http.StatusInternalServerError, err, i18n.T("errors.update.install").With("reason", i18n.TextOf(err)))
	}

	m.mu.Lock()
	v := m.viewLocked()
	m.mu.Unlock()
	return v, nil
}

func (m *Manager) beginInstallLocked(req localui.InstallRequest) (*candidate, error) {
	switch {
	case m.busy:
		return nil, localui.Fail(http.StatusConflict, nil, i18n.T("errors.update.busy"))
	case m.avail == nil:
		return nil, localui.Fail(http.StatusConflict, nil, i18n.T("errors.update.none"))
	case m.avail.view.Building:
		return nil, localui.Fail(http.StatusConflict, nil, i18n.T("errors.update.stillBuilding"))
	case m.avail.view.Older && !req.AllowOlder:
		return nil, localui.Fail(http.StatusConflict, nil,
			i18n.T("errors.update.older").With("version", m.avail.view.Version))
	case m.avail.view.NeedsConfirmation && !req.Confirm:
		return nil, localui.Fail(http.StatusConflict, nil, i18n.T("errors.update.unsigned"))
	case m.opts.Quit == nil:
		return nil, localui.Fail(http.StatusNotImplemented, nil, i18n.T("errors.update.cannotRestart"))
	}
	// Asked afresh: the folder may have changed since the last answer.
	m.notReady = m.opts.Applier.Ready()
	if err := m.readyLocked(); err != nil {
		return nil, localui.Fail(http.StatusConflict, err, i18n.TextOf(err))
	}
	m.busy = true
	return m.avail, nil
}

func (m *Manager) install(ctx context.Context, cand *candidate, show string) error {
	// The download outlives the request that asked for it, and has no
	// deadline of its own beyond the stall guard.
	ctx = context.WithoutCancel(ctx)
	path, err := cand.fetch(ctx, m.opts.CacheDir, m.reportProgress)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(path) }()

	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()
	m.setState(localui.UpdateStateInstalling)
	if err := m.opts.Applier.Install(ctx, path); err != nil {
		return fmt.Errorf("install %s: %w", cand.view.Version, err)
	}
	m.opts.Logger.Info("update installed", "from", m.opts.Current.Version, "to", cand.view.Version)

	m.mu.Lock()
	prev := m.opts.Current
	m.previous = &prev
	m.saveLocked()
	m.mu.Unlock()

	return m.restart(show)
}

// Rollback restores the build the last update replaced, and restarts into it.
func (m *Manager) Rollback(ctx context.Context) (localui.UpdateView, error) {
	m.mu.Lock()
	switch {
	case m.busy:
		m.mu.Unlock()
		return localui.UpdateView{}, localui.Fail(http.StatusConflict, nil, i18n.T("errors.update.busy"))
	case !m.opts.Applier.HasPrevious():
		m.mu.Unlock()
		return localui.UpdateView{}, localui.Fail(http.StatusConflict, nil, i18n.T("errors.update.noPrevious"))
	case m.opts.Quit == nil:
		m.mu.Unlock()
		return localui.UpdateView{}, localui.Fail(http.StatusNotImplemented, nil, i18n.T("errors.update.cannotRestart"))
	}
	m.busy = true
	m.state = localui.UpdateStateInstalling
	m.mu.Unlock()
	m.changed()

	err := m.opts.Applier.Rollback(ctx)
	if err == nil {
		m.mu.Lock()
		m.previous = nil
		m.saveLocked()
		m.mu.Unlock()
		m.opts.Logger.Info("rolled back to the previous build")
		err = m.restart(ShowRolledBack)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.busy = false
		m.state = localui.UpdateStateError
		m.message = i18n.TextOf(err)
		return m.viewLocked(), localui.Fail(http.StatusInternalServerError, err, i18n.T("errors.update.rollback").With("reason", i18n.TextOf(err)))
	}
	return m.viewLocked(), nil
}

// restart starts the installed build and stops this one shortly after, so
// the response that asked for it still reaches the page. show is what the new
// build opens the app to say, or "" for nothing.
func (m *Manager) restart(show string) error {
	if err := m.opts.Applier.Relaunch(relaunchArgs(os.Getpid(), show)); err != nil {
		return i18n.Errorf(i18n.T("errors.update.notStarted"), "start the new build: %w", err)
	}
	m.setState(localui.UpdateStateRestarting)
	go func() {
		time.Sleep(quitDelay)
		m.opts.Quit()
	}()
	return nil
}

func (m *Manager) setState(state string) {
	m.mu.Lock()
	m.state = state
	m.mu.Unlock()
	m.changed()
}

func (m *Manager) changed() {
	if m.opts.OnChange != nil {
		m.opts.OnChange()
	}
}

func (m *Manager) statePath() (string, error) {
	settings, err := config.Path(m.opts.ConfigDir)
	if err != nil {
		return "", fmt.Errorf("update: locate the state file: %w", err)
	}
	return filepath.Join(filepath.Dir(settings), stateFile), nil
}

// load reads update-state.json. A missing or unreadable file is a fresh start.
func (m *Manager) load() {
	path, err := m.statePath()
	if err != nil {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var p persisted
	if err := json.Unmarshal(b, &p); err != nil {
		m.opts.Logger.Warn("ignoring an unreadable update state file", "path", path, "error", err)
		return
	}
	m.lastChecked = p.LastChecked
	if p.Previous != nil && m.opts.Applier.HasPrevious() {
		m.previous = p.Previous
	}
	// Read before loadTokenState, which keeps it if the stored token is the
	// one in use.
	switch {
	case p.TokenExpiresAt != nil:
		m.token.checked, m.token.expires = true, p.TokenExpiresAt.UTC()
	case p.TokenNoExpiry:
		m.token.checked = true
	}
}

func (m *Manager) saveLocked() {
	path, err := m.statePath()
	if err != nil {
		m.opts.Logger.Warn("could not save the update state", "error", err)
		return
	}
	p := persisted{LastChecked: m.lastChecked, Previous: m.previous}
	if m.token.source == "keystore" && m.token.checked {
		if m.token.expires.IsZero() {
			p.TokenNoExpiry = true
		} else {
			e := m.token.expires
			p.TokenExpiresAt = &e
		}
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	err = os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = os.WriteFile(path, append(b, '\n'), 0o600)
	}
	if err != nil {
		m.opts.Logger.Warn("could not save the update state", "path", path, "error", err)
	}
}
