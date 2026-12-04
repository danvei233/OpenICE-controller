package runtime

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Event struct {
	Time    string `json:"time"`
	Package string `json:"package"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

type pluginStderr struct {
	log *Log
	pkg string
}

func (s pluginStderr) Write(b []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line != "" {
			s.log.Write(s.pkg, "warn", line)
		}
	}
	return len(b), nil
}

type Log struct {
	mu   sync.Mutex
	dir  string
	ring []Event
	subs map[chan Event]bool
}

func NewLog(dir string) *Log {
	l := &Log{dir: dir, subs: map[chan Event]bool{}} // restore recent tail from the aggregate journal
	f, e := os.Open(filepath.Join(dir, "events.jsonl"))
	if e == nil {
		defer f.Close()
		if st, _ := f.Stat(); st != nil && st.Size() > 1<<20 {
			f.Seek(-(1 << 20), io.SeekEnd)
		}
		s := bufio.NewScanner(f)
		for s.Scan() {
			var ev Event
			if json.Unmarshal(s.Bytes(), &ev) == nil {
				l.append(ev)
			}
		}
	}
	return l
}
func (l *Log) append(ev Event) {
	if len(l.ring) >= 500 {
		copy(l.ring, l.ring[1:])
		l.ring = l.ring[:499]
	}
	l.ring = append(l.ring, ev)
}
func (l *Log) Write(pkg, level, msg string) {
	if len(msg) > 4096 {
		msg = msg[:4096]
	}
	if !strings.Contains("|debug|info|warn|error|", "|"+level+"|") {
		level = "info"
	}
	ev := Event{time.Now().UTC().Format(time.RFC3339Nano), pkg, level, msg}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.append(ev)
	_ = os.MkdirAll(l.dir, 0700)
	for _, path := range []string{filepath.Join(l.dir, pkg+".jsonl"), filepath.Join(l.dir, "events.jsonl")} {
		if st, e := os.Stat(path); e == nil && st.Size() > 4<<20 {
			os.Rename(path, path+".1")
		}
		if f, e := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); e == nil {
			json.NewEncoder(f).Encode(ev)
			f.Close()
		}
	}
	for ch := range l.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}
func (l *Log) Tail() []Event { l.mu.Lock(); defer l.mu.Unlock(); return append([]Event{}, l.ring...) }
func (l *Log) Subscribe() (chan Event, func()) {
	ch := make(chan Event, 64)
	l.mu.Lock()
	l.subs[ch] = true
	l.mu.Unlock()
	return ch, func() { l.mu.Lock(); delete(l.subs, ch); l.mu.Unlock() }
}
