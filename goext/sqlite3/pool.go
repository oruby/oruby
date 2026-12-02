package sqlite3

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type sharedPoolEntry struct {
	db   *sql.DB
	refs int
	// writer admits one write transaction at a time to the database
	// (writer.go): writers queue here instead of sleeping in SQLite's busy
	// handler.
	writer chan struct{}
}

var (
	sharedPoolMu sync.Mutex
	sharedPools  = make(map[string]*sharedPoolEntry)
)

func isPooledFilename(filename string) bool {
	if filename == "" || filename == ":memory:" {
		return false
	}
	if strings.Contains(filename, ":memory:") || strings.Contains(filename, "mode=memory") {
		return false
	}
	return true
}

func pooledKeyAndDSN(filename string, readonly bool, busyTimeout int) (key, dsn string) {
	canon := filename
	if !strings.HasPrefix(filename, "file:") {
		if abs, err := filepath.Abs(filename); err == nil {
			canon = filepath.Clean(abs)
		}
	}
	effectiveBusy := busyTimeout
	if effectiveBusy < 0 {
		effectiveBusy = defaultBusyTimeout
	}
	key = fmt.Sprintf("%s|ro=%t|busy=%d", canon, readonly, effectiveBusy)

	q := url.Values{}
	if readonly {
		q.Set("mode", "ro")
	} else {
		q.Set("_journal_mode", "WAL")
	}
	if effectiveBusy >= 0 {
		q.Set("_busy_timeout", strconv.Itoa(effectiveBusy))
	}
	if strings.HasPrefix(filename, "file:") {
		if strings.Contains(filename, "?") {
			dsn = filename + "&" + q.Encode()
		} else {
			dsn = filename + "?" + q.Encode()
		}
	} else {
		dsn = "file:" + canon + "?" + q.Encode()
	}
	return key, dsn
}

// acquireSharedDB returns the shared pool of a database file and its
// writer semaphore (see writer.go).
func acquireSharedDB(key, dsn string) (*sql.DB, chan struct{}, error) {
	sharedPoolMu.Lock()
	defer sharedPoolMu.Unlock()

	if ent, ok := sharedPools[key]; ok {
		ent.refs++
		return ent.db, ent.writer, nil
	}

	sdb, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, nil, err
	}
	sdb.SetMaxOpenConns(32)
	sdb.SetMaxIdleConns(16)
	ent := &sharedPoolEntry{db: sdb, refs: 1, writer: make(chan struct{}, 1)}
	sharedPools[key] = ent
	return sdb, ent.writer, nil
}

func releaseSharedDB(key string) error {
	sharedPoolMu.Lock()
	ent, ok := sharedPools[key]
	if !ok {
		sharedPoolMu.Unlock()
		return nil
	}
	ent.refs--
	if ent.refs > 0 {
		sharedPoolMu.Unlock()
		return nil
	}
	delete(sharedPools, key)
	sharedPoolMu.Unlock()
	return ent.db.Close()
}
