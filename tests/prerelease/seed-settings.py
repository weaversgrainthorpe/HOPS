"""The one settings-first seed for a test HOPS's data folder: the settings written into hops.db before HOPS's first
start (the store's fresh install keeps each as if saved on Settings › Global settings, through the setting's own
check, and refuses to start on one it can't keep: store fresh_install.go, settingsFirst). The test server
(start-test-server.sh) and every spec that starts its own HOPS (helpers.ts seedSettings) call this, so the seed is
written once.

    python3 -I seed-settings.py <hops.db> key=value [key=value ...]

Into an older HOPS's database (one already holding the app_settings table its release made), the rows are added to
that table, as a save in that release left them. Test tooling only: nothing here is part of HOPS.
"""
import sqlite3
import sys


def main(argv: list[str]) -> int:
    if len(argv) < 3:
        sys.stderr.write("usage: seed-settings.py <hops.db> key=value [key=value ...]\n")
        return 2
    rows = []
    for arg in argv[2:]:
        key, eq, value = arg.partition("=")
        if not eq or not key:
            sys.stderr.write(f"seed-settings.py: {arg!r} is not key=value\n")
            return 2
        rows.append((key, value))
    conn = sqlite3.connect(argv[1])
    try:
        conn.execute("""CREATE TABLE IF NOT EXISTS app_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
)""")
        conn.executemany("INSERT OR REPLACE INTO app_settings(key, value) VALUES(?, ?)", rows)
        conn.commit()
    finally:
        conn.close()
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
