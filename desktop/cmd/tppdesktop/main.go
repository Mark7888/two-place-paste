// Command tppdesktop is the TwoPlacePaste desktop service: a tray icon, a
// localhost web UI, and a clipboard, wired to the client core in
// pkg/tppclient (SPEC §7.2).
//
// It holds no crypto and speaks no protocol of its own. What it decides is
// which way a sync goes and what the user is shown; everything else is the
// client core's.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Mark7888/two-place-paste/desktop/internal/applink"
	"github.com/Mark7888/two-place-paste/desktop/internal/autostart"
	"github.com/Mark7888/two-place-paste/desktop/internal/buildinfo"
	"github.com/Mark7888/two-place-paste/desktop/internal/clipboard"
	"github.com/Mark7888/two-place-paste/desktop/internal/config"
	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
	"github.com/Mark7888/two-place-paste/desktop/internal/localui"
	"github.com/Mark7888/two-place-paste/desktop/internal/oslocale"
	"github.com/Mark7888/two-place-paste/desktop/internal/power"
	"github.com/Mark7888/two-place-paste/desktop/internal/service"
	"github.com/Mark7888/two-place-paste/desktop/internal/tray"
	"github.com/Mark7888/two-place-paste/desktop/internal/update"
	"github.com/Mark7888/two-place-paste/pkg/tppclient"
	"github.com/Mark7888/two-place-paste/pkg/tppclient/keystore"
)

// Environment overrides. Deliberately few: the settings the user changes live
// in the settings file and the UI, and these are for a developer running from
// a checkout.
const (
	envConfigDir = "TPP_DESKTOP_CONFIG_DIR"
	envUIDev     = "TPP_DESKTOP_UI_DEV"
	envLogLevel  = "TPP_DESKTOP_LOG"

	// envUpdateAllowLocal lets a build from a checkout install updates, to
	// test the updater itself. Off, a local build never replaces itself.
	envUpdateAllowLocal = "TPP_DESKTOP_UPDATE_ALLOW_LOCAL"
)

// shutdownTimeout bounds closing the client core once the tray has gone. A
// process that cannot finish shutting down must still exit: on macOS it would
// otherwise linger with its icon in the menu bar and nothing answering it, and
// after an update the new build's icon would sit beside the frozen one.
const shutdownTimeout = 5 * time.Second

// idleAfter is how long after the last sync an automatic update may restart
// the service, when the screen is not locked.
const idleAfter = 10 * time.Minute

// launchLinkGrace is how long a first launch waits for the link that may have
// caused it before it opens the plain UI. Long enough for the event loop to
// start, short enough not to look like nothing happened.
const launchLinkGrace = time.Second

// main exists only to turn start's exit code into a process exit.
//
// The split is not ceremony: os.Exit does not run deferred functions, so an
// os.Exit inside the body would skip closing the log — on precisely the path
// where the service failed to start and the log is the only account of why.
func main() {
	os.Exit(start())
}

