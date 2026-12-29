//go:build !linux

package childproc

import "syscall"

// DieWithParent does nothing on platforms that are only used for development.
func DieWithParent() *syscall.SysProcAttr { return nil }
