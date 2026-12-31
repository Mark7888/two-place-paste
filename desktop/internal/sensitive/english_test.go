package sensitive

import (
	"testing"

	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
)

// english is a text as an English user reads it.
func english(t *testing.T, text i18n.Text) string {
	t.Helper()
	c, err := i18n.Load()
	if err != nil {
		t.Fatalf("i18n.Load() error = %v", err)
	}
	return c.Render(i18n.English, text)
}
