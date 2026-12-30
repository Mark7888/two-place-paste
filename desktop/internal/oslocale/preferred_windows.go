package oslocale

import "golang.org/x/sys/windows"

// preferred returns the display languages of the signed-in user. A failure
// means only that the first-run setup starts in English.
func preferred() []string {
	tags, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		return nil
	}
	return tags
}
