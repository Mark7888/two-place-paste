package apikey_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/Mark7888/two-place-paste/server/internal/apikey"
)

func TestAllows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		have []string
		need string
		want bool
	}{
		{"exact scope", []string{"groups:write"}, "groups:write", true},
		{"other scope of the area", []string{"groups:write"}, "groups:delete", false},
		{"one of several", []string{"tags:read", "groups:purge"}, "groups:purge", true},
		{"admin, any scope", []string{"admin"}, "groups:delete", true},
		{"admin, a scope added later", []string{"admin"}, "blobs:read", true},
		{"read, a read scope", []string{"read"}, "audit:read", true},
		{"read, not token metadata", []string{"read"}, "tokens:read", false},
		{"read, not token links", []string{"read"}, "tokens:reveal", false},
		{"read, no writes", []string{"read"}, "settings:write", false},
		{"tokens, a link", []string{"tokens"}, "tokens:reveal", true},
		{"tokens, not groups", []string{"tokens"}, "groups:read", false},
		{"read and tokens, a token link", []string{"read", "tokens"}, "tokens:reveal", true},
		{"a bundle needed by name", []string{"admin"}, "read", true},
		{"nothing", nil, "relay:read", false},
		{"unknown scope held", []string{"everything"}, "relay:read", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := apikey.Allows(tt.have, tt.need); got != tt.want {
				t.Errorf("Allows(%v, %q) = %v, want %v", tt.have, tt.need, got, tt.want)
			}
		})
	}
}

func TestCheckScopes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      []string
		want    []string
		wantErr error
	}{
		{"fine scopes in list order", []string{"audit:read", "groups:read", "audit:read"}, []string{"groups:read", "audit:read"}, nil},
		{"bundles first", []string{"tags:write", "admin", "read"}, []string{"read", "admin", "tags:write"}, nil},
		{"empty", nil, nil, apikey.ErrScope},
		{"unknown", []string{"groups:read", "groups:everything"}, nil, apikey.ErrScope},
		{"role name is not a scope", []string{"monitor"}, nil, apikey.ErrScope},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := apikey.CheckScopes(tt.in)
			if !errors.Is(err, tt.wantErr) || !slices.Equal(got, tt.want) {
				t.Errorf("CheckScopes(%v) = %v, %v; want %v, %v", tt.in, got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestRoles(t *testing.T) {
	t.Parallel()

	names := map[string]bool{}
	for _, r := range apikey.Roles {
		if names[r.Name] {
			t.Errorf("role %q is listed twice", r.Name)
		}
		names[r.Name] = true
		if r.Label == "" || r.Text == "" {
			t.Errorf("role %q has no label or text", r.Name)
		}
		got, err := apikey.CheckScopes(r.Scopes)
		if err != nil {
			t.Errorf("role %q: CheckScopes(%v) error = %v", r.Name, r.Scopes, err)
		}
		if !slices.Equal(got, r.Scopes) {
			t.Errorf("role %q scopes = %v, want them in list order: %v", r.Name, r.Scopes, got)
		}
		if scopes, err := apikey.RoleScopes(r.Name); err != nil || !slices.Equal(scopes, r.Scopes) {
			t.Errorf("RoleScopes(%q) = %v, %v; want %v", r.Name, scopes, err, r.Scopes)
		}
		// Reversed, so RoleOf is shown not to depend on the order.
		reversed := slices.Clone(r.Scopes)
		slices.Reverse(reversed)
		if got := apikey.RoleOf(reversed); got != r.Name {
			t.Errorf("RoleOf(%v) = %q, want %q", r.Scopes, got, r.Name)
		}
	}
	if _, err := apikey.RoleScopes("root"); !errors.Is(err, apikey.ErrRole) {
		t.Errorf("RoleScopes(unknown) error = %v, want %v", err, apikey.ErrRole)
	}
	for _, in := range [][]string{nil, {"read"}, {"relay:read"}, {"relay:read", "audit:read", "tags:read"}} {
		if got := apikey.RoleOf(in); got != "" {
			t.Errorf("RoleOf(%v) = %q, want none", in, got)
		}
	}
}
