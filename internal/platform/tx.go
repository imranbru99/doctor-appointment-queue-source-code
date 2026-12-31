package platform

import (
	"database/sql"
	"strings"
)

// Tx is a write transaction with the same helpers as DB. Only one runs at a time.
type Tx struct{ *sql.Tx }

// Tx runs fn in one transaction and keeps its changes only when it returns nil.
func (d *DB) Tx(fn func(*Tx) error) error {
	t, err := d.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	if err := fn(&Tx{t}); err != nil {
		return err
	}
	return t.Commit()
}

// All runs a query and returns every record.
func (t *Tx) All(q string, args ...any) ([]Row, error) {
	rows, err := t.Query(q, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

// One returns the first record, or nil when nothing matches.
func (t *Tx) One(q string, args ...any) (Row, error) {
	rs, err := t.All(q, args...)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return rs[0], nil
}

// Int returns the first column of the first record as a number.
func (t *Tx) Int(q string, args ...any) int64 {
	var n sql.NullFloat64
	if t.QueryRow(q, args...).Scan(&n) != nil {
		return 0
	}
	return int64(n.Float64)
}

// Run executes a statement and returns the last inserted id.
func (t *Tx) Run(q string, args ...any) (int64, error) {
	res, err := t.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Changed executes a statement and returns the number of records it touched.
func (t *Tx) Changed(q string, args ...any) (int64, error) {
	res, err := t.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Insert adds a record. Column names come from code, never from user input.
func (t *Tx) Insert(table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	return t.Run("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
}
