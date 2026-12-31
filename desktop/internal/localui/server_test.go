package localui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
)

// stubAPI is a service that does nothing but record that it was reached. A
// request that gets this far has passed both guards, which is what these tests
// are about.
type stubAPI struct {
	mu         sync.Mutex
	calls      []string
	events     chan Event
	plans      map[string]RevokePlan
	offerPlans map[string]OfferPlan
	nextErr    error
}

func newStubAPI() *stubAPI {
	return &stubAPI{
		events:     make(chan Event, 4),
		plans:      map[string]RevokePlan{},
		offerPlans: map[string]OfferPlan{},
	}
}

func (s *stubAPI) record(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, name)
}

func (s *stubAPI) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = nil
}

func (s *stubAPI) called(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.calls {
		if c == name {
			return true
		}
	}
	return false
}

func (s *stubAPI) Status(context.Context) Status {
	s.record("status")
	return Status{InGroup: true, DeviceName: "laptop"}
}

func (s *stubAPI) DismissSkipped(context.Context) { s.record("dismiss-skipped") }
func (s *stubAPI) DismissSpace(_ context.Context, banner string) error {
	s.record("dismiss-space " + banner)
	return nil
}

func (s *stubAPI) Sync(context.Context, SyncRequest) (SyncResult, error) {
	s.record("sync")
	return SyncResult{Direction: DirectionUpload, Changed: true, Message: i18n.T("results.uploaded.text")}, s.nextErr
}

func (s *stubAPI) ExportFilters(_ context.Context, req FilterExportRequest) (FilterExportResult, error) {
	s.record("filters-export " + req.To)
	return FilterExportResult{Filters: 1, Message: i18n.T("filters.export.copied")}, nil
}

func (s *stubAPI) CheckFilterImport(context.Context) FilterImportCheck {
	s.record("filters-import-check")
	return FilterImportCheck{Available: true, Filters: 1}
}

func (s *stubAPI) PreviewFilterImport(context.Context, FilterImportDraft) (FilterImportPlan, error) {
	s.record("filters-import-preview")
	return FilterImportPlan{Filters: []FilterImportRow{}, Detectors: []DetectorImportRow{}}, nil
}

func (s *stubAPI) SetPaused(_ context.Context, paused bool) PauseView {
	s.record("pause")
	return PauseView{Paused: paused, Available: true}
}

func (s *stubAPI) RevealClipboard(context.Context) (ClipboardReveal, error) {
	s.record("reveal")
	return ClipboardReveal{Preview: "hunter2"}, nil
}

func (s *stubAPI) TestFilters(context.Context, FilterTest) (FilterTestResult, error) {
	s.record("test-filters")
	return FilterTestResult{Matches: []FilterMatch{{Source: "filter", Rule: "f1", Reason: i18n.T("sensitive.filter").With("label", "Mine")}}}, nil
}

func (s *stubAPI) History(context.Context, HistoryQuery) (HistoryPage, error) {
	s.record("history")
	return HistoryPage{Entries: []EntryView{{ID: "e1"}}}, nil
}

func (s *stubAPI) CopyEntry(context.Context, string) (SyncResult, error) {
	s.record("copy")
	return SyncResult{Direction: DirectionDownload, Changed: true}, nil
}

func (s *stubAPI) EntryPreview(context.Context, string) (EntryPreview, error) {
	s.record("preview")
	return EntryPreview{ID: "e1", Kind: "text", ContentType: "text/plain", Bytes: 5, Text: "hello"}, nil
}

func (s *stubAPI) EntryContent(context.Context, string) (EntryContent, error) {
	s.record("content")
	return EntryContent{ContentType: "audio/mpeg", Body: []byte("ID3")}, nil
}

func (s *stubAPI) Devices(context.Context) (RosterView, error) {
	s.record("devices")
	return RosterView{Epoch: 3, Devices: []DeviceView{{ID: "d1", Name: "laptop", This: true}, {ID: "d2", Name: "phone"}}}, nil
}

func (s *stubAPI) PrepareRevoke(_ context.Context, deviceID string) (RevokePlan, error) {
	s.record("prepare")
	plan := RevokePlan{
		ID:        "plan-1",
		Target:    DeviceView{ID: deviceID, Name: "phone"},
		Remaining: []DeviceView{{ID: "d1", Name: "laptop", This: true}},
		Epoch:     3,
	}
	s.mu.Lock()
	s.plans[plan.ID] = plan
	s.mu.Unlock()
	return plan, nil
}

func (s *stubAPI) ConfirmRevoke(_ context.Context, planID string) (RosterView, error) {
	s.record("confirm")
	s.mu.Lock()
	_, ok := s.plans[planID]
	s.mu.Unlock()
	if !ok {
		return RosterView{}, Fail(http.StatusConflict, nil, i18n.T("errors.revocationGone"))
	}
	return RosterView{Epoch: 4}, nil
}

