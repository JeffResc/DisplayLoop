// Package childproc ties the lifetime of child processes to this program.
package childproc

import "syscall"

// DieWithParent makes the kernel kill a child when this program dies, however
// that happens. Otherwise old players would stay open next to new ones after a
// crash. Strictly, the kernel tracks the thread that started the child, but Go
// keeps its threads unless a goroutine exits while locked to one.
func DieWithParent() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
