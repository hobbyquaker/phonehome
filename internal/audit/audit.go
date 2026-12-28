// Package audit writes the append-only log: one JSON line per start, end, change and sign-in.
package audit

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

// Log is the open file. It is only ever appended to, so the file may carry the attribute "append only" (chattr +a).
type Log struct {
	mu sync.Mutex
	f  *os.File
}

// Open opens or creates the file.
func Open(path string) (*Log, error) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, err
	}
	return &Log{f: f}, nil
}

// Write appends an entry and waits until it is on the disk.
func (l *Log) Write(event, user string, fields map[string]any) error {
	e := map[string]any{"time": time.Now().UTC().Format(time.RFC3339), "event": event, "user": user}
	for k, v := range fields {
		e[k] = v
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := l.f.Write(append(line, '\n')); err != nil {
		return err
	}
	return l.f.Sync()
}

// Close closes the file.
func (l *Log) Close() error { return l.f.Close() }
