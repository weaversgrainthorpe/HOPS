package sqlitefile

import (
	"context"
	"fmt"

	"modernc.org/sqlite"
)

// Every connection the SQLite driver opens in HOPS, to its own database or to any copy (an uploaded or staged backup,
// a database an importer reads), has trusted_schema off (pen test F1, Task 5.A5b): nothing a database's own schema
// holds (a trigger, a view, a CHECK, a default, an index on an expression) may call a function that isn't marked
// harmless, nor use a virtual table. HOPS registers no SQL functions of its own, and its schema uses only SQLite's
// harmless built-in ones, so its own rules work the same. It is set by the driver on each new connection, in one
// place, so no open in HOPS can leave it out; a connection where it can't be set is refused, never used.
func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, _ string) error {
		if _, err := conn.ExecContext(context.Background(), "PRAGMA trusted_schema = OFF", nil); err != nil {
			return fmt.Errorf("turning off trusted_schema: %w", err)
		}
		return nil
	})
}