// start runs the service and reports the process's exit code, with every
// deferred cleanup guaranteed to have run by the time it returns.
func start() int {
	logger, closeLog := newLogger(os.Getenv(envConfigDir))
	defer closeLog()
	slog.SetDefault(logger)
	logger.Info("starting", "version", buildinfo.Version, "channel", buildinfo.Channel, "commit", buildinfo.Commit)

	if err := run(logger); err != nil {
		logger.Error("the service stopped", "error", err)
		return 1
	}
	return 0
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// An update relaunches the new build while the old one still holds the
	// localhost port (internal/update). Binding before it has gone would land
	// this process in the "port in use" failure, so it waits first.
	//
	// A process the system started for a tpp:// link reads no flags at all
	// (applink.FromArgs).
	args := os.Args[1:]
	linkCode, linked := applink.FromArgs(args)
	if linked {
		args = nil
	}
	waitPID := update.ParseWaitPID(args)
	if pid := waitPID; pid > 0 {
		logger.Info("waiting for the build this one replaces to exit", "pid", pid)
		if !update.WaitForExit(pid, update.WaitPIDTimeout) {
			logger.Warn("the previous build is still running; starting anyway", "pid", pid)
		}
	}

	configDir := os.Getenv(envConfigDir)
	settings, err := config.Load(configDir)
	if err != nil && !errors.Is(err, config.ErrNotFound) {
		//nolint:wrapcheck // config.Load already names the file and the operation.
		// A settings file that exists and cannot be parsed is not something to
		// paper over with defaults: the user wrote it, most likely to override
		// the port, and silently ignoring it would leave them puzzled.
		return err
	}
	if settings.DeviceName == "" {
		settings.DeviceName = defaultDeviceName()
	}
	// A Beta build someone installed has not been told a channel yet; left at
	// the Stable default, its updater would offer the older release instead of
	// the next Beta build, and auto-update would never move it on. It follows
	// the channel it came from until the user picks one.
	if settings.UpdateChannel == "" && buildinfo.Channel == config.ChannelBeta {
		settings.UpdateChannel = config.ChannelBeta
	}
	settingsPath, err := config.Path(configDir)
	if err != nil {
		return fmt.Errorf("locate the settings file: %w", err)
	}

	// Only one copy runs. Starting the app again while it is running is how
	// people look for it, so this copy asks the running one to open the app
	// in the browser, as its tray would, and leaves. A link's code goes along
	// with the request. Not after an update: the
	// copy still running then is the one this build replaces.
	keyPath := filepath.Join(filepath.Dir(settingsPath), localui.InstanceKeyFile)
	if waitPID == 0 {
		if err := localui.ShowRunning(ctx, keyPath, settings.ListenPort(), linkCode); err == nil {
			logger.Info("TwoPlacePaste is already running; asked it to open the app")
			return nil
		}
	}

	store, err := keystore.Open(keystore.Options{Service: keystore.DefaultService})
	if err != nil {
		return fmt.Errorf("open the key store: %w", err)
	}
	logger.Info("key store opened", "backend", string(store.Backend()))

	// A translation that cannot be read is left out, not a reason to stop.
	catalogs, err := i18n.Load()
	if err != nil {
		logger.Warn("some languages are unavailable", "error", err)
	}

	// The tray exists before the service, which tells it what to show from
	// its first connection on; it is shown last, on the main goroutine.
	tr := tray.New(logger, catalogs)

	// The updater exists before the service: the service hands it every
	// settings change, and it tells the service's UI streams when its own
	// state changes. svc is filled in below; nothing calls back before then.
	var svc *service.Service
	updater, err := update.New(update.Options{
		ConfigDir:  configDir,
		Secrets:    store,
		Quit:       stop,
		AllowLocal: os.Getenv(envUpdateAllowLocal) == "1",
		Logger:     logger,
		OnChange: func() {
			if svc != nil {
				svc.NotifyUpdate()
			}
		},
		Idle: func() bool {
			return power.ScreenLocked() || time.Since(svc.LastSync()) > idleAfter
		},
	})
	if err != nil {
		return fmt.Errorf("build the updater: %w", err)
	}
	updater.SetPreferences(settings)

	svc, err = service.New(service.Options{
		Clipboard:       clipboard.New(),
		Autostart:       autostart.New(),
		Settings:        settings,
		Catalogs:        catalogs,
		OSLanguages:     oslocale.Preferred(),
		ConfigDir:       configDir,
		ListenPort:      settings.ListenPort(),
		KeystoreBackend: string(store.Backend()),
		WatchPaused:     power.ScreenLocked,
		Updates:         updater,
		OnActivity: func(a service.Activity) {
			tr.SetLanguage(a.Language)
			tr.SetGroupName(a.GroupName)
			tr.SetPause(tray.PauseState{Paused: a.Paused, Until: a.PausedUntil, Available: a.AutoSync})
			tr.SetStatus(trayStatus(a))
		},
		Logger: logger,
	})
	if err != nil {
		return fmt.Errorf("build the service: %w", err)
	}

	client, err := tppclient.New(tppclient.Options{
		DeviceName: settings.DeviceName,
		Keystore:   store,
		Logger:     logger,
		Handlers:   svc.ClientHandlers(),
	})
	if err != nil {
		return fmt.Errorf("build the client core: %w", err)
	}
	defer closeClient(logger, client, shutdownTimeout)
	svc.Attach(service.NewRelay(client))
	// The first activity comes with the first change, and the menu is worded
	// before that.
	tr.SetLanguage(svc.Activity().Language)

	instanceKey, err := localui.NewToken()
	if err != nil {
		return fmt.Errorf("generate the instance key: %w", err)
	}
	srv, listenErr := localui.Listen(ctx, localui.Options{
		API:         svc,
		Updates:     updater,
		Store:       svc,
		Catalogs:    catalogs,
		Port:        settings.ListenPort(),
		DevProxy:    os.Getenv(envUIDev),
		InstanceKey: instanceKey,
		OnShow: func(url string) {
			logger.Info("the app was started again; opening it")
			if err := openUI(ctx, url, logger); err != nil {
				logger.Warn("could not open the browser", "error", err)
			}
		},
		Logger: logger,
	})
	if listenErr != nil {
		// SPEC §7.2: never fail silently. The tray shows the failure and
		// offers the settings file, which is where the port is overridden.
		logger.Error("the localhost UI could not start",
			"error", listenErr, "port", settings.ListenPort(), "settings", settingsPath)
		tr.Run(ctx, tray.Options{
			Err:          fmt.Errorf("port %d: %w", settings.ListenPort(), listenErr),
			Problem:      startProblem(settings.ListenPort(), listenErr),
			SettingsPath: settingsPath,
			Quit:         stop,
		})
		return fmt.Errorf("start the localhost UI: %w", listenErr)
	}
	svc.SetListenPort(srv.Port())

	// Written now that this copy holds the port (localui.WriteInstanceKey).
	// Without it a second launch cannot reach this one, which costs only that.
	if removeKey, err := localui.WriteInstanceKey(keyPath, instanceKey); err != nil {
		logger.Warn("a second launch will not be able to open this one", "error", err)
	} else {
		defer removeKey()
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Only now that this copy is the one that stays, and on every start: an
	// update runs no installer that could do it (internal/applink). A build
	// from a checkout leaves the links to the installed app.
	if !buildinfo.Local() {
		if err := applink.Register(); err != nil {
			logger.Warn("tpp:// links will not open this app", "error", err)
		}
	}

	go func() {
		if err := srv.Serve(runCtx); err != nil {
			logger.Error("the localhost UI stopped", "error", err)
			cancel()
		}
	}()
	go svc.Run(runCtx)

	go updater.Run(runCtx)

	go power.WatchWake(runCtx, power.DefaultWakeCheck, func(slept time.Duration) {
		svc.Resumed(slept)
		updater.Woke()
	})

	// An update or rollback someone started from the UI relaunches this build
	// with --show-ui: the page they were on belonged to the old build and its
	// token, so they get a fresh one, which says what happened. An automatic
	// update passes nothing and starts quietly like any other launch.
	show := update.ParseShowUI(args)

	if client.InGroup() {
		if err := client.Connect(runCtx); err != nil {
			// A relay that is down is not a reason to refuse to start: the
			// client reconnects on its own, and the UI must be reachable
			// meanwhile to show why nothing is syncing.
			logger.Warn("could not connect to the relay yet", "error", err)
		}
	}
	// opened is closed once a link has opened the app, so that the launch
	// below does not open a second tab beside it.
	opened := make(chan struct{})
	var openedOnce sync.Once
	switch {
	case linked:
		logger.Info("started by a link; opening it")
		if err := openUI(runCtx, srv.URL()+applink.Fragment(linkCode), logger); err != nil {
			logger.Warn("could not open the browser", "error", err)
		}
	case show != "":
		logger.Info("opening the UI after an update", "reason", show)
		if err := openUI(runCtx, srv.URL()+"#"+show, logger); err != nil {
			logger.Warn("could not open the browser", "error", err)
		}
	case !client.InGroup():
		// Nothing works until this device is in a group, and the only place to
		// fix that is the UI — so this is the one ordinary launch that opens it. A
		// paired device starts quietly into the tray instead: it is a
		// background service, and a service that throws a browser tab at the
		// user on every login is one they turn off.
		logger.Info("this device is not in a group yet; opening the UI to pair or create one")
		go func() {
			// On macOS the link that started the app arrives only once the
			// tray runs, so whether there is one is not known yet.
			grace := time.NewTimer(launchLinkGrace)
			defer grace.Stop()
			select {
			case <-opened:
				return
			case <-runCtx.Done():
				return
			case <-grace.C:
			}
			if err := openUI(runCtx, srv.URL(), logger); err != nil {
				logger.Warn("could not open the browser", "error", err)
			}
		}()
	}

	// The tray owns the main goroutine: the macOS menu bar is only addressable
	// from the process's first thread.
	tr.Run(runCtx, tray.Options{
		URL:          srv.URL(),
		SettingsPath: settingsPath,
		SyncNow: func() {
			syncFromTray(runCtx, svc, tr, localui.DirectionAuto, logger)
		},
		SyncDirection: func(d tray.Direction) {
			dir := localui.DirectionUpload
			if d == tray.Download {
				dir = localui.DirectionDownload
			}
			syncFromTray(runCtx, svc, tr, dir, logger)
		},
		TogglePause: func() {
			svc.TogglePause(runCtx)
		},
		PushSensitive: func(planID string) {
			runTraySync(runCtx, svc, tr, localui.SyncRequest{Direction: localui.DirectionUpload, PlanID: planID}, logger)
		},
		// A check from the tray has nowhere to show its answer but the UI, so
		// an update it finds opens the updates section; finding nothing, or
		// failing, only logs.
		CheckUpdates: func() {
			v, err := updater.Check(runCtx)
			if err != nil || v.Available == nil {
				return
			}
			if err := openUI(runCtx, srv.URL()+"#updates", logger); err != nil {
				logger.Warn("could not open the browser", "error", err)
			}
		},
		OpenLink: func(link string) {
			openedOnce.Do(func() { close(opened) })
			// The link carries a pairing code, so it is not logged.
			logger.Info("a link was opened; opening the app")
			if err := openUI(runCtx, srv.URL()+applink.Fragment(applink.Code(link)), logger); err != nil {
				logger.Warn("could not open the browser", "error", err)
			}
		},
		Quit: cancel,
	})
	cancel()
	return nil
}

// closeClient closes the client core, giving up after timeout. Close waits
// for the client's goroutines, and the process should not wait on them
// forever: once run returns, main exits and takes whatever is left with it.
func closeClient(logger *slog.Logger, client *tppclient.Client, timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = client.Close()
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		logger.Warn("the client core did not close in time; exiting anyway", "timeout", timeout)
	}
}

