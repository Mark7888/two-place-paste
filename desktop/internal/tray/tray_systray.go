//go:build windows || darwin

package tray

import (
	"context"
	"fmt"
	"sync"

	"fyne.io/systray"

	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
)

// reveal opens the settings file's location, which is what the bind-failure
// menu offers: SPEC §7.2 says the port is overridden in the config file, so
// the tray's job is to put the user in front of it.
func reveal(ctx context.Context, path string) error {
	if path == "" {
		return fmt.Errorf("tray: no settings file to open")
	}
	return launch(ctx, path)
}

// menuItem is a menu item whose words follow the tray's language.
//
// Wording an item that is hidden would bring it back on Windows, where hiding
// takes it out of the menu and setting its title puts it in again. So a
// hidden one is left alone, and worded when it is shown.
type menuItem struct {
	*systray.MenuItem

	mu     sync.Mutex
	title  i18n.Text // an empty one is left alone
	why    i18n.Text // the tooltip; the same
	hidden bool
}

// addItem adds a menu item to items. wordItems gives it its words.
func addItem(items *[]*menuItem, title, why i18n.Text) *menuItem {
	item := &menuItem{MenuItem: systray.AddMenuItem("", ""), title: title, why: why}
	*items = append(*items, item)
	return item
}

// word puts the item's texts on it, in the language say speaks.
func (m *menuItem) word(say func(i18n.Text) string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hidden {
		m.wordLocked(say)
	}
}

func (m *menuItem) wordLocked(say func(i18n.Text) string) {
	if !m.title.IsZero() {
		m.SetTitle(say(m.title))
	}
	if !m.why.IsZero() {
		m.SetTooltip(say(m.why))
	}
}

// reveal shows the item, worded, or hides it.
func (m *menuItem) reveal(show bool, say func(i18n.Text) string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hidden = !show
	if show {
		m.wordLocked(say)
		m.Show()
		return
	}
	m.Hide()
}

// wordItems words the menu, and the notifications' buttons with it.
func (t *Tray) wordItems(items []*menuItem) {
	for _, item := range items {
		item.word(t.say)
	}
	labelNotifications(t.say(i18n.T("tray.upload")), t.say(i18n.T("tray.download")),
		t.say(i18n.T("tray.sensitive.push")))
}

// repaint draws the current status again, for a platform whose glyph depends
// on something other than the status — the Windows taskbar theme.
func (t *Tray) repaint() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.paint != nil {
		t.paint(t.shown)
	}
}

// notifyFailed is a notification the platform accepted and then did not
// show: on macOS, most often, because the user said no to notifications.
func (t *Tray) notifyFailed(err error) {
	t.logger.Warn("a notification was not shown; the tray menu offers the choice", "error", err)
}

// run builds the menu and hands control to the platform's event loop.
func run(ctx context.Context, t *Tray, opts Options) {
	onReady := func() {
		systray.SetTitle("")
		watchTheme(ctx, t.repaint)
		if opts.Err != nil {
			runErrorMenu(ctx, t, opts)
			return
		}
		if err := setupNotifications(ctx, t.chooseAction, t.notifyFailed); err != nil {
			t.logger.Warn("notifications are unavailable; the tray menu will ask instead", "error", err)
		}
		runMenu(ctx, t, opts)
	}
	if opts.OpenLink != nil {
		watchLinks(opts.OpenLink)
	}
	systray.Run(onReady, func() {})
}

// paintStatus is the icon, the tooltip and the menu's status line for one
// status. The function it returns runs with t.mu held, like every paint.
func (t *Tray) paintStatus(statusItem *systray.MenuItem) func(Status) {
	return func(s Status) {
		setIcon(s)
		systray.SetTooltip(t.tooltipLocked(s))
		if statusItem != nil {
			statusItem.SetTitle(t.sayLocked(s.label()))
		}
	}
}

