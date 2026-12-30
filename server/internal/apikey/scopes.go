package apikey

import (
	"errors"
	"slices"
)

// Scopes and roles (docs/internal/plans/admin-rest-api.md D6, D28). A scope
// names one kind of call, as area:action; each operation in
// /api/openapi.yaml requires exactly one. Destructive calls (purging and
// deleting groups) have scopes of their own, so a key that changes
// settings or limits never also gets to destroy data.
//
// The three scopes of the first release, read, tokens and admin, still work
// as bundles of the fine scopes: a key created with them keeps doing exactly
// what it did, and no more. A role is only a preset list of scopes for the
// admin page and `tpp apikey create --role`; the key stores the scopes, never
// the role, and keys never change after they are created, so a role edited
// later does not widen a key made from it.

// The fine scopes, one per kind of call.
const (
	RelayRead     = "relay:read"
	RelaySweep    = "relay:sweep"
	GroupsRead    = "groups:read"
	GroupsWrite   = "groups:write"
	GroupsPurge   = "groups:purge"
	GroupsDelete  = "groups:delete"
	TagsRead      = "tags:read"
	TagsWrite     = "tags:write"
	TokensRead    = "tokens:read"
	TokensCreate  = "tokens:create"
	TokensReveal  = "tokens:reveal"
	TokensRevoke  = "tokens:revoke"
	SettingsRead  = "settings:read"
	SettingsWrite = "settings:write"
	AuditRead     = "audit:read"
)

// The bundles of the first release.
const (
	// Read is every read scope except tokens:read and tokens:reveal: the
	// dashboard, health, groups, tags, settings and the audit log.
	Read = "read"
	// Tokens is every tokens scope.
	Tokens = "tokens"
	// Admin is everything, including scopes added later.
	Admin = "admin"
)

// Scope describes one fine scope.
type Scope struct {
	Name string

	// Area is the part of the API it belongs to, as the reference's tags
	// name them.
	Area string

	// Text says what it allows, in one sentence for a person.
	Text string

	// Destructive marks a scope whose calls delete data with no undo.
	Destructive bool
}

// Scopes lists the fine scopes, in the order they are shown.
var Scopes = []Scope{
	{Name: RelayRead, Area: "Relay", Text: "Read the dashboard and the relay's health."},
	{Name: RelaySweep, Area: "Relay", Text: "Start a sweep of expired blobs now rather than at its next run."},
	{Name: GroupsRead, Area: "Groups", Text: "List groups and read their devices and storage."},
	{Name: GroupsWrite, Area: "Groups", Text: "Rename groups and change their tag, storage limit and store."},
	{Name: GroupsPurge, Area: "Groups", Text: "Delete a group's entries or its store. The group stays.", Destructive: true},
	{Name: GroupsDelete, Area: "Groups", Text: "Delete groups, with everything in them.", Destructive: true},
	{Name: TagsRead, Area: "Tags", Text: "List tags and read their limits."},
	{Name: TagsWrite, Area: "Tags", Text: "Create, change and delete tags."},
	{Name: TokensRead, Area: "Tokens", Text: "List creation tokens and read their names, notes and status, never their links."},
	{Name: TokensCreate, Area: "Tokens", Text: "Create creation tokens; the response carries the new link once."},
	{Name: TokensReveal, Area: "Tokens", Text: "Read the link and QR code of an existing creation token, which create a group."},
	{Name: TokensRevoke, Area: "Tokens", Text: "Revoke unused creation tokens."},
	{Name: SettingsRead, Area: "Settings", Text: "Read the relay's runtime settings."},
	{Name: SettingsWrite, Area: "Settings", Text: "Change the relay's runtime settings."},
	{Name: AuditRead, Area: "Audit", Text: "Read the audit log."},
}

// bundles are the scopes of the first release, as the fine scopes they stand
// for. Admin is not here: Allows grants it everything, so it also covers
// scopes added after this list was written.
var bundles = map[string][]string{
	Read:   {RelayRead, GroupsRead, TagsRead, SettingsRead, AuditRead},
	Tokens: {TokensRead, TokensCreate, TokensReveal, TokensRevoke},
}

// Bundles lists the scopes of the first release, in the order they are shown.
var Bundles = []string{Read, Tokens, Admin}

// Role is a preset list of scopes for a common kind of key.
type Role struct {
	Name   string
	Label  string
	Text   string
	Scopes []string
}

// Roles lists the presets, from the least access to the most.
var Roles = []Role{
	{
		Name: "monitor", Label: "Monitor",
		Text:   "Uptime and metrics checks: the dashboard, health and the audit log.",
		Scopes: []string{RelayRead, AuditRead},
	},
	{
		Name: "auditor", Label: "Auditor",
		Text:   "Read everything, except the links of creation tokens.",
		Scopes: []string{RelayRead, GroupsRead, TagsRead, TokensRead, SettingsRead, AuditRead},
	},
	{
		Name: "onboarding", Label: "Onboarding",
		Text:   "Hand out creation tokens: create, list, show and revoke them.",
		Scopes: []string{TagsRead, TokensRead, TokensCreate, TokensReveal, TokensRevoke},
	},
	{
		Name: "group-operator", Label: "Group operator",
		Text:   "Change groups' names, tags, limits and stores. Cannot delete anything.",
		Scopes: []string{GroupsRead, GroupsWrite, TagsRead},
	},
	{
		Name: "maintenance", Label: "Maintenance",
		Text:   "Cleanup jobs: sweep blobs and purge groups' entries and stores.",
		Scopes: []string{RelayRead, RelaySweep, GroupsRead, GroupsPurge},
	},
	{
		Name: "admin", Label: "Full admin",
		Text:   "Everything, including deleting groups and changing settings.",
		Scopes: []string{Admin},
	},
}

// ErrRole is returned for a role that does not exist.
var ErrRole = errors.New("unknown role; `tpp apikey help` lists them")

// RoleScopes returns the scopes of the role called name.
func RoleScopes(name string) ([]string, error) {
	for _, r := range Roles {
		if r.Name == name {
			return slices.Clone(r.Scopes), nil
		}
	}
	return nil, ErrRole
}

// RoleOf returns the name of the role whose scopes are exactly have, or ""
// when there is none.
func RoleOf(have []string) string {
	for _, r := range Roles {
		if sameSet(r.Scopes, have) {
			return r.Name
		}
	}
	return ""
}

func sameSet(a, b []string) bool {
	for _, s := range a {
		if !slices.Contains(b, s) {
			return false
		}
	}
	for _, s := range b {
		if !slices.Contains(a, s) {
			return false
		}
	}
	return true
}

// known reports whether name is a scope a key can hold.
func known(name string) bool {
	return slices.Contains(Bundles, name) || slices.ContainsFunc(Scopes, func(s Scope) bool { return s.Name == name })
}

// Allows reports whether a key holding have may make a call that requires
// need.
func Allows(have []string, need string) bool {
	for _, h := range have {
		if h == need || h == Admin || slices.Contains(bundles[h], need) {
			return true
		}
	}
	return false
}

// CheckScopes checks a set of scopes, fine or bundles, and returns it
// without duplicates: bundles first, then fine scopes, each in the order
// they are listed.
func CheckScopes(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, ErrScope
	}
	for _, s := range in {
		if !known(s) {
			return nil, ErrScope
		}
	}
	out := make([]string, 0, len(in))
	for _, s := range Bundles {
		if slices.Contains(in, s) {
			out = append(out, s)
		}
	}
	for _, s := range Scopes {
		if slices.Contains(in, s.Name) {
			out = append(out, s.Name)
		}
	}
	return out, nil
}
