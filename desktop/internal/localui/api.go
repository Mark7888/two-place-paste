package localui

import "context"

// API is everything the UI can ask the service to do. It is declared here,
// where it is consumed, so this package can be tested against a stub with no
// relay, no clipboard and no keystore in sight.
type API interface {
	// Status is the sync screen's model.
	Status(ctx context.Context) Status

	// Sync moves the latest entry in one direction (SPEC §6). An upload of
	// a sensitive clipboard fails with a *SensitiveError until it is
	// confirmed with the error's plan id.
	Sync(ctx context.Context, req SyncRequest) (SyncResult, error)

	// SetPaused pauses both automatic directions for a few minutes, or
	// resumes them.
	SetPaused(ctx context.Context, paused bool) PauseView

	// RevealClipboard returns the preview of a clipboard the status masked
	// as sensitive. It is only called when the user asks to see it.
	RevealClipboard(ctx context.Context) (ClipboardReveal, error)

	// TestFilters reports which detectors and filters match a sample, for the
	// filter editor.
	TestFilters(ctx context.Context, t FilterTest) (FilterTestResult, error)

	// ExportFilters exports saved filters to the clipboard, marked private,
	// or straight into the store.
	ExportFilters(ctx context.Context, req FilterExportRequest) (FilterExportResult, error)

	// CheckFilterImport says whether the clipboard holds a filter export.
	CheckFilterImport(ctx context.Context) FilterImportCheck

	// PreviewFilterImport compares the clipboard's export — or a store
	// item's, when the draft names one — with the editor's draft. It changes
	// nothing: the editor applies the rows the user ticks.
	PreviewFilterImport(ctx context.Context, draft FilterImportDraft) (FilterImportPlan, error)

	// DismissSkipped clears the skipped-transfer notice (Status.Skipped).
	DismissSkipped(ctx context.Context)

	// DismissSpace closes one out-of-space banner or the popup
	// (Status.Space), named by a SpaceBanner* constant, until it is next
	// triggered. An unknown name is an error.
	DismissSpace(ctx context.Context, banner string) error

	// History lists entry metadata. It is only ever pulled, never pushed.
	History(ctx context.Context, q HistoryQuery) (HistoryPage, error)

	// CopyEntry fetches one entry, decrypts it and puts it on the local
	// clipboard — what a history browser does when the user picks an entry.
	CopyEntry(ctx context.Context, entryID string) (SyncResult, error)

	// EntryPreview decrypts one entry and renders it for display only. It
	// never touches the clipboard — that is CopyEntry's job, and keeping the
	// two apart is what lets a user look at an entry without replacing what
	// they have copied.
	EntryPreview(ctx context.Context, entryID string) (EntryPreview, error)
	// EntryContent decrypts one audio or video entry and returns its bytes,
	// for the page to play. It refuses every other kind of entry: it is not
	// a way to download any decrypted file.
	EntryContent(ctx context.Context, entryID string) (EntryContent, error)

	// Devices returns the group roster (SPEC §3.3 step 1).
	Devices(ctx context.Context) (RosterView, error)

	// PrepareRevoke gathers what the confirmation dialog must show and
	// changes nothing.
	PrepareRevoke(ctx context.Context, deviceID string) (RevokePlan, error)

	// ConfirmRevoke carries out a plan the user confirmed.
	ConfirmRevoke(ctx context.Context, planID string) (RosterView, error)

	// StartPairing mints a pairing token and returns the payload to show.
	StartPairing(ctx context.Context) (Invite, error)

	// JoinPairing joins a group with a payload pasted from another device. A
	// group this device already holds, set aside, is refused with a
	// *KnownGroupError unless again is set, the user's answer to it.
	JoinPairing(ctx context.Context, payload string, again bool) error

	// ConfirmJoin hands the group key to a device asking to join with one of
	// this device's invitations (Status.JoinRequests). It is the only way a
	// device is admitted through an invitation.
	ConfirmJoin(ctx context.Context, planID string) (DeviceView, error)

	// RejectJoin turns a join request down. The device gets nothing.
	RejectJoin(ctx context.Context, planID string) error

	// StartOffer shows a code for a member of some group to accept, which is
	// how a device with no group key pairs when it is the one with a screen
	// the user is looking at (docs/internal/plans/joiner-emitted-pairing.md).
	StartOffer(ctx context.Context, serverURL string) (OfferView, error)

	// CancelOffer withdraws the offer this device is showing.
	CancelOffer(ctx context.Context) error

	// PrepareAcceptOffer decodes an offer and returns what the confirmation
	// dialog must show. It changes nothing.
	PrepareAcceptOffer(ctx context.Context, code string) (OfferPlan, error)

	// ConfirmAcceptOffer admits the device a plan describes. It is the only
	// way a device is admitted this way.
	ConfirmAcceptOffer(ctx context.Context, planID string) (DeviceView, error)

	// CreateGroup turns an admin creation URL into a group (SPEC §3.1).
	CreateGroup(ctx context.Context, creationURL string) error

	// Forget disconnects this device from its group and deletes the keys it
	// held. It is local: nothing is removed from the relay, which still lists
	// this device until another one revokes it (SPEC §3.3).
	Forget(ctx context.Context) error

	// Groups lists the groups this device keeps: the active one and the
	// parked ones (/spec/crypto.md §10.1). It and the three below refuse
	// while "Keep several groups" is off.
	Groups(ctx context.Context) (GroupsView, error)

	// SwitchGroup makes a parked group the active one, parking the one in
	// use, and connects it.
	SwitchGroup(ctx context.Context, ref string) (GroupsView, error)

	// AddGroup parks the active group and leaves the device ready to create
	// a group or pair into one.
	AddGroup(ctx context.Context) (GroupsView, error)

	// RemoveGroup deletes a parked group's keys from this device. It is
	// local, like Forget, and never applies to the active group.
	RemoveGroup(ctx context.Context, ref string) (GroupsView, error)

	// Settings returns the settings screen's model.
	Settings(ctx context.Context) SettingsView

	// UpdateSettings applies a partial change.
	UpdateSettings(ctx context.Context, p SettingsPatch) (SettingsView, error)

	// Subscribe returns a channel of events and a function that stops it. The
	// channel is closed when the subscription ends.
	Subscribe() (<-chan Event, func())
}

// UpdateAPI is the updater, as the UI drives it
// (docs/internal/plans/versioning-releases-and-updates.md §3). Which channel it follows
// is a setting, changed through API.UpdateSettings like any other.
type UpdateAPI interface {
	// UpdateStatus is the updates section's model.
	UpdateStatus(ctx context.Context) UpdateView

	// CheckUpdate asks the channel for its newest build.
	CheckUpdate(ctx context.Context) (UpdateView, error)

	// InstallUpdate downloads, verifies and installs the offered build, then
	// restarts the service into it. The page that asked loses its connection.
	InstallUpdate(ctx context.Context, req InstallRequest) (UpdateView, error)

	// RollbackUpdate restores the build the last update replaced.
	RollbackUpdate(ctx context.Context) (UpdateView, error)

	// SetUpdateToken checks a GitHub token and stores it for the Nightly
	// channel. The token is never sent back.
	SetUpdateToken(ctx context.Context, token string) (UpdateView, error)

	// DeleteUpdateToken removes the stored token.
	DeleteUpdateToken(ctx context.Context) (UpdateView, error)
}