// syncFromTray runs a sync the user started from the tray, and answers it
// there, since the tray has no screen of its own to answer on.
//
// A sync that cannot tell which side is newer asks (SPEC §6) with a
// notification carrying both directions. One that fails, or that had nothing
// to move, says so in a notification; one that moved something only flashes
// the transfer icon, which is answer enough for a click that did what it said.
func syncFromTray(ctx context.Context, svc *service.Service, tr *tray.Tray, d localui.Direction, logger *slog.Logger) {
	runTraySync(ctx, svc, tr, localui.SyncRequest{Direction: d}, logger)
}

// runTraySync runs one sync for the tray and answers it there.
//
// An upload of a protected entry asks "push anyway?" with a notification
// whose button confirms the plan the service issued. A confirmation that
// finds the clipboard changed meanwhile gets a new plan, and so asks again
// about what is actually there now.
func runTraySync(ctx context.Context, svc *service.Service, tr *tray.Tray, req localui.SyncRequest, logger *slog.Logger) {
	res, err := svc.Sync(ctx, req)
	var sensitive *localui.SensitiveError
	switch {
	case errors.Is(err, service.ErrDirectionUnknown):
		logger.Info("sync from the tray needs a direction; asking the user")
		tr.AskDirection()
		return
	case errors.As(err, &sensitive):
		// The reason stays out of the log: it may be a label the user wrote.
		logger.Info("upload from the tray is a protected entry; asking the user")
		tr.AskSensitive(sensitive.PlanID, sensitive.Reason)
		return
	case err != nil:
		logger.Warn("sync from the tray failed", "error", err)
		tr.Notify(i18n.T("tray.syncFailed"), syncFailure(err))
		return
	}
	logger.Info("sync from the tray", "direction", string(res.Direction), "changed", res.Changed)
	if !res.Changed && !res.Message.IsZero() {
		tr.Notify(i18n.T("tray.nothingToSync"), res.Message)
	}
}

