//go:build unix

package fileio

import "syscall"

const readFlags = syscall.O_NONBLOCK | syscall.O_NOCTTY
