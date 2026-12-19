//go:build !android

package templaterules

import "database/sql"

func openFrozen(path string) (*sql.DB, error) {
	return open(path, false)
}
