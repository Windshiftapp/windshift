package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// MaxCompoundSelectTerms is D1's limit on SELECTs in a UNION chain.
const MaxCompoundSelectTerms = 5

// MaxBindParameters is D1's limit on bound variables per SQL statement.
const MaxBindParameters = 100

// D1 uses the SQLite query dialect. Only the writer can start a transaction.
type d1DB struct{ *SQLiteDB }

// NewD1DB keeps the same pool separation and transaction effects as SQLite.
func NewD1DB(reader, writer *sql.DB) Database {
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	return &d1DB{&SQLiteDB{DB: &DB{DB: reader, writeConn: writer, instanceID: newDatabaseInstanceID()}}}
}

// Initialize verifies the local D1 baseline and applies the same deferred
// custom-field indexes as native SQLite before accepting requests.
func (d *d1DB) Initialize() error {
	var version int
	if err := d.QueryRow("SELECT revision FROM windshift_d1 WHERE id = 1").Scan(&version); err != nil {
		return err
	}
	if err := ValidateCanonicalSchemaCheckpoint(d); err != nil {
		return err
	}
	if err := runMigrationCatalog(d, Catalog, applyD1Migration); err != nil {
		return fmt.Errorf("check D1 migrations: %w", err)
	}
	createDeferredSQLiteCustomFieldIndexes(d)
	return nil
}

// A fresh baseline includes the catalog. Earlier local installations can
// only replay reviewed upgrades. In particular D1 requires one prepared
// statement per operation, including when several share an atomic batch.
func applyD1Migration(db Database, driver string, m Migration) error {
	switch m.Version {
	case "20261228_configuration_permission_set":
		return applyMigration(db, driver, m)
	case "20261228_permission_set_assignments":
		return executeMigration(db, driver, m, permissionSetRoles, permissionSetGroups, permissionSetUsers)
	default:
		return fmt.Errorf("this installation needs a D1 upgrade for %s, keep the existing state and use --fresh for a new installation", m.Version)
	}
}

func (d *d1DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (Tx, error) {
	if opts == nil || !opts.ReadOnly {
		return d.SQLiteDB.BeginTx(ctx, opts)
	}
	tx, err := d.GetDB().BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return NewSQLiteTx(tx), nil
}

// IsSQLiteUniqueViolation matches the SQLite diagnostic exposed by the D1 binding.
func IsSQLiteUniqueViolation(err error, columns string) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: "+columns)
}

// PostgresError never matches a D1 diagnostic.
func PostgresError(error) (code, constraint string, ok bool) {
	return "", "", false
}

func applyItemSearchIndexPostgres(Database) error {
	return fmt.Errorf("PostgreSQL migrations require a native connection")
}
