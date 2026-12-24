package applink

import (
	"strings"
	"testing"

	"github.com/Mark7888/two-place-paste/pkg/tppclient"
	tppv1 "github.com/Mark7888/two-place-paste/pkg/tppclient/protogen/tppv1"
)

func TestCode(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, link, want string }{
		{"the app's own link", tppclient.AppLink("Ab_-9"), "Ab_-9"},
		{"a slash some browsers add", "tpp://pair/#Ab9", "Ab9"},
		{"any case of scheme and host", "TPP://Pair#Ab9", "Ab9"},
		{"no fragment", "tpp://pair", ""},
		{"an empty fragment", "tpp://pair#", ""},
		{"another action", "tpp://settings#Ab9", ""},
		{"another scheme", "https://pair#Ab9", ""},
		{"not a code", "tpp://pair#a&token=b", ""},
		{"markup", "tpp://pair#%3Cscript%3E", ""},
		{"too long", "tpp://pair#" + strings.Repeat("a", MaxCode+1), ""},
		{"nothing", "", ""},
	} {
		if got := Code(tc.link); got != tc.want {
			t.Errorf("%s: Code() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFromArgs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		args []string
		code string
		ok   bool
	}{
		{"none", nil, "", false},
		{"an update's flags", []string{"--wait-pid", "12", "--show-ui=updated"}, "", false},
		{"a link", []string{"tpp://pair#Ab9"}, "Ab9", true},
		{"a link that broke out of its quotes", []string{"tpp://pair#Ab9", "--wait-pid", "12"}, "Ab9", true},
		{"a link without a code", []string{"tpp://pair"}, "", true},
	} {
		code, ok := FromArgs(tc.args)
		if code != tc.code || ok != tc.ok {
			t.Errorf("%s: FromArgs() = %q, %v, want %q, %v", tc.name, code, ok, tc.code, tc.ok)
		}
	}
}

func TestFragment(t *testing.T) {
	t.Parallel()
	offer, err := tppclient.EncodePairingOffer(&tppv1.PairingOffer{
		ServerUrl: "https://tpp.example.com", OfferCode: "offer", DevicePublicKey: []byte("key"),
	})
	if err != nil {
		t.Fatal(err)
	}
	invite, err := tppclient.EncodePairingPayload(&tppv1.PairingPayload{
		ServerUrl: "https://tpp.example.com", PairingToken: "token",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, code, want string }{
		{"an invitation", invite, "#invite=" + invite},
		{"an offer", offer, "#offer=" + offer},
		{"a code this build cannot read", "Ab9", "#pair=Ab9"},
		{"not a code", "a&b", ""},
		{"nothing", "", ""},
	} {
		if got := Fragment(tc.code); got != tc.want {
			t.Errorf("%s: Fragment() = %q, want %q", tc.name, got, tc.want)
		}
	}
}
