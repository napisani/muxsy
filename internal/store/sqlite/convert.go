package sqlite

import "time"

// millis is t as Unix milliseconds, zero for the zero time. Times are stored
// as integers so that no text format, and no rounding of one, is ever read
// back differently.
func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// timeOf is millis' inverse.
func timeOf(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// scanner is a *sql.Row or a *sql.Rows, to scan one row of either.
//
// CONTRACT: database/sql's Scan takes its destinations as ...any.
type scanner interface{ Scan(dest ...any) error }
