//go:build unix

package resource

import "syscall"

const localRootSupported = true
const localReadFlags = syscall.O_NONBLOCK | syscall.O_NOCTTY
