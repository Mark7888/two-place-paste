package update

import "testing"

func TestKnownBundleID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		id   string
		want bool
	}{
		{"com.twoplacepaste.desktop", true},
		{"com.mark7888.twoplacepaste.desktop", true},
		{"com.example.desktop", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := knownBundleID(tt.id); got != tt.want {
			t.Errorf("knownBundleID(%q) = %v, want %v", tt.id, got, tt.want)
		}
	}
}