func (s *stubAPI) StartPairing(context.Context) (Invite, error) {
	s.record("pair-start")
	return Invite{Payload: "tpp1:abc"}, nil
}

func (s *stubAPI) JoinPairing(context.Context, string, bool) error {
	s.record("pair-join")
	return s.nextErr
}

func (s *stubAPI) ConfirmJoin(_ context.Context, planID string) (DeviceView, error) {
	s.record("join-confirm " + planID)
	return DeviceView{ID: "joiner", Name: "phone"}, s.nextErr
}

func (s *stubAPI) RejectJoin(_ context.Context, planID string) error {
	s.record("join-reject " + planID)
	return s.nextErr
}

func (s *stubAPI) StartOffer(_ context.Context, serverURL string) (OfferView, error) {
	s.record("offer-start")
	if serverURL == "" {
		return OfferView{}, Fail(http.StatusBadRequest, nil, i18n.T("errors.badRequest"))
	}
	return OfferView{Code: "tpp1:offer"}, s.nextErr
}

func (s *stubAPI) CancelOffer(context.Context) error {
	s.record("offer-cancel")
	return s.nextErr
}

func (s *stubAPI) PrepareAcceptOffer(context.Context, string) (OfferPlan, error) {
	s.record("offer-prepare")
	plan := OfferPlan{ID: "offer-plan-1", DeviceName: "phone", Fingerprint: "6668 7AAD F862 BD77"}
	s.mu.Lock()
	s.offerPlans[plan.ID] = plan
	s.mu.Unlock()
	return plan, nil
}

func (s *stubAPI) ConfirmAcceptOffer(_ context.Context, planID string) (DeviceView, error) {
	s.record("offer-confirm")
	s.mu.Lock()
	_, ok := s.offerPlans[planID]
	s.mu.Unlock()
	if !ok {
		return DeviceView{}, Fail(http.StatusConflict, nil, i18n.T("errors.offerGone"))
	}
	return DeviceView{ID: "d3", Name: "phone"}, nil
}

func (s *stubAPI) CreateGroup(context.Context, string) error {
	s.record("create")
	return s.nextErr
}

func (s *stubAPI) Forget(context.Context) error {
	s.record("forget")
	return s.nextErr
}

func (s *stubAPI) groups() (GroupsView, error) {
	if s.nextErr != nil {
		return GroupsView{}, s.nextErr
	}
	return GroupsView{Active: &GroupView{Ref: "ref-home", Name: "Home"}, Parked: []GroupView{}}, nil
}

func (s *stubAPI) Groups(context.Context) (GroupsView, error) {
	s.record("groups")
	return s.groups()
}

func (s *stubAPI) SwitchGroup(_ context.Context, ref string) (GroupsView, error) {
	s.record("groups-switch:" + ref)
	return s.groups()
}

func (s *stubAPI) AddGroup(context.Context) (GroupsView, error) {
	s.record("groups-add")
	return s.groups()
}

func (s *stubAPI) RemoveGroup(_ context.Context, ref string) (GroupsView, error) {
	s.record("groups-remove:" + ref)
	return s.groups()
}

func (s *stubAPI) Settings(context.Context) SettingsView {
	s.record("settings")
	return SettingsView{Port: 0, ListenPort: 47821}
}

func (s *stubAPI) UpdateSettings(context.Context, SettingsPatch) (SettingsView, error) {
	s.record("settings-update")
	return SettingsView{AutoWatch: true}, nil
}

func (s *stubAPI) Subscribe() (<-chan Event, func()) {
	s.record("subscribe")
	return s.events, func() {}
}

func newTestServer(t *testing.T) (*Server, *stubAPI) {
	t.Helper()
	api := newStubAPI()
	srv, err := Listen(context.Background(), Options{API: api, Updates: api, Store: api, Port: 0, Token: "test-token"})
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, api
}

