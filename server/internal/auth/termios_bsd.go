//go:build darwin || freebsd || netbsd || openbsd

package auth

import "golang.org/x/sys/unix"

const (
	getTermios = unix.TIOCGETA
	setTermios = unix.TIOCSETA
)