// syncFailure is the part of a sync failure written for a person: the
// service's own words when it chose them, and a generic line otherwise.
func syncFailure(err error) i18n.Text {
	var se *localui.StatusError
	if errors.As(err, &se) {
		return se.Text
	}
	return i18n.T("tray.syncFailedBody")
}

// startProblem is why the localhost UI could not start, for the tray's menu.
func startProblem(port int, err error) i18n.Text {
	if errors.Is(err, localui.ErrPortInUse) {
		return i18n.T("tray.portInUse").With("port", port)
	}
	return i18n.T("tray.portFailed").With("port", port).With("detail", err.Error())
}

// trayStatus is the service's state as the one icon the tray shows.
func trayStatus(a service.Activity) tray.Status {
	switch {
	case !a.InGroup:
		return tray.StatusUnpaired
	case a.Revoked:
		return tray.StatusDisconnected
	case a.Uploading && a.Downloading:
		return tray.StatusSyncing
	case a.Uploading:
		return tray.StatusUploading
	case a.Downloading:
		return tray.StatusDownloading
	case !a.Connected && a.EverConnected:
		return tray.StatusDisconnected
	case !a.Connected:
		return tray.StatusConnecting
	// A pause is the user's own choice and outranks what it holds back.
	case a.Paused:
		return tray.StatusPaused
	// A held-back transfer is the resting state's footnote: it shows only
	// when nothing more pressing does.
	case a.Skipped == "upload":
		return tray.StatusSkippedUpload
	case a.Skipped == "download":
		return tray.StatusSkippedDownload
	}
	return tray.StatusConnected
}