// TestOriginIsValidatedOnEveryRequest is the acceptance criterion of ROADMAP
// P6: a page the user happens to be browsing can reach 127.0.0.1, and the
// Origin check is the whole of the defence against it driving this service.
func TestOriginIsValidatedOnEveryRequest(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	good := fmt.Sprintf("http://127.0.0.1:%d", srv.Port())

	routes := []struct {
		method, path, body string
	}{
		{"GET", "/api/status", ""},
		{"POST", "/api/sync", `{"direction":"upload"}`},
		{"DELETE", "/api/skipped", ""},
		{"POST", "/api/space/dismiss", `{"banner":"store"}`},
		{"POST", "/api/pause", `{"paused":true}`},
		{"POST", "/api/clipboard/reveal", `{}`},
		{"POST", "/api/filters/test", `{"text":"x"}`},
		{"POST", "/api/filters/export", `{"to":"clipboard"}`},
		{"POST", "/api/filters/import/check", `{}`},
		{"POST", "/api/filters/import/preview", `{"filters":[],"detectors":[]}`},
		{"GET", "/api/history", ""},
		{"POST", "/api/entries/copy", `{"entry_id":"e1"}`},
		{"POST", "/api/entries/preview", `{"entry_id":"e1"}`},
		{"POST", "/api/entries/content", `{"entry_id":"e1"}`},
		{"GET", "/api/devices", ""},
		{"POST", "/api/devices/revoke/prepare", `{"device_id":"d2"}`},
		{"POST", "/api/devices/revoke/confirm", `{"plan_id":"plan-1"}`},
		{"POST", "/api/pairing/start", `{}`},
		{"POST", "/api/pairing/join", `{"payload":"tpp1:abc"}`},
		{"POST", "/api/pairing/join-requests/confirm", `{"plan_id":"join-1"}`},
		{"POST", "/api/pairing/join-requests/reject", `{"plan_id":"join-1"}`},
		{"POST", "/api/pairing/offer/start", `{"server_url":"https://tpp.example.com"}`},
		{"POST", "/api/pairing/offer/cancel", `{}`},
		{"POST", "/api/pairing/offer/accept/prepare", `{"code":"tpp1:offer"}`},
		{"POST", "/api/pairing/offer/accept/confirm", `{"plan_id":"offer-plan-1"}`},
		{"POST", "/api/group/create", `{"creation_url":"https://relay.example/t"}`},
		{"POST", "/api/group/forget", `{}`},
		{"GET", "/api/groups", ""},
		{"POST", "/api/groups/switch", `{"ref":"ref-work"}`},
		{"POST", "/api/groups/add", `{}`},
		{"POST", "/api/groups/remove", `{"ref":"ref-work"}`},
		{"GET", "/api/settings", ""},
		{"POST", "/api/settings", `{"auto_watch":true}`},
		{"GET", "/api/i18n", ""},
		{"GET", "/api/i18n/en", ""},
		{"GET", "/api/update", ""},
		{"POST", "/api/update/check", `{}`},
		{"POST", "/api/update/install", `{"confirm":true}`},
		{"POST", "/api/update/rollback", `{}`},
		{"PUT", "/api/update/token", `{"token":"github_pat_x"}`},
		{"DELETE", "/api/update/token", ""},
		{"GET", "/api/store", ""},
		{"POST", "/api/store/check", `{}`},
		{"POST", "/api/store/save", `{"source":"clipboard","name":"x"}`},
		{"POST", "/api/store/upload", ""},
		{"POST", "/api/store/edit", `{"item_id":"i1","name":"x"}`},
		{"POST", "/api/store/delete", `{"item_id":"i1"}`},
		{"POST", "/api/store/copy", `{"item_id":"i1"}`},
		{"POST", "/api/store/content", `{"item_id":"i1"}`},
		{"GET", "/api/events", ""},
		{"GET", "/app", ""},
		{"GET", "/index.html", ""},
	}

	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			t.Parallel()

			// A foreign Origin is refused everywhere, with the token present:
			// the token is not what is being tested here.
			rec := do(t, srv, rt.method, rt.path, rt.body, map[string]string{
				"Origin":    "https://evil.example",
				tokenHeader: "test-token",
			})
			if rec.Code != http.StatusForbidden {
				t.Errorf("a request from https://evil.example got %d, want %d", rec.Code, http.StatusForbidden)
			}

			// The app's own Origin is accepted.
			rec = do(t, srv, rt.method, rt.path, rt.body, map[string]string{
				"Origin":    good,
				tokenHeader: "test-token",
			})
			if rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
				t.Errorf("a request from the app itself got %d, want it served", rec.Code)
			}
		})
	}

	if api.called("sync") && !api.called("status") {
		t.Error("the stub was reached inconsistently; the guards let something through")
	}
}

// TestSameOriginReadsCarryNoOrigin is the shape of a bug that made the whole
// UI unusable: a browser does not attach Origin to a same-origin GET, so an
// API that demanded one refused every read the app makes.
func TestSameOriginReadsCarryNoOrigin(t *testing.T) {
	t.Parallel()

	srv, _ := newTestServer(t)

	// What the app's own fetch() actually sends for a read: the token, no
	// Origin, and the browser's own account of where it came from.
	for _, path := range []string{"/api/status", "/api/history", "/api/devices", "/api/settings"} {
		rec := do(t, srv, "GET", path, "", map[string]string{
			tokenHeader:      "test-token",
			"Sec-Fetch-Site": "same-origin",
			"Sec-Fetch-Mode": "cors",
			"Sec-Fetch-Dest": "empty",
		})
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s as the app sends it = %d, want %d", path, rec.Code, http.StatusOK)
		}
	}

	// A navigation carries no Origin either, and refusing it would mean the
	// tray could not open the UI at all.
	rec := do(t, srv, "GET", "/app", "", map[string]string{"Sec-Fetch-Site": "none"})
	if rec.Code != http.StatusOK {
		t.Errorf("GET /app with no Origin = %d, want %d", rec.Code, http.StatusOK)
	}
}

