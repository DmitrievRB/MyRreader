//go:build !windows

package secrets

import "errors"

var errDPAPIUnsupported = errors.New("dpapi is only supported on windows")

type stubProtector struct{}

func defaultProtector() Protector {
	return stubProtector{}
}

func (stubProtector) Protect([]byte) ([]byte, error) {
	return nil, errDPAPIUnsupported
}

func (stubProtector) Unprotect([]byte) ([]byte, error) {
	return nil, errDPAPIUnsupported
}
