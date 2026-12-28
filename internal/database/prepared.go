package database

import (
	"context"
	"database/sql"
)

// preparedReader is implemented by databases that plan a statement again on
// every call unless it stays prepared. Views that embed Database do not
// implement it, so transaction-bound reads keep their own routing.
type preparedReader interface {
	queryPrepared(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	queryRowPrepared(ctx context.Context, query string, args ...any) *sql.Row
}

// QueryPrepared runs a read-only query whose text never changes. PostgreSQL
// keeps it prepared on each connection, which saves planning wide joins on
// every call; other databases run it like QueryContext. Do not use it for text
// built from request data, such as ID lists: every distinct query stays
// prepared until the process ends.
func QueryPrepared(ctx context.Context, db Database, query string, args ...any) (*sql.Rows, error) {
	if reader, ok := db.(preparedReader); ok {
		return reader.queryPrepared(ctx, query, args...)
	}
	return db.QueryContext(ctx, query, args...)
}

// QueryRowPrepared is QueryPrepared for queries that return at most one row.
func QueryRowPrepared(ctx context.Context, db Database, query string, args ...any) *sql.Row {
	if reader, ok := db.(preparedReader); ok {
		return reader.queryRowPrepared(ctx, query, args...)
	}
	return db.QueryRowContext(ctx, query, args...)
}

func (db *controlledDatabase) queryPrepared(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return QueryPrepared(ctx, db.Database, query, args...)
}

func (db *controlledDatabase) queryRowPrepared(ctx context.Context, query string, args ...any) *sql.Row {
	return QueryRowPrepared(ctx, db.Database, query, args...)
}

func (p *PostgresDB) queryPrepared(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	statement, err := p.preparedStatement(ctx, query)
	if err != nil {
		return nil, err
	}
	rows, err := statement.QueryContext(ctx, args...)
	if err == nil {
		ObserveRequestQuerySuccess()
	}
	return rows, err
}

func (p *PostgresDB) queryRowPrepared(ctx context.Context, query string, args ...any) *sql.Row {
	statement, err := p.preparedStatement(ctx, query)
	if err != nil {
		return p.QueryRowContext(ctx, query, args...)
	}
	return statement.QueryRowContext(ctx, args...)
}

// preparedStatement returns the shared statement for query. database/sql
// prepares it again on each pool connection that has not seen it yet.
func (p *PostgresDB) preparedStatement(ctx context.Context, query string) (*sql.Stmt, error) {
	p.preparedMu.RLock()
	statement := p.prepared[query]
	p.preparedMu.RUnlock()
	if statement != nil {
		return statement, nil
	}
	statement, err := p.db.PrepareContext(ctx, ConvertPlaceholders(query))
	if err != nil {
		return nil, err
	}
	p.preparedMu.Lock()
	defer p.preparedMu.Unlock()
	if existing := p.prepared[query]; existing != nil {
		_ = statement.Close()
		return existing, nil
	}
	p.prepared[query] = statement
	return statement, nil
}
