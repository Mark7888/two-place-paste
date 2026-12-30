package oslocale

import (
	"slices"
	"testing"
)

func TestFromEnv(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{"nothing set", nil, nil},
		{"LANG", map[string]string{"LANG": "hu_HU.UTF-8"}, []string{"hu-HU"}},
		{"modifier", map[string]string{"LANG": "de_DE@euro"}, []string{"de-DE"}},
		{"C is no language", map[string]string{"LANG": "C.UTF-8"}, nil},
		{"LC_ALL wins over LANG", map[string]string{"LC_ALL": "C", "LANG": "hu_HU"}, nil},
		{"LANGUAGE is a list", map[string]string{"LANGUAGE": "hu:de_AT", "LANG": "en_US.UTF-8"}, []string{"hu", "de-AT", "en-US"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := fromEnv(func(k string) string { return tt.env[k] })
			if !slices.Equal(got, tt.want) {
				t.Errorf("fromEnv() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestPreferred runs the real call of the system the test runs on: it must
// answer with usable tags or with nothing, never an empty one.
func TestPreferred(t *testing.T) {
	t.Parallel()

	got := Preferred()
	t.Logf("Preferred() = %q", got)
	if slices.Contains(got, "") {
		t.Errorf("Preferred() = %q, want no empty tag", got)
	}
}
