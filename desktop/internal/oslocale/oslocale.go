// Package oslocale asks the operating system which languages its user prefers
// (docs/internal/plans/localization.md, D10).
//
// The service asks rather than the UI: the UI runs in a browser, whose own
// language may differ from the system's.
package oslocale

import "strings"

// Preferred lists the user's languages as BCP 47 tags, most preferred first.
// It is empty when the system does not say.
func Preferred() []string { return preferred() }

// fromEnv reads the POSIX locale variables, in the order gettext gives them.
func fromEnv(getenv func(string) string) []string {
	var tags []string
	add := func(locale string) {
		// hu_HU.UTF-8@euro: the encoding and the modifier say nothing about
		// the language.
		locale, _, _ = strings.Cut(locale, ".")
		locale, _, _ = strings.Cut(locale, "@")
		if locale == "" || locale == "C" || locale == "POSIX" {
			return
		}
		tags = append(tags, strings.ReplaceAll(locale, "_", "-"))
	}
	for _, l := range strings.Split(getenv("LANGUAGE"), ":") {
		add(l)
	}
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := getenv(name); v != "" {
			add(v)
			break
		}
	}
	return tags
}