// openUI opens the app in the browser. The URL carries the launch token and
// is therefore never logged.
func openUI(ctx context.Context, url string, logger *slog.Logger) error {
	logger.Info("opening the app in the default browser")
	if err := tray.OpenURL(ctx, url); err != nil {
		return fmt.Errorf("open the app: %w", err)
	}
	return nil
}

func defaultDeviceName() string {
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		return "desktop"
	}
	return host
}

// maxLogBytes caps the log file. It is truncated at start-up rather than
// rotated: this is a desktop service whose log exists to explain the launch
// that just failed, and a rotation scheme is a feature to maintain.
const maxLogBytes = 2 << 20

// logFileName is the log beside the settings file.
const logFileName = "tppdesktop.log"

// newLogger builds the logger and returns a function that closes it.
//
// It writes to a file as well as to stderr, and the file is the part that
// matters: the Windows build is linked with -H=windowsgui so that it does not
// drag a console window onto the user's desktop, and a process with no console
// has no usable stderr. Without a file, every diagnostic this service produces
// on the platform where it most needs one would go nowhere.
func newLogger(configDir string) (*slog.Logger, func()) {
	level := slog.LevelInfo
	if err := level.UnmarshalText([]byte(os.Getenv(envLogLevel))); err != nil {
		level = slog.LevelInfo
	}

	file, err := openLogFile(configDir)
	if err != nil || file == nil {
		// No log file is a degraded state, not a fatal one: the service still
		// runs and the tray still reports what it can.
		return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})), func() {}
	}
	handler := slog.NewTextHandler(tee{file}, &slog.HandlerOptions{Level: level})
	logger := slog.New(handler)

	// A panic or a fatal runtime error is printed to stderr, which the Windows
	// build does not have: a crash would leave nothing behind but a log that
	// stops. The runtime writes its crash report to this file as well, so the
	// next one names the goroutine and the line.
	if err := debug.SetCrashOutput(file, debug.CrashOptions{}); err != nil {
		logger.Warn("crash reports will not reach the log file", "error", err)
	}
	return logger, func() { _ = file.Close() }
}

func openLogFile(configDir string) (*os.File, error) {
	settingsPath, err := config.Path(configDir)
	if err != nil {
		return nil, fmt.Errorf("locate the log directory: %w", err)
	}
	dir := filepath.Dir(settingsPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create the log directory: %w", err)
	}
	path := filepath.Join(dir, logFileName)

	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, statErr := os.Stat(path); statErr == nil && info.Size() > maxLogBytes {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	file, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the log file: %w", err)
	}
	return file, nil
}

// tee writes to the log file and to stderr, and never fails.
//
// stderr is deliberately best-effort: under -H=windowsgui it is an invalid
// handle and every write to it errors. An io.MultiWriter would stop at that
// first error and the file — the whole point of this — would stay empty.
type tee struct{ file *os.File }

func (t tee) Write(p []byte) (int, error) {
	if _, err := t.file.Write(p); err != nil {
		return 0, fmt.Errorf("write the log file: %w", err)
	}
	_, _ = os.Stderr.Write(p)
	return len(p), nil
}
