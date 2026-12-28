//go:build !js

package database

import (
	"errors"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// MaxCompoundSelectTerms is the SQLite default for a UNION chain.
const MaxCompoundSelectTerms = 500

// MaxBindParameters is the SQLite variable limit used for portable batches.
const MaxBindParameters = 32766

// IsSQLiteUniqueViolation optionally restricts a violation to the named columns.
func IsSQLiteUniqueViolation(err error, columns string) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) &&
		(sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE ||
			sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY) &&
		(columns == "" || strings.Contains(sqliteErr.Error(), "UNIQUE constraint failed: "+columns))
}