// TestACrossSiteRequestIsRefusedWithoutAnOrigin covers what is left once a
// missing Origin is tolerated: a page elsewhere can make a request that
// carries none — a no-cors GET — and the browser still says where it came
// from, which is enough to refuse it before the token is even considered.
func TestACrossSiteRequestIsRefusedWithoutAnOrigin(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)

	for _, site := range []string{"cross-site", "same-site"} {
		rec := do(t, srv, "GET", "/api/status", "", map[string]string{
			tokenHeader:      "test-token",
			"Sec-Fetch-Site": site,
		})
		if rec.Code != http.StatusForbidden {
			t.Errorf("a %s GET = %d, want %d", site, rec.Code, http.StatusForbidden)
		}
	}

	// A write without an Origin never came from a browser's own page: the
	// Fetch standard attaches one to every method but GET and HEAD.
	rec := do(t, srv, "POST", "/api/group/create", `{"creation_url":"https://relay.example/t"}`,
		map[string]string{tokenHeader: "test-token"})
	if rec.Code != http.StatusForbidden {
		t.Errorf("POST with no Origin = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if api.called("create") {
		t.Error("a request with no Origin reached the service")
	}
}

// TestTheShellIsServedWithoutAToken is the other half of the same outage. A
// browser cannot put a token on the <script> and <link> the page pulls in, so
// guarding those with one meant the page 401'd before it ever ran.
func TestTheShellIsServedWithoutAToken(t *testing.T) {
	t.Parallel()

	srv, _ := newTestServer(t)

	// The page itself, as the tray opens it and as a reload re-opens it once
	// the page has erased the token from the address bar.
	for _, path := range []string{"/app", "/app?token=test-token", "/"} {
		rec := do(t, srv, "GET", path, "", map[string]string{"Sec-Fetch-Site": "none"})
		if rec.Code == http.StatusUnauthorized {
			t.Errorf("GET %s with no token = %d; the shell must not need one", path, rec.Code)
		}
	}

	// And what the page then asks for on its own behalf, which carries no
	// Origin and no token and cannot be made to carry either.
	rec := do(t, srv, "GET", "/assets/app.js", "", map[string]string{
		"Sec-Fetch-Site": "same-origin",
		"Sec-Fetch-Dest": "script",
	})
	if rec.Code == http.StatusUnauthorized {
		t.Errorf("GET /assets/app.js with no token = %d; a <script> cannot send one", rec.Code)
	}

	// A foreign Origin is still refused, token or no token.
	rec = do(t, srv, "GET", "/assets/app.js", "", map[string]string{"Origin": "https://evil.example"})
	if rec.Code != http.StatusForbidden {
		t.Errorf("GET /assets/app.js from https://evil.example = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

// TestTheBrowserLoadSequence walks the requests a browser actually makes to
// get this UI running, in order and with the headers it actually sends. Every
// guard test above tests one rule; this one tests that the rules together
// leave a working app, which is what they failed to do.
func TestTheBrowserLoadSequence(t *testing.T) {
	t.Parallel()

	srv, _ := newTestServer(t)
	origin := fmt.Sprintf("http://127.0.0.1:%d", srv.Port())

	steps := []struct {
		what, method, path, body string
		headers                  map[string]string
	}{
		{what: "the tray's navigation", method: "GET", path: "/app?token=test-token", headers: map[string]string{
			"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}},
		{what: "the page's module script", method: "GET", path: "/assets/app.js", headers: map[string]string{
			"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "script"}},
		{what: "the page's stylesheet", method: "GET", path: "/assets/index.css", headers: map[string]string{
			"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "style"}},
		{what: "the first status read", method: "GET", path: "/api/status", headers: map[string]string{
			tokenHeader: "test-token", "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Dest": "empty"}},
		{what: "the settings screen", method: "GET", path: "/api/settings", headers: map[string]string{
			tokenHeader: "test-token", "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Dest": "empty"}},
		{what: "a sync", method: "POST", path: "/api/sync", body: `{"direction":"upload"}`, headers: map[string]string{
			tokenHeader: "test-token", "Origin": origin, "Content-Type": "application/json",
			"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Dest": "empty"}},
		// The page erases the token from the address bar on load, so a reload
		// arrives without one. It gets the app, which says so.
		{what: "a reload", method: "GET", path: "/app", headers: map[string]string{
			"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}},
	}

	for _, step := range steps {
		rec := do(t, srv, step.method, step.path, step.body, step.headers)
		if rec.Code != http.StatusOK {
			t.Errorf("%s (%s %s) = %d, want %d", step.what, step.method, step.path, rec.Code, http.StatusOK)
		}
	}
}

func TestTokenIsRequiredOnEveryRequest(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	origin := fmt.Sprintf("http://127.0.0.1:%d", srv.Port())

	tests := []struct {
		name    string
		headers map[string]string
		query   string
		want    int
	}{
		{name: "no token at all", headers: map[string]string{"Origin": origin}, want: http.StatusUnauthorized},
		{name: "a wrong token", headers: map[string]string{"Origin": origin, tokenHeader: "not-it"}, want: http.StatusUnauthorized},
		{name: "an empty token", headers: map[string]string{"Origin": origin, tokenHeader: ""}, want: http.StatusUnauthorized},
		{name: "the token as a header", headers: map[string]string{"Origin": origin, tokenHeader: "test-token"}, want: http.StatusOK},
		{name: "the token as a bearer", headers: map[string]string{"Origin": origin, "Authorization": "Bearer test-token"}, want: http.StatusOK},
		{name: "the token in the query", headers: map[string]string{"Origin": origin}, query: "?token=test-token", want: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := do(t, srv, "GET", "/api/status"+tt.query, "", tt.headers)
			if rec.Code != tt.want {
				t.Errorf("GET /api/status = %d, want %d", rec.Code, tt.want)
			}
		})
	}

	// A request that never passed the guards must not have reached the
	// service: an unauthenticated caller learns nothing, not even the shape of
	// an answer.
	rec := do(t, srv, "POST", "/api/group/create", `{"creation_url":"https://relay.example/t"}`,
		map[string]string{"Origin": origin})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/group/create with no token = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if api.called("create") {
		t.Error("an unauthenticated request reached the service")
	}
}

// TestPortInUseIsVisible covers the SPEC §7.2 requirement that the service
// never fails silently when its fixed port is taken: the condition has its own
// error so the tray can show it and point at the port override.
func TestPortInUseIsVisible(t *testing.T) {
	t.Parallel()

	first, _ := newTestServer(t)
	_, err := Listen(context.Background(), Options{API: newStubAPI(), Port: first.Port(), Token: "test-token"})
	if !errors.Is(err, ErrPortInUse) {
		t.Fatalf("Listen() on a taken port = %v, want ErrPortInUse", err)
	}
	if !strings.Contains(err.Error(), strconv.Itoa(first.Port())) {
		t.Errorf("the error does not name the port: %v", err)
	}
}

func TestURLCarriesTheTokenAndNothingElse(t *testing.T) {
	t.Parallel()

	srv, _ := newTestServer(t)
	want := fmt.Sprintf("http://127.0.0.1:%d/app?token=test-token", srv.Port())
	if got := srv.URL(); got != want {
		t.Errorf("URL() = %q, want %q", got, want)
	}
}

// TestListenerIsLoopbackOnly is the other half of SPEC §7.2: a service bound to
// 0.0.0.0 would publish the user's clipboard to the network.
func TestListenerIsLoopbackOnly(t *testing.T) {
	t.Parallel()

	srv, _ := newTestServer(t)
	addr, ok := srv.listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address is %T, want *net.TCPAddr", srv.listener.Addr())
	}
	if !addr.IP.IsLoopback() {
		t.Errorf("the service is listening on %s, want a loopback address", addr.IP)
	}
}

func TestRevocationNeedsAPlan(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	origin := fmt.Sprintf("http://127.0.0.1:%d", srv.Port())
	headers := map[string]string{"Origin": origin, tokenHeader: "test-token"}

	// Confirming without a plan id is refused: the plan is what proves the
	// roster was fetched and shown (SPEC §3.3 step 2).
	rec := do(t, srv, "POST", "/api/devices/revoke/confirm", `{"plan_id":""}`, headers)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("confirming with no plan = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if api.called("confirm") {
		t.Fatal("a revocation with no plan reached the service")
	}

	// An unknown plan is refused by the service itself.
	rec = do(t, srv, "POST", "/api/devices/revoke/confirm", `{"plan_id":"made-up"}`, headers)
	if rec.Code != http.StatusConflict {
		t.Fatalf("confirming an unknown plan = %d, want %d", rec.Code, http.StatusConflict)
	}

	rec = do(t, srv, "POST", "/api/devices/revoke/prepare", `{"device_id":"d2"}`, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("preparing a revocation = %d, want %d", rec.Code, http.StatusOK)
	}
	var plan RevokePlan
	if err := json.NewDecoder(rec.Body).Decode(&plan); err != nil {
		t.Fatalf("decoding the plan: %v", err)
	}
	if len(plan.Remaining) == 0 || plan.Target.Name == "" {
		t.Fatalf("the plan does not carry a roster to show: %+v", plan)
	}

	rec = do(t, srv, "POST", "/api/devices/revoke/confirm", `{"plan_id":"`+plan.ID+`"}`, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirming a prepared revocation = %d, want %d", rec.Code, http.StatusOK)
	}
}

// TestAcceptingAnOfferNeedsAPlan is the same gate as the one above, over the
// flow where it matters more: a revocation the user did not mean costs the
// group a rekey, but admitting a device the user did not look at hands a
// stranger the group key (docs/internal/plans/joiner-emitted-pairing.md §5).
func TestAcceptingAnOfferNeedsAPlan(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	origin := fmt.Sprintf("http://127.0.0.1:%d", srv.Port())
	headers := map[string]string{"Origin": origin, tokenHeader: "test-token"}

	// There is no endpoint that takes the code itself. Without a plan id there
	// is no way to admit anything, so a screen cannot skip the dialog.
	rec := do(t, srv, "POST", "/api/pairing/offer/accept/confirm", `{"plan_id":""}`, headers)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("confirming with no plan = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if api.called("offer-confirm") {
		t.Fatal("an acceptance with no plan reached the service")
	}

	rec = do(t, srv, "POST", "/api/pairing/offer/accept/confirm", `{"plan_id":"made-up"}`, headers)
	if rec.Code != http.StatusConflict {
		t.Fatalf("confirming an unknown plan = %d, want %d", rec.Code, http.StatusConflict)
	}

	rec = do(t, srv, "POST", "/api/pairing/offer/accept/prepare", `{"code":"tpp1:offer"}`, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("preparing an acceptance = %d, want %d", rec.Code, http.StatusOK)
	}
	var plan OfferPlan
	if err := json.NewDecoder(rec.Body).Decode(&plan); err != nil {
		t.Fatalf("decoding the plan: %v", err)
	}
	// The dialog cannot be rendered without both: a name the user recognises,
	// and the fingerprint that is the only part of it that proves anything.
	if plan.DeviceName == "" || plan.Fingerprint == "" {
		t.Fatalf("the plan does not carry a dialog to show: %+v", plan)
	}

	rec = do(t, srv, "POST", "/api/pairing/offer/accept/confirm", `{"plan_id":"`+plan.ID+`"}`, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirming a prepared acceptance = %d, want %d", rec.Code, http.StatusOK)
	}
}

// TestConfirmingAJoinNeedsAPlan: admitting a device that joined with an
// invitation takes the id of a join request the service holds, never
// anything that names the device itself (SPEC §3.2 step 4).
func TestConfirmingAJoinNeedsAPlan(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	origin := fmt.Sprintf("http://127.0.0.1:%d", srv.Port())
	headers := map[string]string{"Origin": origin, tokenHeader: "test-token"}

	for _, path := range []string{"/api/pairing/join-requests/confirm", "/api/pairing/join-requests/reject"} {
		rec := do(t, srv, "POST", path, `{"plan_id":""}`, headers)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s with no plan = %d, want %d", path, rec.Code, http.StatusBadRequest)
		}
	}
	if api.called("join-confirm ") || api.called("join-reject ") {
		t.Fatal("a join answer with no plan reached the service")
	}
	rec := do(t, srv, "POST", "/api/pairing/join-requests/confirm", `{"plan_id":"join-1"}`, headers)
	if rec.Code != http.StatusOK || !api.called("join-confirm join-1") {
		t.Errorf("confirming a plan = %d, reached the service: %v", rec.Code, api.called("join-confirm join-1"))
	}
}

// TestEventStreamRejectsAForeignOrigin drives a real WebSocket upgrade over a
// real listener: the recorder-based test above cannot prove the handshake
// itself is guarded.
func TestEventStreamRejectsAForeignOrigin(t *testing.T) {
	t.Parallel()

	srv, _ := newTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	go func() { _ = srv.Serve(ctx) }()

	base := fmt.Sprintf("http://127.0.0.1:%d/api/events?token=test-token", srv.Port())
	for _, tc := range []struct {
		name, origin string
		want         int
	}{
		{name: "foreign", origin: "https://evil.example", want: http.StatusForbidden},
		{name: "own", origin: fmt.Sprintf("http://127.0.0.1:%d", srv.Port()), want: http.StatusSwitchingProtocols},
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base, nil)
		if err != nil {
			t.Fatalf("building the upgrade request: %v", err)
		}
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")

		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatalf("%s origin: upgrade request: %v", tc.name, err)
		}
		// A 101 hands back a hijacked connection: reading it would block
		// until the service shuts down, so it is only closed.
		if resp.StatusCode != http.StatusSwitchingProtocols {
			_, _ = io.Copy(io.Discard, resp.Body)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("%s origin: upgrade = %d, want %d", tc.name, resp.StatusCode, tc.want)
		}
	}
}

func do(t *testing.T, srv *Server, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

// TestEntryContentIsNeverAPage pins how decrypted audio and video leave the
// service: only to the page, only as a POST with the token, and labelled so
// that no browser will render the bytes as a document on this origin.
func TestEntryContentIsNeverAPage(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	origin := fmt.Sprintf("http://127.0.0.1:%d", srv.Port())
	headers := map[string]string{"Origin": origin, tokenHeader: "test-token"}

	rec := do(t, srv, "POST", "/api/entries/content", `{"entry_id":"e1"}`, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/entries/content = %d, want %d (%s)", rec.Code, http.StatusOK, rec.Body)
	}
	if got := rec.Body.String(); got != "ID3" {
		t.Errorf("POST /api/entries/content body = %q, want the entry's bytes", got)
	}
	for header, want := range map[string]string{
		"Content-Type":            "audio/mpeg",
		"Content-Length":          "3",
		"Content-Disposition":     "attachment",
		"Content-Security-Policy": "sandbox; default-src 'none'",
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "no-store",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("POST /api/entries/content %s = %q, want %q", header, got, want)
		}
	}

	api.reset()
	if rec := do(t, srv, "POST", "/api/entries/content", `{"entry_id":"e1"}`,
		map[string]string{"Origin": origin}); rec.Code != http.StatusUnauthorized {
		t.Errorf("POST /api/entries/content without a token = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if rec := do(t, srv, "POST", "/api/entries/content", `{}`, headers); rec.Code != http.StatusBadRequest {
		t.Errorf("POST /api/entries/content without an entry = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	do(t, srv, "GET", "/api/entries/content?entry_id=e1", "", headers)
	if api.called("content") {
		t.Error("the content endpoint was reached without a token, an entry id, or by a GET")
	}

	// The page may play only what it built itself.
	rec = do(t, srv, "GET", "/app", "", nil)
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "media-src blob:;") {
		t.Errorf("GET /app CSP = %q, want media from blob: URLs only", csp)
	}
}

// TestForgetIsReachableAndDestructive pins the one endpoint whose whole job is
// to throw something away. It takes no body — a device holds one group key at
// a time, so there is nothing to name — and a POST is the only method that
// reaches it: a GET that deleted the user's keys would be one prefetch away
// from firing by itself.
func TestForgetIsReachableAndDestructive(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	origin := fmt.Sprintf("http://127.0.0.1:%d", srv.Port())
	headers := map[string]string{"Origin": origin, tokenHeader: "test-token"}

	rec := do(t, srv, "POST", "/api/group/forget", `{}`, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/group/forget = %d, want %d (%s)", rec.Code, http.StatusOK, rec.Body)
	}
	if !api.called("forget") {
		t.Error("POST /api/group/forget did not reach the API")
	}

	// A GET falls through to the asset handler, as any unrouted path does, and
	// what matters is that it never reaches the API: keys the user did not ask
	// to delete must not go because something prefetched a link.
	api.reset()
	do(t, srv, "GET", "/api/group/forget", "", headers)
	if api.called("forget") {
		t.Error("GET /api/group/forget reached the API, want the POST route only")
	}

	// A failure reaches the page as a failure, not as a silent success: a user
	// who is told they have left the group must have left it.
	api.nextErr = errors.New("the keystore is unwritable")
	if rec := do(t, srv, "POST", "/api/group/forget", `{}`, headers); rec.Code != http.StatusInternalServerError {
		t.Errorf("a failing forget answered %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}

// TestGroupRoutes: the group routes reach the API with the ref they were
// sent, refuse a body without one, and pass a refusal through as it was
// given — the 409 that says the setting is off is something the page shows.
func TestGroupRoutes(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	headers := map[string]string{
		"Origin":    fmt.Sprintf("http://127.0.0.1:%d", srv.Port()),
		tokenHeader: "test-token",
	}

	tests := []struct {
		method, path, body string
		wantCode           int
		wantCall           string
	}{
		{"GET", "/api/groups", "", http.StatusOK, "groups"},
		{"POST", "/api/groups/switch", `{"ref":"ref-work"}`, http.StatusOK, "groups-switch:ref-work"},
		{"POST", "/api/groups/add", `{}`, http.StatusOK, "groups-add"},
		{"POST", "/api/groups/remove", `{"ref":"ref-work"}`, http.StatusOK, "groups-remove:ref-work"},
		{"POST", "/api/groups/switch", `{}`, http.StatusBadRequest, ""},
		{"POST", "/api/groups/remove", `{"ref":""}`, http.StatusBadRequest, ""},
		{"POST", "/api/groups/switch", `{"group_id":"g1"}`, http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		api.reset()
		rec := do(t, srv, tt.method, tt.path, tt.body, headers)
		if rec.Code != tt.wantCode {
			t.Errorf("%s %s %s = %d, want %d (%s)", tt.method, tt.path, tt.body, rec.Code, tt.wantCode, rec.Body)
		}
		if tt.wantCall != "" && !api.called(tt.wantCall) {
			t.Errorf("%s %s did not reach the API as %q", tt.method, tt.path, tt.wantCall)
		}
	}

	api.nextErr = Fail(http.StatusConflict, nil, i18n.T("errors.groups.off"))
	rec := do(t, srv, "POST", "/api/groups/add", `{}`, headers)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `{"error":{"key":"errors.groups.off"}}`) {
		t.Errorf("a refused add answered %d %s, want the 409 and its text", rec.Code, rec.Body)
	}
}

// TestSensitiveUploadAnswersWithAPlan: a protected entry reaches the page as
// a 409 the UI can recognise and confirm, not as a failure.
func TestSensitiveUploadAnswersWithAPlan(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	headers := map[string]string{
		"Origin":    fmt.Sprintf("http://127.0.0.1:%d", srv.Port()),
		tokenHeader: "test-token",
	}
	api.nextErr = &SensitiveError{PlanID: "plan-9", Reason: i18n.T("sensitive.concealed")}
	rec := do(t, srv, "POST", "/api/sync", `{"direction":"upload"}`, headers)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
	var body struct {
		Error  i18n.Text `json:"error"`
		Code   string    `json:"code"`
		PlanID string    `json:"plan_id"`
		Reason i18n.Text `json:"reason"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "sensitive" || body.PlanID != "plan-9" || body.Reason.Key != "sensitive.concealed" ||
		body.Error.Key != "errors.sensitive" {
		t.Errorf("body = %+v, want code, plan_id, reason and error", body)
	}

	// The confirmation carries the plan id.
	api.nextErr = nil
	rec = do(t, srv, "POST", "/api/sync", `{"direction":"upload","plan_id":"plan-9"}`, headers)
	if rec.Code != http.StatusOK {
		t.Errorf("a confirmed sync answered %d, want 200", rec.Code)
	}
}

// TestKnownGroupAnswersWithTheGroup: a pairing code for a group this device
// already holds reaches the page as a 409 that names the group.
func TestKnownGroupAnswersWithTheGroup(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	headers := map[string]string{
		"Origin":    fmt.Sprintf("http://127.0.0.1:%d", srv.Port()),
		tokenHeader: "test-token",
	}
	api.nextErr = &KnownGroupError{Group: GroupView{Ref: "ref-work", Name: "Work"}}
	rec := do(t, srv, "POST", "/api/pairing/join", `{"payload":"code"}`, headers)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
	var body struct {
		Error i18n.Text `json:"error"`
		Code  string    `json:"code"`
		Group GroupView `json:"group"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "known_group" || body.Group.Ref != "ref-work" || body.Error.Key != "errors.groups.known" {
		t.Errorf("body = %+v, want code, group and error", body)
	}
}

// The filter list and a filter test sample are larger than any other
// request; they have limits of their own.
func TestLargeFilterRequestsAreAccepted(t *testing.T) {
	t.Parallel()

	srv, api := newTestServer(t)
	headers := map[string]string{
		"Origin":    fmt.Sprintf("http://127.0.0.1:%d", srv.Port()),
		tokenHeader: "test-token",
	}
	var filters []string
	for i := range 200 {
		filters = append(filters, fmt.Sprintf(`{"id":"f%d","kind":"contains","target":"text","value":%q,"enabled":true}`, i, strings.Repeat("v", 1000)))
	}
	rec := do(t, srv, "POST", "/api/settings", `{"filters":[`+strings.Join(filters, ",")+`]}`, headers)
	if rec.Code != http.StatusOK || !api.called("settings-update") {
		t.Errorf("a full filter list answered %d, want 200", rec.Code)
	}
	rec = do(t, srv, "POST", "/api/filters/test", `{"text":"`+strings.Repeat("x", 1<<20)+`"}`, headers)
	if rec.Code != http.StatusOK || !api.called("test-filters") {
		t.Errorf("a 1 MB test sample answered %d, want 200", rec.Code)
	}
	rec = do(t, srv, "POST", "/api/sync", `{"direction":"upload","plan_id":"`+strings.Repeat("x", 100<<10)+`"}`, headers)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("an oversized sync request answered %d, want 400", rec.Code)
	}
}
