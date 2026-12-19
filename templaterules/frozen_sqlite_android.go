//go:build android

package templaterules

import (
	"database/sql"
	"net/url"

	_ "github.com/mattn/go-sqlite3"
)

func openFrozen(path string) (*sql.DB, error) {
	// Use the NDK C runtime for SQLite file I/O inside the Android app sandbox.
	return openWithDriver(path, false, "sqlite3", url.Values{
		"_busy_timeout": {"5000"},
		"_query_only":   {"true"},
	})
}
