//go:build !windows && !darwin

package update

import (
	"context"

	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
)

// errNoApplier is what every operation of unsupportedApplier reports.
var errNoApplier = i18n.Errorf(i18n.T("errors.update.notHere"), "updates cannot be installed on this platform")

// unsupportedApplier is the Applier for a platform with no published builds.
type unsupportedApplier struct{}

func (unsupportedApplier) Ready() error                          { return errNoApplier }
func (unsupportedApplier) Install(context.Context, string) error { return errNoApplier }
func (unsupportedApplier) HasPrevious() bool                     { return false }
func (unsupportedApplier) Rollback(context.Context) error        { return errNoApplier }
func (unsupportedApplier) Relaunch([]string) error               { return errNoApplier }

func platformApplier() Applier { return unsupportedApplier{} }
