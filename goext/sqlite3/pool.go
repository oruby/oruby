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
	if !readonly && effectiveBusy <= 0 {
		effectiveBusy = 5000
	}
	key = fmt.Sprintf("%s|ro=%t|busy=%d", canon, readonly, effectiveBusy)

	q := url.Values{}
	if readonly {
		q.Set("mode", "ro")
	} else {
		q.Set("_journal_mode", "WAL")
	}
	if effectiveBusy > 0 {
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

func acquireSharedDB(key, dsn string) (*sql.DB, error) {
	sharedPoolMu.Lock()
	defer sharedPoolMu.Unlock()

	if ent, ok := sharedPools[key]; ok {
		ent.refs++
		return ent.db, nil
	}

	sdb, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	sdb.SetMaxOpenConns(32)
	sdb.SetMaxIdleConns(16)
	sharedPools[key] = &sharedPoolEntry{db: sdb, refs: 1}
	return sdb, nil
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
