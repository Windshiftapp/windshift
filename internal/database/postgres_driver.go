//go:build !js

package database

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/lib/pq"
)

// PostgresError extracts a PostgreSQL error's SQLSTATE and constraint.
func PostgresError(err error) (code, constraint string, ok bool) {
	var pg *pq.Error
	if !errors.As(err, &pg) {
		return "", "", false
	}
	return string(pg.Code), pg.Constraint, true
}

// itemSearchIndexName is the PostgreSQL GIN index backing token-prefix item
// search. The index and the query must use the identical expression.
const itemSearchIndexName = "idx_items_search"

// itemSearchExpression is the exact text expression the PostgreSQL GIN index
// indexes. itemTextSearchPredicate in the repository reproduces it verbatim so
// the planner can use the index. Punctuation is collapsed to spaces because the
// default parser keeps hyphenated numbers ("2026-09-18") and dotted versions
// ("v1.2.3") as single tokens, which would not match the per-word terms the
// query builder emits.
const itemSearchExpression = `regexp_replace(ws_unaccent(coalesce(title,'') || ' ' || coalesce(description,'')), '[[:space:][:punct:]]+', ' ', 'g')`

// itemSearchUnaccentBody returns the SQL body of the immutable ws_unaccent
// wrapper: a schema-qualified unaccent call when the extension is available,
// otherwise a bare lower(). The extension can already be installed in a schema
// outside search_path (managed Postgres often keeps extensions in a dedicated
// schema), where CREATE EXTENSION IF NOT EXISTS is a no-op and the unqualified
// name does not resolve, so the call is qualified with the extension's actual
// schema. The single-argument form is used because the two-argument form would
// additionally need the 'unaccent' text-search dictionary on search_path.
func itemSearchUnaccentBody(db Database) string {
	if _, err := db.Exec(`CREATE EXTENSION IF NOT EXISTS unaccent`); err != nil {
		slog.Warn("unaccent extension unavailable; item search will not fold accents",
			slog.String("component", "database"), slog.Any("error", err))
		return "lower($1)"
	}
	var schema string
	if err := db.QueryRow(`
		SELECT n.nspname FROM pg_extension e
		JOIN pg_namespace n ON n.oid = e.extnamespace
		WHERE e.extname = 'unaccent'
	`).Scan(&schema); err != nil {
		slog.Warn("unaccent extension schema unresolved; item search will not fold accents",
			slog.String("component", "database"), slog.Any("error", err))
		return "lower($1)"
	}
	return fmt.Sprintf("lower(%s.unaccent($1))", pq.QuoteIdentifier(schema))
}

// applyItemSearchIndexPostgres builds the GIN index over item title and
// description. It is created concurrently so a large items table is not locked
// for the duration of the build. Accent folding is enabled when the unaccent
// extension is installable; otherwise the same immutable wrapper degrades to
// lowercasing only, keeping the index and query expressions identical.
func applyItemSearchIndexPostgres(db Database) error {
	body := itemSearchUnaccentBody(db)
	if _, err := db.Exec(`CREATE OR REPLACE FUNCTION ws_unaccent(text) RETURNS text
		LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$ SELECT ` + body + ` $$`); err != nil {
		return fmt.Errorf("create ws_unaccent: %w", err)
	}

	var invalid int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM pg_index i
		JOIN pg_class c ON c.oid = i.indexrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relname = ? AND n.nspname = current_schema() AND NOT i.indisvalid
	`, itemSearchIndexName).Scan(&invalid); err != nil {
		return fmt.Errorf("check item search index: %w", err)
	}
	if invalid > 0 {
		if _, err := db.Exec(`DROP INDEX IF EXISTS ` + itemSearchIndexName); err != nil {
			return fmt.Errorf("drop invalid item search index: %w", err)
		}
	}

	indexSQL := fmt.Sprintf(
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS %s ON items USING gin (to_tsvector('simple', %s))`,
		itemSearchIndexName, itemSearchExpression,
	)
	if _, err := db.Exec(indexSQL); err != nil {
		return fmt.Errorf("create item search index: %w", err)
	}
	return nil
}
