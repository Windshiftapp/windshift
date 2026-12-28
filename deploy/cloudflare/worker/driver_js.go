package main

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"sync"
	"time"
)

// The workers-go driver returns strings for SQLite DATE and DATETIME columns.
// Windshift repositories expect time.Time as returned by the native driver.
type connector struct {
	driver.Connector
	writer bool
}

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &connection{Conn: conn, writer: c.writer}, nil
}

type connection struct {
	driver.Conn
	writer bool
	active bool
}

// Ping exercises the binding. The reader checks the runtime migration too.
func (c *connection) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	query := "SELECT revision FROM windshift_d1 WHERE id = 1"
	if c.writer {
		query = "SELECT 1"
	}
	stmt, err := c.prepare(query)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	rows, err := stmt.QueryContext(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	return rows.Next(make([]driver.Value, 1))
}

// One Go instance owns all the installation's writes. A read transaction
// holds off D1 commits, but can run concurrently with other readers and
// with a writer working on its private snapshot.
var commits sync.RWMutex

func (c *connection) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.ReadOnly && !c.writer {
		commits.RLock()
		return readTx{}, nil
	}
	if opts.ReadOnly || opts.Isolation != 0 {
		return nil, errors.New("unsupported D1 writer transaction mode")
	}
	return c.Begin()
}

type readTx struct{}

func (readTx) Commit() error   { commits.RUnlock(); return nil }
func (readTx) Rollback() error { commits.RUnlock(); return nil }

// Only the single writer binding interprets these transaction boundaries.
// They never go to D1, which accepts atomic batches instead of BEGIN.
func (c *connection) Begin() (driver.Tx, error) {
	if !c.writer {
		return nil, errors.New("use the D1 writer for transactions")
	}
	if err := c.boundary("BEGIN"); err != nil {
		return nil, err
	}
	c.active = true
	return tx{c}, nil
}

func (c *connection) boundary(op string) error {
	stmt, err := c.prepare(op)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	_, err = stmt.ExecContext(context.Background(), nil)
	return err
}

type tx struct{ conn *connection }

func (t tx) Commit() error {
	commits.Lock()
	defer commits.Unlock()
	t.conn.active = false
	return t.conn.boundary("COMMIT")
}

func (t tx) Rollback() error {
	t.conn.active = false
	return t.conn.boundary("ROLLBACK")
}

// CheckNamedValue converts timestamps before the driver passes values to JS.
func (c *connection) CheckNamedValue(arg *driver.NamedValue) error {
	value, err := driver.DefaultParameterConverter.ConvertValue(arg.Value)
	if err != nil {
		return err
	}
	if t, ok := value.(time.Time); ok {
		value = t.UTC().Format("2006-01-02 15:04:05.999999999-07:00")
	}
	arg.Value = value
	return nil
}

type contextStatement interface {
	driver.Stmt
	driver.StmtExecContext
	driver.StmtQueryContext
}

func (c *connection) prepare(query string) (contextStatement, error) {
	s, err := c.Conn.Prepare(query)
	if err != nil {
		return nil, err
	}
	stmt, ok := s.(contextStatement)
	if !ok {
		_ = s.Close()
		return nil, errors.New("D1 statement requires context support")
	}
	return stmt, nil
}

func (c *connection) Prepare(query string) (driver.Stmt, error) {
	stmt, err := c.prepare(query)
	if err != nil {
		return nil, err
	}
	return statement{stmt, c}, nil
}

type statement struct {
	contextStatement
	conn *connection
}

func (s statement) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if !s.conn.writer {
		return nil, errors.New("D1 read-only connection")
	}
	if !s.conn.active {
		commits.Lock()
		defer commits.Unlock()
	}
	return s.contextStatement.ExecContext(ctx, args)
}

func (s statement) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	if s.conn.writer && !s.conn.active {
		commits.Lock()
		defer commits.Unlock()
	}
	rows, err := s.contextStatement.QueryContext(ctx, args)
	if err != nil {
		return nil, err
	}
	typed, ok := rows.(driver.RowsColumnTypeDatabaseTypeName)
	if !ok {
		_ = rows.Close()
		return nil, errors.New("D1 column metadata adapter is missing")
	}
	result := &dateRows{RowsColumnTypeDatabaseTypeName: typed}
	for i := range rows.Columns() {
		switch typed.ColumnTypeDatabaseTypeName(i) {
		case "DATE", "DATETIME", "TIMESTAMP":
			result.dates = append(result.dates, i)
		}
	}
	return result, nil
}

type dateRows struct {
	driver.RowsColumnTypeDatabaseTypeName
	dates []int
}

func (r *dateRows) Next(dest []driver.Value) error {
	if err := r.RowsColumnTypeDatabaseTypeName.Next(dest); err != nil {
		return err
	}
	for _, i := range r.dates {
		value, ok := dest[i].(string)
		if !ok {
			continue
		}
		value = strings.TrimSuffix(value, "Z")
		for _, layout := range []string{
			time.DateTime, time.DateOnly, "2006-01-02T15:04:05",
			"2006-01-02 15:04:05-07:00", time.RFC3339Nano,
			"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05 -0700 MST",
		} {
			if t, err := time.Parse(layout, value); err == nil {
				dest[i] = t
				break
			}
		}
	}
	return nil
}
