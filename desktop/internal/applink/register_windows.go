package applink

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"

	"github.com/Mark7888/two-place-paste/pkg/tppclient"
)

// classKey is where a user's own URL schemes live. HKEY_CURRENT_USER for the
// reason the login item is there (internal/autostart): it needs no
// administrator, and it is this user's app.
//
// The uninstaller removes it (packaging/windows/installer.nsi).
const classKey = `Software\Classes\` + tppclient.AppScheme

func register(exe string) error { return registerAt(classKey, exe) }

// command is what Windows runs for a link. installer.nsi compares against the
// same text.
func command(exe string) string { return `"` + exe + `" "%1"` }

// registerAt writes the scheme's key at path, touching only what differs.
// The program may have been moved since the last start, so the whole key is
// checked and not only whether it exists.
func registerAt(path, exe string) error {
	for _, v := range []struct{ key, name, value string }{
		{path, "", "URL:TwoPlacePaste"},
		// Its presence is what marks the key as a URL scheme.
		{path, "URL Protocol", ""},
		{path + `\DefaultIcon`, "", exe + ",0"},
		{path + `\shell\open\command`, "", command(exe)},
	} {
		if err := setString(v.key, v.name, v.value); err != nil {
			return err
		}
	}
	return nil
}

func setString(path, name, value string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("applink: open HKCU\\%s: %w", path, err)
	}
	defer func() { _ = k.Close() }()

	switch got, _, err := k.GetStringValue(name); {
	case err == nil && got == value:
		return nil
	case err != nil && !errors.Is(err, registry.ErrNotExist) && !errors.Is(err, registry.ErrUnexpectedType):
		return fmt.Errorf("applink: read HKCU\\%s: %w", path, err)
	}
	if err := k.SetStringValue(name, value); err != nil {
		return fmt.Errorf("applink: write HKCU\\%s: %w", path, err)
	}
	return nil
}
