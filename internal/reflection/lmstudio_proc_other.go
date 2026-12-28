//go:build !windows

package reflection

import "os/exec"

func hideWindow(_ *exec.Cmd) {}
