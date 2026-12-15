// Package config holds the small set of values HOPS reads from the command
// line at bootstrap. Everything else — port, log level, trusted proxies, rate
// limits, upload caps, status check intervals, HTTP timeouts, session
// lifetime — is admin-configurable at runtime via the settings package and
// the /api/settings endpoints.
//
// Only paths needed *before* the database is open survive here:
//   - DataDir:     where the SQLite DB and uploads live
package config

import (
	"errors"
	"fmt"
	"path/filepath"
)

// Config holds the bootstrap-time CLI configuration.
type Config struct {
	BindHost string // --host flag (optional; empty = bind all interfaces)
	DataDir  string // --data flag
}

// DBPath is HOPS's database file, hops.db in DataDir.
func (c *Config) DBPath() string { return filepath.Join(c.DataDir, "hops.db") }

// ErrInvalidConfig is returned when the configuration fails validation.
var ErrInvalidConfig = errors.New("invalid configuration")

// Validate checks that required fields are set.
func (c *Config) Validate() error {
	if c.DataDir == "" {
		return fmt.Errorf("%w: data directory is required", ErrInvalidConfig)
	}
	return nil
}
