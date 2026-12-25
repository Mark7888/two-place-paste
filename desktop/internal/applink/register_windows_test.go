package applink

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestRegisterAtFollowsTheProgram(t *testing.T) {
	t.Parallel()
	root := fmt.Sprintf(`Software\TwoPlacePaste-test-%d`, os.Getpid())
	t.Cleanup(func() {
		for _, sub := range []string{`\shell\open\command`, `\shell\open`, `\shell`, `\DefaultIcon`, ``} {
			_ = registry.DeleteKey(registry.CURRENT_USER, root+sub)
		}
	})

	// Twice at one path, then as if the program had been moved.
	for _, exe := range []string{`C:\a b\tppdesktop.exe`, `C:\a b\tppdesktop.exe`, `D:\tppdesktop.exe`} {
		if err := registerAt(root, exe); err != nil {
			t.Fatalf("registerAt(%q) error = %v", exe, err)
		}
		for _, v := range []struct{ sub, name, want string }{
			{``, "", "URL:TwoPlacePaste"},
			{``, "URL Protocol", ""},
			{`\DefaultIcon`, "", exe + ",0"},
			{`\shell\open\command`, "", `"` + exe + `" "%1"`},
		} {
			k, err := registry.OpenKey(registry.CURRENT_USER, root+v.sub, registry.QUERY_VALUE)
			if err != nil {
				t.Fatalf("open %q: %v", v.sub, err)
			}
			got, _, err := k.GetStringValue(v.name)
			_ = k.Close()
			if err != nil || got != v.want {
				t.Errorf("%q value %q = %q, %v, want %q", v.sub, v.name, got, err, v.want)
			}
		}
	}
}
