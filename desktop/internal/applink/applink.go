// Package applink lets a tpp://pair#<code> link in the browser open this app
// (SPEC §6a): it registers the scheme with the operating system, and reads the
// code out of a link the system hands over.
//
// The registration is made on every start rather than by the installer. An
// update replaces the program and runs no installer, and on Windows the
// program also runs without ever having been installed, so the program itself
// is the only thing that is always there to do it.
//
// A link comes from outside, from any page the user has open. All that is
// taken from it is a code in the alphabet codes are written in, and all that
// is done with it is to show it: joining and admitting stay with the user.
package applink

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Mark7888/two-place-paste/pkg/tppclient"
	tppv1 "github.com/Mark7888/two-place-paste/pkg/tppclient/protogen/tppv1"
)

// MaxCode bounds a code in characters. Real ones are a few hundred.
const MaxCode = 4096

// codeText is unpadded base64url and nothing else, so a code can be put in a
// URL as it is.
var codeText = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ValidCode reports whether s has the form of a pairing code. Whether it is
// one is for the client core to say.
func ValidCode(s string) bool {
	return len(s) <= MaxCode && codeText.MatchString(s)
}

// Code returns the pairing code in one of this app's links, or "" when link is
// not one or carries no code.
func Code(link string) string {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || !strings.EqualFold(u.Scheme, tppclient.AppScheme) || !strings.EqualFold(u.Host, "pair") {
		return ""
	}
	if code := strings.TrimSpace(u.Fragment); ValidCode(code) {
		return code
	}
	return ""
}

// FromArgs looks for a link among the arguments the process was started with,
// which is how Windows hands one over. ok reports whether there was one; code
// is empty when it carried none.
//
// A process started for a link must read nothing else from its arguments: the
// link is a stranger's text on a command line, and one with a quote in it
// could otherwise add flags of its own.
func FromArgs(args []string) (code string, ok bool) {
	prefix := tppclient.AppScheme + ":"
	for _, a := range args {
		if len(a) >= len(prefix) && strings.EqualFold(a[:len(prefix)], prefix) {
			return Code(a), true
		}
	}
	return "", false
}

// Fragment is what the app's URL carries for the page to show code: its kind
// and the code itself. The kind decides which half of the Pairing tab the code
// belongs in. A code this build cannot read is passed on as "pair", so that
// using it says what is wrong with it. An invalid code gives "".
//
// It is a fragment for the reason it was one in the link: a browser sends it
// to no server.
func Fragment(code string) string {
	if !ValidCode(code) {
		return ""
	}
	kind := "pair"
	if c, err := tppclient.DecodeCode(code); err == nil {
		switch c.GetCode().(type) {
		case *tppv1.PairingCode_Invite:
			kind = "invite"
		case *tppv1.PairingCode_Offer:
			kind = "offer"
		}
	}
	return "#" + kind + "=" + code
}

// ErrNotRegistered means this copy was left unregistered on purpose: the
// system would have nothing lasting to open.
var ErrNotRegistered = errors.New("applink: not registered from this location")

// Register makes the running program the one that opens tpp:// links for this
// user. Doing it again changes nothing.
func Register() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("applink: locate this executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return register(exe)
}
