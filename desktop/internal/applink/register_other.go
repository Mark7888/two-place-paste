//go:build !windows && !darwin

package applink

// register does nothing where this build has no desktop (SPEC §7.4).
func register(string) error { return ErrNotRegistered }
