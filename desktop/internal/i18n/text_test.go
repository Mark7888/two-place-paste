package i18n

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"testing/fstest"
	"time"
)

func textCatalogs(t *testing.T) *Catalogs {
	t.Helper()
	c, err := LoadFS(fstest.MapFS{
		"l/en.json": {Data: []byte(`{
			"_meta": {"name": "English"},
			"plain": "Plain.",
			"named": "Hello {{name}} and {{ name }}.",
			"sized": "{{size, bytes}} is over {{limit, bytes}}.",
			"outer": "Failed: {{reason}}",
			"list": "Changes {{list}}.",
			"at": "Until {{until}}",
			"days_one": "{{count}} day", "days_other": "{{count}} days",
			"onlyEnglish": "English.",
			"untranslated": "Not yet.",
			"units": {"bytes": "{{n}} bytes", "kilobytes": "{{n}} KB", "megabytes": "{{n}} MB", "gigabytes": "{{n}} GB"}
		}`)},
		"l/pl.json": {Data: []byte(`{
			"_meta": {"name": "Polski"},
			"plain": "Zwykły.",
			"outer": "Błąd: {{reason}}",
			"untranslated": "",
			"days_one": "{{count}} dzień", "days_few": "{{count}} dni", "days_many": "{{count}} dni!",
			"sized": "{{size, bytes}} > {{limit, bytes}}"
		}`)},
	}, "l")
	if err != nil {
		t.Fatalf("LoadFS() error = %v", err)
	}
	return c
}

func TestRender(t *testing.T) {
	t.Parallel()

	c := textCatalogs(t)
	at := time.Date(2026, 10, 29, 14, 32, 0, 0, time.Local)
	tests := []struct {
		name string
		lang string
		text Text
		want string
	}{
		{"nothing", "en", Text{}, ""},
		{"plain", "pl", T("plain"), "Zwykły."},
		{"named", "en", T("named").With("name", "Ann"), "Hello Ann and Ann."},
		{"a value is not a template", "en", T("named").With("name", "{{size}}"), "Hello {{size}} and {{size}}."},
		{"missing value", "en", T("named"), "Hello {{name}} and {{ name }}."},
		{"bytes", "en", T("sized").With("size", 512).With("limit", int64(1536)), "512 bytes is over 1.5 KB."},
		{"large bytes", "en", T("sized").With("size", 3<<20).With("limit", int64(5)<<30), "3.0 MB is over 5.0 GB."},
		{"numbers follow the language", "pl", T("sized").With("size", 1536).With("limit", 0), "1,5 KB > 0 bytes"},
		{"nested", "pl", T("outer").With("reason", T("plain")), "Błąd: Zwykły."},
		{"nested falls back alone", "pl", T("outer").With("reason", T("onlyEnglish")), "Błąd: English."},
		{"list", "en", T("list").With("list", []Text{T("plain"), T("onlyEnglish")}), "Changes Plain., English.."},
		{"time", "en", T("at").With("until", at), "Until 14:32"},
		{"one", "en", T("days").With("count", 1), "1 day"},
		{"other", "en", T("days").With("count", 0), "0 days"},
		{"few", "pl", T("days").With("count", 3), "3 dni"},
		{"many", "pl", T("days").With("count", 5), "5 dni!"},
		{"empty is untranslated", "pl", T("untranslated"), "Not yet."},
		{"unknown language", "xx", T("plain"), "Plain."},
		{"unknown key", "en", T("no.such"), "no.such"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := c.Render(tt.lang, tt.text); got != tt.want {
				t.Errorf("Render(%q, %+v) = %q, want %q", tt.lang, tt.text, got, tt.want)
			}
		})
	}
}

func TestRenderWithoutCatalogs(t *testing.T) {
	t.Parallel()

	if got := (&Catalogs{}).Render("en", T("tray.quit")); got != "tray.quit" {
		t.Errorf("Render() = %q, want the key", got)
	}
}

func TestWithLeavesTheOriginalAlone(t *testing.T) {
	t.Parallel()

	base := T("named").With("name", "a")
	_ = base.With("name", "b")
	if got := base.Params["name"]; got != "a" {
		t.Errorf("name = %v after another With, want a", got)
	}
}

func TestTextOf(t *testing.T) {
	t.Parallel()

	cause := errors.New("disk on fire")
	worded := Errorf(T("inner"), "burn: %w", cause)
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"worded", worded, "inner"},
		{"wrapped", fmt.Errorf("save: %w", worded), "inner"},
		{"the outermost wins", Errorf(T("outer"), "save: %w", worded), "outer"},
		{"not worded", cause, "errors.unexpected"},
	}
	for _, tt := range tests {
		if got := TextOf(tt.err).Key; got != tt.want {
			t.Errorf("%s: TextOf() = %q, want %q", tt.name, got, tt.want)
		}
	}
	if got := TextOf(cause).Params["detail"]; got != "disk on fire" {
		t.Errorf("detail = %v, want the error's own words", got)
	}
	if !errors.Is(worded, cause) || worded.Error() != "burn: disk on fire" {
		t.Errorf("Errorf() = %v, want what fmt.Errorf makes, to a log and to errors.Is", worded)
	}
}

// TestTextOnTheWire is the shape desktop/ui/src/text.ts reads.
func TestTextOnTheWire(t *testing.T) {
	t.Parallel()

	b, err := json.Marshal(T("outer").With("reason", T("plain")))
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	if got, want := string(b), `{"key":"outer","params":{"reason":{"key":"plain"}}}`; got != want {
		t.Errorf("Marshal() = %s, want %s", got, want)
	}
}
