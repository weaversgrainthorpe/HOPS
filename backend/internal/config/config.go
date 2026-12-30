// Package config holds the small set of values HOPS reads from the command
// line at bootstrap. Everything else — port, log level, trusted proxies, rate
// limits, upload caps, status check intervals, HTTP timeouts, session
// lifetime — is admin-configurable at runtime via the settings package and
// the /api/settings endpoints.
//
// Only what is needed *before* the database is open survives here:
//   - DataDir:     where the SQLite DB and uploads live
//   - BindHost:    the address to listen on, when it is given for this start
package config

import (
	"errors"
	"fmt"
)

// Config holds the bootstrap-time CLI configuration.
type Config struct {
	BindHost string // --host flag (optional; empty = the Listen on setting decides)
	DataDir  string // --data flag
}

// ErrInvalidConfig is returned when the configuration fails validation.
var ErrInvalidConfig = errors.New("invalid configuration")

// Validate checks that required fields are set.
func (c *Config) Validate() error {
	if c.DataDir == "" {
		return fmt.Errorf("%w: data directory is required", ErrInvalidConfig)
	}
	return nil
}
