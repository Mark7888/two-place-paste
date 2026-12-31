package i18n

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"strings"
	"time"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
)

// Text is something to show a person, before a language is picked: the key of
// a text in the catalogs, and the values that go into it.
//
// The service hands these to the UI, which words them in the app's language,
// so nothing written in Go reaches the screen. A value is raw (a byte count,
// not "1.5 MB") or another Text, for a sentence that quotes a reason.
type Text struct {
	Key    string         `json:"key"`
	Params map[string]any `json:"params,omitempty"`
}

// T is the text with the given key. The key is written out where T is called:
// a test reads the calls and checks each against the English catalog.
func T(key string) Text { return Text{Key: key} }

// With is the text with one more value.
func (t Text) With(name string, value any) Text {
	params := make(map[string]any, len(t.Params)+1)
	maps.Copy(params, t.Params)
	params[name] = value
	return Text{Key: t.Key, Params: params}
}

// IsZero reports whether there is no text.
func (t Text) IsZero() bool { return t.Key == "" }

// textError is an error that also says what to show for it.
type textError struct {
	err  error
	text Text
}

func (e *textError) Error() string { return e.err.Error() }
func (e *textError) Unwrap() error { return e.err }

// Errorf is fmt.Errorf with a text for the user. The message is still what the
// log gets.
func Errorf(text Text, format string, args ...any) error {
	return &textError{err: fmt.Errorf(format, args...), text: text}
}

// TextOf is what to show for an error: the text the outermost Errorf gave
// it, or a sentence of ours around the error's own words when it has none.
//
// Those words are English, so this is for errors made on this device. One
// that can quote the relay must be told apart before it gets here.
func TextOf(err error) Text {
	var e *textError
	if errors.As(err, &e) {
		return e.text
	}
	return T("errors.unexpected").With("detail", err.Error())
}

// placeholder is a value's place in a text: {{name}}, or {{name, format}}.
var placeholder = regexp.MustCompile(`\{\{\s*(\w+)\s*(?:,\s*(\w+)\s*)?\}\}`)

// Render is a text in one language, for the places that are not the UI's
// page: the tray's menu and the system's notifications. It does as much of
// what i18next does as those need: {{name}}, {{size, bytes}}, and the _one,
// _other and further forms picked by {{count}}.
//
// A text the language lacks is English, and a key no catalog has is returned
// as it is.
func (c *Catalogs) Render(tag string, t Text) string {
	if t.IsZero() {
		return ""
	}
	lang, text := c.lookup(tag, t)
	if text == "" {
		return t.Key
	}
	// One pass, so a value holding {{…}} is shown and not filled in.
	return placeholder.ReplaceAllStringFunc(text, func(m string) string {
		parts := placeholder.FindStringSubmatch(m)
		v, ok := t.Params[parts[1]]
		if !ok {
			return m
		}
		return c.value(lang, v, parts[2])
	})
}

// lookup finds a text and the language it is in: the one asked for, or
// English. An empty text is one nobody has translated yet.
func (c *Catalogs) lookup(tag string, t Text) (string, string) {
	for _, lang := range []string{tag, English} {
		texts := c.texts[lang]
		if n, ok := integer(t.Params["count"]); ok {
			if s := texts[t.Key+"_"+pluralForm(lang, n)]; s != "" {
				return lang, s
			}
			if s := texts[t.Key+"_other"]; s != "" {
				return lang, s
			}
		}
		if s := texts[t.Key]; s != "" {
			return lang, s
		}
	}
	return English, ""
}

func (c *Catalogs) value(lang string, v any, format string) string {
	switch v := v.(type) {
	case Text:
		return c.Render(lang, v)
	case []Text:
		items := make([]string, 0, len(v))
		for _, t := range v {
			items = append(items, c.Render(lang, t))
		}
		return strings.Join(items, ", ")
	case time.Time:
		return v.Local().Format("15:04")
	}
	if n, ok := integer(v); ok && format == "bytes" {
		return c.bytes(lang, n)
	}
	return fmt.Sprint(v)
}

// bytes is a size as the UI's format.ts words it.
func (c *Catalogs) bytes(lang string, n int64) string {
	const kb, mb, gb = 1 << 10, 1 << 20, 1 << 30
	key, value, digits := "units.bytes", float64(n), 0
	switch {
	case n >= gb:
		key, value, digits = "units.gigabytes", float64(n)/gb, 1
	case n >= mb:
		key, value, digits = "units.megabytes", float64(n)/mb, 1
	case n >= kb:
		key, value, digits = "units.kilobytes", float64(n)/kb, 1
	}
	p := message.NewPrinter(language.Make(lang))
	return c.Render(lang, T(key).With("n", p.Sprint(number.Decimal(value, number.Scale(digits)))))
}

func integer(v any) (int64, bool) {
	switch v := v.(type) {
	case int:
		return int64(v), true
	case int64:
		return v, true
	case uint64:
		return int64(min(v, math.MaxInt64)), true
	}
	return 0, false
}

// pluralForm is the ending i18next gives a key for a count: "one", "other",
// and what else the language has.
func pluralForm(lang string, n int64) string {
	if n < 0 {
		n = -n
	}
	// MatchPlural takes the number modulo 10,000,000, which is all any
	// language's rules look at.
	switch plural.Cardinal.MatchPlural(language.Make(lang), int(n%10_000_000), 0, 0, 0, 0) {
	case plural.Zero:
		return "zero"
	case plural.One:
		return "one"
	case plural.Two:
		return "two"
	case plural.Few:
		return "few"
	case plural.Many:
		return "many"
	}
	return "other"
}

// flatten turns a catalog's nested objects into dotted keys, as i18next reads
// them.
func flatten(prefix string, node map[string]any, out map[string]string) {
	for k, v := range node {
		switch v := v.(type) {
		case string:
			out[prefix+k] = v
		case map[string]any:
			flatten(prefix+k+".", v, out)
		}
	}
}