func runMenu(ctx context.Context, t *Tray, opts Options) {
	statusItem := systray.AddMenuItem("", "")
	statusItem.Disable()
	systray.AddSeparator()
	var items []*menuItem
	syncItem := addItem(&items, i18n.T("tray.syncNow"), i18n.T("tray.syncNowWhy"))
	// The direction items stay hidden until a sync has had to ask.
	uploadItem := addItem(&items, i18n.T("tray.upload"), i18n.T("tray.uploadWhy"))
	downloadItem := addItem(&items, i18n.T("tray.download"), i18n.T("tray.downloadWhy"))
	uploadItem.reveal(false, t.say)
	downloadItem.reveal(false, t.say)
	// Hidden until an upload from the tray has had to ask about a
	// protected entry.
	pushItem := addItem(&items, i18n.T("tray.push"), i18n.T("tray.pushWhy"))
	pushItem.reveal(false, t.say)
	pauseItem := addItem(&items, i18n.Text{}, i18n.T("tray.pauseWhy"))
	if opts.TogglePause == nil {
		pauseItem.reveal(false, t.say)
	}
	openItem := addItem(&items, i18n.T("tray.open"), i18n.T("tray.openWhy"))
	updateItem := addItem(&items, i18n.T("tray.checkForUpdates"), i18n.T("tray.checkForUpdatesWhy"))
	if opts.CheckUpdates == nil {
		updateItem.reveal(false, t.say)
	}
	systray.AddSeparator()
	quitItem := addItem(&items, i18n.T("tray.quit"), i18n.T("tray.quitWhy"))

	t.setRelabel(func() { t.wordItems(items) })
	t.setChoiceItems(func(show bool) {
		uploadItem.reveal(show, t.say)
		downloadItem.reveal(show, t.say)
	})
	t.setPushItem(func(show bool) {
		pushItem.reveal(show, t.say)
	})
	t.setPauseItem(func(p PauseState) {
		pauseItem.SetTitle(t.say(pauseMenuTitle(p)))
		if p.Paused || p.Available {
			pauseItem.Enable()
		} else {
			pauseItem.Disable()
		}
	})
	t.attach(t.paintStatus(statusItem))

	openApp := func() {
		if err := OpenURL(ctx, opts.URL); err != nil {
			// The URL carries the launch token, so the failure is logged
			// without it.
			t.logger.Error("could not open the browser", "error", err)
		}
	}
	// Opening the app while it runs does what the menu item does.
	watchReopen(openApp)

	go func() {
		for {
			select {
			case <-ctx.Done():
				systray.Quit()
				return
			case <-syncItem.ClickedCh:
				if opts.SyncNow != nil {
					go opts.SyncNow()
				}
			case <-uploadItem.ClickedCh:
				t.choose(Upload)
			case <-downloadItem.ClickedCh:
				t.choose(Download)
			case <-pushItem.ClickedCh:
				t.pushAnyway()
			case <-pauseItem.ClickedCh:
				if opts.TogglePause != nil {
					go opts.TogglePause()
				}
			case <-updateItem.ClickedCh:
				if opts.CheckUpdates != nil {
					go opts.CheckUpdates()
				}
			case <-openItem.ClickedCh:
				openApp()
			case <-quitItem.ClickedCh:
				if opts.Quit != nil {
					opts.Quit()
				}
				systray.Quit()
				return
			}
		}
	}()
}

// runErrorMenu is the SPEC §7.2 bind failure: visible, and with the one action
// that fixes it.
func runErrorMenu(ctx context.Context, t *Tray, opts Options) {
	t.attach(t.paintStatus(nil))
	var items []*menuItem
	addItem(&items, i18n.T("tray.notStarted"), opts.Problem).Disable()
	addItem(&items, opts.Problem, opts.Problem).Disable()
	settingsItem := addItem(&items, i18n.T("tray.openSettingsFile"), i18n.Text{})
	settingsItem.SetTooltip(opts.SettingsPath)
	systray.AddSeparator()
	quitItem := addItem(&items, i18n.T("tray.quit"), i18n.T("tray.quitWhy"))
	t.setRelabel(func() { t.wordItems(items) })

	go func() {
		for {
			select {
			case <-ctx.Done():
				systray.Quit()
				return
			case <-settingsItem.ClickedCh:
				if err := reveal(ctx, opts.SettingsPath); err != nil {
					t.logger.Error("could not open the settings file", "error", err)
				}
			case <-quitItem.ClickedCh:
				if opts.Quit != nil {
					opts.Quit()
				}
				systray.Quit()
				return
			}
		}
	}()
}
