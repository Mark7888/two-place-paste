package localui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
)

// maxRequestBytes bounds a request body. Nothing the UI sends is large: the
// biggest is a pairing payload.
const maxRequestBytes = 64 << 10

// StatusError lets the service choose an HTTP status for a failure the user
// caused — a malformed creation URL, an expired pairing token — so the UI can
// tell "you typed something wrong" from "the service broke".
//
// Text is what the user is shown, in their language. Err is the cause, for
// the log.
type StatusError struct {
	Code int
	Text i18n.Text
	Err  error
}

// Error is for the log: the text's key and the cause, without the text's
// values, which may be the user's own words.
func (e *StatusError) Error() string {
	if e.Err == nil {
		return e.Text.Key
	}
	return fmt.Sprintf("%s: %v", e.Text.Key, e.Err)
}

func (e *StatusError) Unwrap() error { return e.Err }

// Fail builds a StatusError.
func Fail(code int, err error, text i18n.Text) *StatusError {
	return &StatusError{Code: code, Text: text, Err: err}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.api.Status(r.Context()))
}

func (s *Server) handleDismissSkipped(w http.ResponseWriter, r *http.Request) {
	s.api.DismissSkipped(r.Context())
	writeJSON(w, http.StatusOK, s.api.Status(r.Context()))
}

func (s *Server) handleDismissSpace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Banner string `json:"banner"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := s.api.DismissSpace(r.Context(), body.Banner); err != nil {
		s.fail(w, r, "close the notice", err)
		return
	}
	writeJSON(w, http.StatusOK, s.api.Status(r.Context()))
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	var body SyncRequest
	if !decode(w, r, &body) {
		return
	}
	if body.Direction == "" {
		body.Direction = DirectionAuto
	}
	switch body.Direction {
	case DirectionAuto, DirectionUpload, DirectionDownload:
	default:
		writeError(w, http.StatusBadRequest, "unknown sync direction")
		return
	}
	res, err := s.api.Sync(r.Context(), body)
	if err != nil {
		s.fail(w, r, "sync", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleExportFilters(w http.ResponseWriter, r *http.Request) {
	var req FilterExportRequest
	if !decode(w, r, &req) {
		return
	}
	if req.To != "clipboard" && req.To != "store" {
		writeError(w, http.StatusBadRequest, `to must be "clipboard" or "store"`)
		return
	}
	res, err := s.api.ExportFilters(r.Context(), req)
	if err != nil {
		// The store's duplicate answer, with the items it duplicates.
		s.storeFail(w, r, "export the filters", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCheckFilterImport(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.api.CheckFilterImport(r.Context()))
}

func (s *Server) handlePreviewFilterImport(w http.ResponseWriter, r *http.Request) {
	var draft FilterImportDraft
	if !decodeLimit(w, r, &draft, maxSettingsBytes) {
		return
	}
	res, err := s.api.PreviewFilterImport(r.Context(), draft)
	if err != nil {
		s.fail(w, r, "read the filter export", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSetPaused(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paused bool `json:"paused"`
	}
	if !decode(w, r, &body) {
		return
	}
	writeJSON(w, http.StatusOK, s.api.SetPaused(r.Context(), body.Paused))
}

func (s *Server) handleRevealClipboard(w http.ResponseWriter, r *http.Request) {
	res, err := s.api.RevealClipboard(r.Context())
	if err != nil {
		s.fail(w, r, "read the clipboard", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// maxFilterTestBytes bounds a filter test: a sample of up to a mebibyte and
// a full draft of filters. Larger than every other request, because a sample
// the user pastes may be a whole document.
const maxFilterTestBytes = 1<<20 + 512<<10

func (s *Server) handleTestFilters(w http.ResponseWriter, r *http.Request) {
	var body FilterTest
	if !decodeLimit(w, r, &body, maxFilterTestBytes) {
		return
	}
	res, err := s.api.TestFilters(r.Context(), body)
	if err != nil {
		s.fail(w, r, "test the filters", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	q := HistoryQuery{}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			writeError(w, http.StatusBadRequest, "limit must be a number")
			return
		}
		q.Limit = uint32(n)
	}
	if v := r.URL.Query().Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "before must be an RFC 3339 timestamp")
			return
		}
		q.Before = t
	}
	page, err := s.api.History(r.Context(), q)
	if err != nil {
		s.fail(w, r, "list history", err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleCopyEntry(w http.ResponseWriter, r *http.Request) {
	var body struct {
		EntryID string `json:"entry_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.EntryID == "" {
		writeError(w, http.StatusBadRequest, "entry_id is required")
		return
	}
	res, err := s.api.CopyEntry(r.Context(), body.EntryID)
	if err != nil {
		s.fail(w, r, "copy an entry", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleEntryPreview renders one entry for a look. It is a POST because it
// decrypts a body, which is not a thing to put behind a URL a browser may
// prefetch, revisit or keep in history.
func (s *Server) handleEntryPreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		EntryID string `json:"entry_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.EntryID == "" {
		writeError(w, http.StatusBadRequest, "entry_id is required")
		return
	}
	view, err := s.api.EntryPreview(r.Context(), body.EntryID)
	if err != nil {
		s.fail(w, r, "preview an entry", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleEntryContent sends the decrypted bytes of an audio or video entry for
// the page to play from a blob. A POST for the same reason as a preview, and
// with the token in a header like every other call: a media element could
// fetch a URL on its own, but only by putting what unlocks it in that URL.
//
// The response is never something the browser will treat as a page: its type
// is the preview table's, sniffing is off, it is marked as an attachment, and
// its own CSP sandboxes it with nothing allowed.
func (s *Server) handleEntryContent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		EntryID string `json:"entry_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.EntryID == "" {
		writeError(w, http.StatusBadRequest, "entry_id is required")
		return
	}
	content, err := s.api.EntryContent(r.Context(), body.EntryID)
	if err != nil {
		s.fail(w, r, "play an entry", err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", content.ContentType)
	h.Set("Content-Length", strconv.Itoa(len(content.Body)))
	h.Set("Content-Disposition", "attachment")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content.Body)
}

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	roster, err := s.api.Devices(r.Context())
	if err != nil {
		s.fail(w, r, "list devices", err)
		return
	}
	writeJSON(w, http.StatusOK, roster)
}

