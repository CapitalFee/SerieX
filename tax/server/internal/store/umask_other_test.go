//go:build !unix

package store

// Windows has no permission bits to check (the per-user folder protects files).
const checkPerms = false
