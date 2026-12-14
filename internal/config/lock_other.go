//go:build !unix

package config

// WithFileLock executes fn directly on platforms without POSIX flock.
func WithFileLock(_ string, fn func() error) error {
	return fn()
}
