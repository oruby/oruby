package sqlite3

import (
	"errors"
	"strings"
	"time"

	gosqlite3 "github.com/mattn/go-sqlite3"
	rt "github.com/oruby/oruby/rt"
)

// Write transactions on a shared database file queue on a Go semaphore.
//
// SQLite admits one writer at a time. A second BEGIN IMMEDIATE (Rails 8's
// default transaction mode) waits in SQLite's busy handler, which sleeps
// 1, 2, 5, 10 … 100 ms between retries: with several pooled MrbState
// workers writing, they sleep while the lock is free (POST throughput fell
// and p99 reached tens of ms). Here a connection takes the database's
// writer semaphore before an IMMEDIATE/EXCLUSIVE BEGIN and gives it back as
// soon as it is in autocommit mode again (COMMIT, ROLLBACK, a failed BEGIN,
// an automatic rollback), so writers wake in turn without sleeping.
//
// A writer waits for the semaphore at most the busy timeout, as SQLite's
// own handler would (0: one try, then SQLite answers), then raises
// SQLite3::BusyException ("database is locked") without a second wait in
// SQLite. The wait also ends on the state's Go context (Timeout.timeout)
// and on a signal (mrb.SignalWake).

// defaultBusyTimeout is mattn/go-sqlite3's busy timeout when the DSN sets
// none (Database.new without busy_timeout:).
const defaultBusyTimeout = 5000

// errWriterBusy: the writer semaphore stayed taken for the busy timeout.
var errWriterBusy = errors.New("database is locked")

// beforeSQL takes the writer semaphore when q begins a write transaction.
func (d *sqliteDB) beforeSQL(mrb *rt.MrbState, q string) error {
	if d.writer == nil || d.writerHeld || d.rawConn == nil || !beginsWriteTxn(q) {
		return nil
	}
	select {
	case d.writer <- struct{}{}:
		d.writerHeld = true
		return nil
	default:
	}
	if d.busyTimeout <= 0 {
		return nil // SQLite reports SQLITE_BUSY at once if the lock is taken
	}
	t := time.NewTimer(time.Duration(d.busyTimeout) * time.Millisecond)
	defer t.Stop()
	ctx := mrb.GoContext()
	for {
		select {
		case d.writer <- struct{}{}:
			d.writerHeld = true
			return nil
		case <-t.C:
			return errWriterBusy
		case <-ctx.Done():
			return mrb.ContextErr(ctx)
		case <-mrb.SignalWake():
			if err := mrb.CheckSignals(); err != nil {
				return err
			}
		}
	}
}

// raiseBefore raises the error of beforeSQL.
func raiseBefore(mrb *rt.MrbState, d *sqliteDB, err error) rt.MrbValue {
	if errors.Is(err, errWriterBusy) {
		return raiseSQLiteError(mrb, d, gosqlite3.Error{Code: gosqlite3.ErrBusy})
	}
	return mrb.RaiseError(err)
}

// afterSQL gives the writer semaphore back once the transaction is over.
func (d *sqliteDB) afterSQL() {
	if d.writerHeld && (d.rawConn == nil || d.rawConn.AutoCommit()) {
		d.releaseWriter()
	}
}

func (d *sqliteDB) releaseWriter() {
	if d.writerHeld {
		d.writerHeld = false
		<-d.writer
	}
}

// beginsWriteTxn reports whether q starts with BEGIN IMMEDIATE or BEGIN
// EXCLUSIVE (a deferred BEGIN takes no lock until it writes).
func beginsWriteTxn(q string) bool {
	q = strings.TrimLeft(q, " \t\r\n")
	if len(q) < 6 || !strings.EqualFold(q[:5], "BEGIN") {
		return false
	}
	rest := strings.TrimLeft(q[5:], " \t\r\n")
	return len(rest) >= 9 && (strings.EqualFold(rest[:9], "IMMEDIATE") || strings.EqualFold(rest[:9], "EXCLUSIVE"))
}
