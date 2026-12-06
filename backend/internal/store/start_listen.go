package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// ListenOf is the port and Listen on choice HOPS listens with, from its settings in effect: HOPS's own server
// (cmd/hops) and the pages it serves before it can serve itself (SavedListen) both read them through it.
func ListenOf(s *Settings) (port int, listen string) {
	return s.Int(settings.KeyServerPort), s.mustGet(settings.KeyServerListen).Value
}

// SavedListen is where HOPS will listen when it starts on the data in db, read without changing anything: from
// today's settings row, or from an older release's settings as the upgrade will carry them (carrySetting), so the
// "HOPS is updating" and "can't start safely" pages answer where HOPS itself then will (controller, 2026-12-06). A
// fresh install (no tables yet) has HOPS's defaults. Data HOPS can't read is an error, never a made-up port.
func SavedListen(ctx context.Context, db *sql.DB) (port int, listen string, err error) {
	form, err := FindForm(ctx, db)
	if err != nil {
		return 0, "", err
	}
	switch form {
	case FormNew:
		s, err := ReadSettings(ctx, db)
		if err != nil {
			return 0, "", err
		}
		port, listen = ListenOf(s)
		return port, listen, nil
	case FormEmpty:
		return defaultPort(), settingDefault(settings.KeyServerListen), nil
	}
	values := map[string]string{}
	for _, key := range []string{settings.KeyServerPort, settings.KeyServerListen} {
		d, _ := definitionFor(key)
		values[key] = d.Default
		var raw string
		err := db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, key).Scan(&raw)
		switch {
		case err == sql.ErrNoRows:
			continue // an old release without the setting (Listen on is new in 3.2): today's default
		case err != nil:
			return 0, "", fmt.Errorf("reading the saved %s: %w", key, err)
		}
		values[key], _ = carrySetting(OldForm(form), d, raw)
	}
	port, err = strconv.Atoi(values[settings.KeyServerPort])
	if err != nil {
		return 0, "", fmt.Errorf("the saved port %q: %w", values[settings.KeyServerPort], err)
	}
	return port, values[settings.KeyServerListen], nil
}

func defaultPort() int {
	p, _ := strconv.Atoi(settingDefault(settings.KeyServerPort))
	return p
}

func settingDefault(key string) string {
	d, _ := definitionFor(key)
	return d.Default
}