func (s *Server) handlePrepareRevoke(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeviceID string `json:"device_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.DeviceID == "" {
		writeError(w, http.StatusBadRequest, "device_id is required")
		return
	}
	plan, err := s.api.PrepareRevoke(r.Context(), body.DeviceID)
	if err != nil {
		s.fail(w, r, "prepare a revocation", err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleConfirmRevoke(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PlanID string `json:"plan_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.PlanID == "" {
		// SPEC §3.3 step 2: there is no confirmation without the roster the
		// plan carries, so there is no endpoint that takes a device id here.
		writeError(w, http.StatusBadRequest, "plan_id is required")
		return
	}
	roster, err := s.api.ConfirmRevoke(r.Context(), body.PlanID)
	if err != nil {
		s.fail(w, r, "confirm a revocation", err)
		return
	}
	writeJSON(w, http.StatusOK, roster)
}

func (s *Server) handleStartPairing(w http.ResponseWriter, r *http.Request) {
	inv, err := s.api.StartPairing(r.Context())
	if err != nil {
		s.fail(w, r, "start pairing", err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *Server) handleJoinPairing(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Payload string `json:"payload"`
		Again   bool   `json:"again"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Payload == "" {
		writeError(w, http.StatusBadRequest, "payload is required")
		return
	}
	if err := s.api.JoinPairing(r.Context(), body.Payload, body.Again); err != nil {
		s.fail(w, r, "join a pairing", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleStartOffer shows a code for a member to accept. serverURL is the one
// thing the user has to supply in this direction: a device with no group has
// no relay URL either.
func (s *Server) handleStartOffer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ServerURL string `json:"server_url"`
	}
	if !decode(w, r, &body) {
		return
	}
	view, err := s.api.StartOffer(r.Context(), body.ServerURL)
	if err != nil {
		s.fail(w, r, "show a pairing code", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleConfirmJoin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PlanID string `json:"plan_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.PlanID == "" {
		// Confirming hands over the group key, so the confirmation dialog's
		// plan id is the only way in (SPEC §3.2 step 4).
		writeError(w, http.StatusBadRequest, "plan_id is required")
		return
	}
	device, err := s.api.ConfirmJoin(r.Context(), body.PlanID)
	if err != nil {
		s.fail(w, r, "admit that device", err)
		return
	}
	writeJSON(w, http.StatusOK, device)
}

func (s *Server) handleRejectJoin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PlanID string `json:"plan_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.PlanID == "" {
		writeError(w, http.StatusBadRequest, "plan_id is required")
		return
	}
	if err := s.api.RejectJoin(r.Context(), body.PlanID); err != nil {
		s.fail(w, r, "turn that device down", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleCancelOffer(w http.ResponseWriter, r *http.Request) {
	if err := s.api.CancelOffer(r.Context()); err != nil {
		s.fail(w, r, "withdraw that pairing code", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePrepareAcceptOffer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Code == "" {
		writeError(w, http.StatusBadRequest, "code is required")
		return
	}
	plan, err := s.api.PrepareAcceptOffer(r.Context(), body.Code)
	if err != nil {
		s.fail(w, r, "read that pairing code", err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleConfirmAcceptOffer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PlanID string `json:"plan_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.PlanID == "" {
		// Accepting hands over the group key, so there is no endpoint here
		// that takes a code: the confirmation dialog's plan id is the only way
		// in (docs/internal/plans/joiner-emitted-pairing.md §5).
		writeError(w, http.StatusBadRequest, "plan_id is required")
		return
	}
	device, err := s.api.ConfirmAcceptOffer(r.Context(), body.PlanID)
	if err != nil {
		s.fail(w, r, "admit that device", err)
		return
	}
	writeJSON(w, http.StatusOK, device)
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CreationURL string `json:"creation_url"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.CreationURL == "" {
		writeError(w, http.StatusBadRequest, "creation_url is required")
		return
	}
	if err := s.api.CreateGroup(r.Context(), body.CreationURL); err != nil {
		s.fail(w, r, "create a group", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleForget deletes this device's group keys. It takes no body: there is
// nothing to name — a device holds one group key at a time — and the
// confirmation belongs to the screen, which is the only place that can tell
// the user what is and is not removed by it.
func (s *Server) handleForget(w http.ResponseWriter, r *http.Request) {
	if err := s.api.Forget(r.Context()); err != nil {
		s.fail(w, r, "leave the group", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGroups(w http.ResponseWriter, r *http.Request) {
	view, err := s.api.Groups(r.Context())
	if err != nil {
		s.fail(w, r, "list the groups", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// groupRef is the body of the switch and remove routes. A group is named by
// its ref, never by its id (GroupsView).
type groupRef struct {
	Ref string `json:"ref"`
}

func (s *Server) handleSwitchGroup(w http.ResponseWriter, r *http.Request) {
	var body groupRef
	if !decode(w, r, &body) {
		return
	}
	if body.Ref == "" {
		writeError(w, http.StatusBadRequest, "ref is required")
		return
	}
	view, err := s.api.SwitchGroup(r.Context(), body.Ref)
	if err != nil {
		s.fail(w, r, "switch groups", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleAddGroup takes no body: it sets aside whichever group is active.
func (s *Server) handleAddGroup(w http.ResponseWriter, r *http.Request) {
	view, err := s.api.AddGroup(r.Context())
	if err != nil {
		s.fail(w, r, "set the group aside", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleRemoveGroup(w http.ResponseWriter, r *http.Request) {
	var body groupRef
	if !decode(w, r, &body) {
		return
	}
	if body.Ref == "" {
		writeError(w, http.StatusBadRequest, "ref is required")
		return
	}
	view, err := s.api.RemoveGroup(r.Context(), body.Ref)
	if err != nil {
		s.fail(w, r, "remove the group", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.api.Settings(r.Context()))
}

// maxSettingsBytes bounds a settings update, which may carry the whole
// filter list: up to 200 filters of a kibibyte each, JSON-escaped.
const maxSettingsBytes = 1 << 20

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var patch SettingsPatch
	if !decodeLimit(w, r, &patch, maxSettingsBytes) {
		return
	}
	view, err := s.api.UpdateSettings(r.Context(), patch)
	if err != nil {
		s.fail(w, r, "update settings", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// updatesOff answers an update route on a build without an updater.
func (s *Server) updatesOff(w http.ResponseWriter) bool {
	if s.updates == nil {
		writeError(w, http.StatusNotImplemented, "this build has no updater")
		return true
	}
	return false
}

func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if s.updatesOff(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.updates.UpdateStatus(r.Context()))
}

func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	if s.updatesOff(w) {
		return
	}
	view, err := s.updates.CheckUpdate(r.Context())
	if err != nil {
		s.fail(w, r, "check for updates", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleInstallUpdate(w http.ResponseWriter, r *http.Request) {
	if s.updatesOff(w) {
		return
	}
	var req InstallRequest
	if !decode(w, r, &req) {
		return
	}
	view, err := s.updates.InstallUpdate(r.Context(), req)
	if err != nil {
		s.fail(w, r, "install the update", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleRollbackUpdate(w http.ResponseWriter, r *http.Request) {
	if s.updatesOff(w) {
		return
	}
	view, err := s.updates.RollbackUpdate(r.Context())
	if err != nil {
		s.fail(w, r, "roll back", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSetUpdateToken(w http.ResponseWriter, r *http.Request) {
	if s.updatesOff(w) {
		return
	}
	var req TokenRequest
	if !decode(w, r, &req) {
		return
	}
	view, err := s.updates.SetUpdateToken(r.Context(), req.Token)
	if err != nil {
		s.fail(w, r, "store the token", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleDeleteUpdateToken(w http.ResponseWriter, r *http.Request) {
	if s.updatesOff(w) {
		return
	}
	view, err := s.updates.DeleteUpdateToken(r.Context())
	if err != nil {
		s.fail(w, r, "remove the token", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// fail turns a service error into a response. A StatusError carries the status
// and a text meant for a person; anything else is a bug and is reported as
// one, with the detail going to the log rather than to the page.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, op string, err error) {
	// A protected entry is a question for the user, not a failure: the UI
	// asks "push anyway?" and confirms with the plan id.
	var sens *SensitiveError
	if errors.As(err, &sens) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":   i18n.T("errors.sensitive"),
			"code":    "sensitive",
			"plan_id": sens.PlanID,
			"reason":  sens.Reason,
		})
		return
	}
	// So is a group this device already has: switch to it, or join again.
	var known *KnownGroupError
	if errors.As(err, &known) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": i18n.T("errors.groups.known"),
			"code":  "known_group",
			"group": known.Group,
		})
		return
	}
	var se *StatusError
	if errors.As(err, &se) {
		s.logger.WarnContext(r.Context(), "a request could not be completed", "op", op, "error", err)
		writeText(w, se.Code, se.Text)
		return
	}
	s.logger.ErrorContext(r.Context(), "a request failed", "op", op, "error", err)
	writeText(w, http.StatusInternalServerError, i18n.T("errors.internal"))
}

func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	return decodeLimit(w, r, out, maxRequestBytes)
}

func decodeLimit(w http.ResponseWriter, r *http.Request, out any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		writeError(w, http.StatusBadRequest, "the request body is not the JSON this endpoint expects")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

// writeError refuses a request the app's own page never makes: a missing
// field, a wrong Origin. msg is for whoever wrote the request, so it is
// English in every language, inside a sentence that is not.
func writeError(w http.ResponseWriter, code int, msg string) {
	writeText(w, code, i18n.T("errors.badRequest").With("detail", msg))
}

// writeText answers with a text for the user as the error.
func writeText(w http.ResponseWriter, code int, text i18n.Text) {
	writeJSON(w, code, map[string]i18n.Text{"error": text})
}
