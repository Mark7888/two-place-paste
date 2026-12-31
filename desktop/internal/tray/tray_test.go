package tray

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
)

// paints records every status a Tray paints.
type paints struct {
	mu  sync.Mutex
	got []Status
}

func (p *paints) paint(s Status) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = append(p.got, s)
}

func (p *paints) last() (Status, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.got) == 0 {
		return -1, 0
	}
	return p.got[len(p.got)-1], len(p.got)
}

func TestStatusSetBeforeTheIconExistsIsPaintedWhenItDoes(t *testing.T) {
	t.Parallel()

	tr := New(nil, &i18n.Catalogs{})
	tr.SetStatus(StatusUnpaired)
	var p paints
	tr.attach(p.paint)
	if got, _ := p.last(); got != StatusUnpaired {
		t.Errorf("painted %v on attach, want %v", got, StatusUnpaired)
	}
}

func TestSyncingIsHeldLongEnoughToSee(t *testing.T) {
	t.Parallel()

	tr := New(nil, &i18n.Catalogs{})
	tr.minSync = 50 * time.Millisecond
	var p paints
	tr.attach(p.paint)

	tr.SetStatus(StatusSyncing)
	tr.SetStatus(StatusConnected)
	if got, _ := p.last(); got != StatusSyncing {
		t.Fatalf("painted %v straight after a short sync, want %v held", got, StatusSyncing)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		if got, _ := p.last(); got == StatusConnected {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the syncing glyph was never replaced")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSyncingAgainCancelsTheHold(t *testing.T) {
	t.Parallel()

	tr := New(nil, &i18n.Catalogs{})
	tr.minSync = 30 * time.Millisecond
	var p paints
	tr.attach(p.paint)

	tr.SetStatus(StatusSyncing)
	tr.SetStatus(StatusConnected)
	tr.SetStatus(StatusSyncing)
	time.Sleep(100 * time.Millisecond)
	if got, _ := p.last(); got != StatusSyncing {
		t.Errorf("painted %v while a second sync is running, want %v", got, StatusSyncing)
	}
}

func TestALongSyncIsReplacedAtOnce(t *testing.T) {
	t.Parallel()

	clock := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	tr := New(nil, &i18n.Catalogs{})
	tr.now = func() time.Time { return clock }
	var p paints
	tr.attach(p.paint)

	tr.SetStatus(StatusSyncing)
	clock = clock.Add(time.Second)
	tr.SetStatus(StatusDisconnected)
	if got, _ := p.last(); got != StatusDisconnected {
		t.Errorf("painted %v after a sync longer than the hold, want %v", got, StatusDisconnected)
	}
}

func TestAnUnchangedStatusIsNotRepainted(t *testing.T) {
	t.Parallel()

	tr := New(nil, &i18n.Catalogs{})
	var p paints
	tr.attach(p.paint)
	tr.SetStatus(StatusConnected)
	_, before := p.last()
	tr.SetStatus(StatusConnected)
	if _, after := p.last(); after != before {
		t.Errorf("SetStatus with the status on screen painted again (%d paints, want %d)", after, before)
	}
}

func TestDirectionActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action string
		want   Direction
		ok     bool
	}{
		{action: actionUpload, want: Upload, ok: true},
		{action: actionDownload, want: Download, ok: true},
		{action: "", ok: false},
		{action: "com.apple.UNNotificationDefaultActionIdentifier", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			t.Parallel()
			got, ok := directionForAction(tt.action)
			if got != tt.want || ok != tt.ok {
				t.Errorf("directionForAction(%q) = %v, %v; want %v, %v", tt.action, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestChoosingADirectionRunsItAndWithdrawsTheItems(t *testing.T) {
	t.Parallel()

	tr := New(nil, &i18n.Catalogs{})
	chosen := make(chan Direction, 1)
	tr.onDirection = func(d Direction) { chosen <- d }
	var shown []bool
	tr.setChoiceItems(func(show bool) { shown = append(shown, show) })

	tr.AskDirection()
	tr.chooseAction(actionDownload)

	select {
	case d := <-chosen:
		if d != Download {
			t.Errorf("SyncDirection got %v, want %v", d, Download)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SyncDirection was not called")
	}
	if len(shown) != 2 || !shown[0] || shown[1] {
		t.Errorf("direction items shown = %v, want [true false]", shown)
	}
}

func TestEveryStatusHasItsOwnGlyph(t *testing.T) {
	t.Parallel()

	// The pairs that share a glyph on purpose: what tells them apart is the
	// tooltip and the menu's status line.
	same := map[Status]Status{
		StatusFailed:          StatusDisconnected,
		StatusSkippedDownload: StatusSkippedUpload,
	}
	seen := map[string]Status{}
	for s := StatusConnecting; s <= StatusPaused; s++ {
		set := icons(inkDark, s)
		if len(set.png) == 0 || len(set.ico) == 0 {
			t.Fatalf("icons(%v) is empty", s)
		}
		if !bytes.HasPrefix(set.png, []byte("\x89PNG")) {
			t.Errorf("icons(%v).png is not a PNG", s)
		}
		if s.label().IsZero() {
			t.Errorf("status %v has no label", s)
		}
		if twin, ok := same[s]; ok {
			if !bytes.Equal(set.png, icons(inkDark, twin).png) {
				t.Errorf("status %v does not share %v's glyph", s, twin)
			}
			continue
		}
		if other, dup := seen[string(set.png)]; dup {
			t.Errorf("status %v draws the same glyph as %v", s, other)
		}
		seen[string(set.png)] = s
	}
}

func TestOneTransferGlyphReplacesAnotherAtOnce(t *testing.T) {
	t.Parallel()

	tr := New(nil, &i18n.Catalogs{})
	tr.minSync = time.Hour
	var p paints
	tr.attach(p.paint)

	tr.SetStatus(StatusUploading)
	tr.SetStatus(StatusSyncing)
	if got, _ := p.last(); got != StatusSyncing {
		t.Errorf("painted %v when a download joined an upload, want %v", got, StatusSyncing)
	}
}

func TestNothingIsPaintedOnceTheTrayHasGone(t *testing.T) {
	t.Parallel()

	tr := New(nil, &i18n.Catalogs{})
	var p paints
	tr.attach(p.paint)
	var revealed []bool
	tr.setChoiceItems(func(show bool) { revealed = append(revealed, show) })
	tr.setPushItem(func(show bool) { revealed = append(revealed, show) })
	_, before := p.last()

	// What Run does when the platform's loop ends: from here a paint would
	// wait forever on macOS for a main thread that no longer runs one.
	tr.gone.Store(true)
	tr.SetStatus(StatusDisconnected)
	tr.SetGroupName("Home")
	tr.withdrawChoice()
	tr.withdrawSensitive()

	if _, after := p.last(); after != before {
		t.Errorf("paints = %d after the tray went, want %d", after, before)
	}
	if len(revealed) != 0 {
		t.Errorf("menu items changed %d times after the tray went, want 0", len(revealed))
	}
}

// TestPushAnywayConfirmsThePlanOnce: the answer carries the plan id it was
// asked with, takes the menu item back, and a second press does nothing.
func TestPushAnywayConfirmsThePlanOnce(t *testing.T) {
	t.Parallel()

	tr := New(nil, &i18n.Catalogs{})
	pushed := make(chan string, 2)
	tr.onPush = func(plan string) { pushed <- plan }
	var mu sync.Mutex
	var shown []bool
	tr.setPushItem(func(show bool) {
		mu.Lock()
		defer mu.Unlock()
		shown = append(shown, show)
	})

	tr.AskSensitive("plan-7", i18n.T("sensitive.concealed"))
	tr.chooseAction(actionPushAnyway)
	select {
	case plan := <-pushed:
		if plan != "plan-7" {
			t.Errorf("PushSensitive got %q, want plan-7", plan)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("PushSensitive was not called")
	}

	// The plan was used: a second press finds none and starts nothing, so
	// there is nothing to wait for.
	tr.pushAnyway()
	if len(pushed) != 0 || tr.pushPlan != "" {
		t.Errorf("a second press pushed again (%d queued, plan %q)", len(pushed), tr.pushPlan)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(shown) < 2 || !shown[0] || shown[1] {
		t.Errorf("push item shown = %v, want it shown then hidden", shown)
	}
}

func TestPushAnywayIsNotADirection(t *testing.T) {
	t.Parallel()
	if _, ok := directionForAction(actionPushAnyway); ok {
		t.Error("the push anyway action maps to a sync direction")
	}
}

func TestSensitiveBody(t *testing.T) {
	t.Parallel()
	const question = "Push it to your other devices anyway?"
	tests := []struct {
		reason i18n.Text
		want   string
	}{
		{i18n.Text{}, question},
		{i18n.T("sensitive.filter").With("label", "My bank"), "Protected: matches custom filter “My bank”. " + question},
	}
	for _, tt := range tests {
		if got := english(t, sensitiveBody(tt.reason)); got != tt.want {
			t.Errorf("sensitiveBody(%+v) = %q, want %q", tt.reason, got, tt.want)
		}
	}
}

func TestPauseMenuItem(t *testing.T) {
	t.Parallel()

	tr := New(nil, &i18n.Catalogs{})
	var got []PauseState
	tr.setPauseItem(func(p PauseState) { got = append(got, p) })
	if len(got) != 1 || got[0].Paused {
		t.Fatalf("the item was not drawn as not paused when handed over: %+v", got)
	}

	until := time.Date(2026, 10, 29, 14, 32, 0, 0, time.Local)
	tr.SetPause(PauseState{Paused: true, Until: until, Available: true})
	if last := got[len(got)-1]; !last.Paused || !last.Until.Equal(until) {
		t.Errorf("item state = %+v, want paused until %v", last, until)
	}

	tests := []struct {
		p    PauseState
		want string
	}{
		{PauseState{Available: true}, "Pause auto-sync for 5 minutes"},
		{PauseState{Paused: true, Until: until, Available: true}, "Resume auto-sync (paused until 14:32)"},
	}
	for _, tt := range tests {
		if got := english(t, pauseMenuTitle(tt.p)); got != tt.want {
			t.Errorf("pauseMenuTitle(%+v) = %q, want %q", tt.p, got, tt.want)
		}
	}

	tr.gone.Store(true)
	before := len(got)
	tr.SetPause(PauseState{})
	if len(got) != before {
		t.Error("the pause item changed after the tray went")
	}
}

// TestSetLanguageRewordsWhatIsShown: the tooltip, the pause item and the fixed
// menu items follow the language at once, and only when it changed.
func TestSetLanguageRewordsWhatIsShown(t *testing.T) {
	t.Parallel()

	texts, err := i18n.LoadFS(fstest.MapFS{
		"l/en.json": {Data: []byte(`{"_meta":{"name":"English"},"tray":{"status":{"unpaired":"Not paired"},"pause":"Pause"}}`)},
		"l/xx.json": {Data: []byte(`{"_meta":{"name":"Xx"},"tray":{"status":{"unpaired":"Xx paired"}}}`)},
	}, "l")
	if err != nil {
		t.Fatalf("LoadFS() error = %v", err)
	}
	tr := New(nil, texts)
	tr.SetStatus(StatusUnpaired)
	var tooltip, pause string
	tr.attach(func(s Status) { tooltip = tr.tooltipLocked(s) })
	tr.setPauseItem(func(p PauseState) { pause = tr.say(pauseMenuTitle(p)) })
	relabelled := 0
	tr.setRelabel(func() { relabelled++ })

	tr.SetLanguage("xx")
	tr.SetLanguage("xx")
	if !strings.HasSuffix(tooltip, "Xx paired") {
		t.Errorf("tooltip = %q, want it in the new language", tooltip)
	}
	if pause != "Pause" {
		t.Errorf("pause item = %q, want English for what the language lacks", pause)
	}
	if relabelled != 2 {
		t.Errorf("menu worded %d times, want 2: once when shown and once for the change", relabelled)
	}

	tr.gone.Store(true)
	tr.SetLanguage("en")
	if relabelled != 2 {
		t.Error("the menu was worded after the tray went")
	}
}
