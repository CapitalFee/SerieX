//go:build unix

package identity

import "syscall"

// The tests run with the usual permissive umask (files 0644), so the
// permission checks prove that the store itself makes every file private,
// not the umask the server sets at start.
func init() { syscall.Umask(0o022) }

const checkPerms = true
