//go:build !unix

package identity

// Windows has no permission bits to check (the per-user folder protects files).
const checkPerms = false
