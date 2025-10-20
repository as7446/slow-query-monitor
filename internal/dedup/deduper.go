package dedup

import (
	"crypto/sha1"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

var wsRe = regexp.MustCompile(`\s+`)

func normalizeSQL(sql string) string { return strings.TrimSpace(wsRe.ReplaceAllString(sql, " ")) }

func hash(s string) string { h := sha1.Sum([]byte(s)); return fmt.Sprintf("%x", h) }

type Deduper struct {
	mu    sync.Mutex
	cache map[string]time.Time
	ttl   time.Duration
}

func NewDeduper(ttl time.Duration) *Deduper { return &Deduper{cache: make(map[string]time.Time), ttl: ttl} }

func (d *Deduper) Seen(sql string) bool {
	d.mu.Lock(); defer d.mu.Unlock()
	key := hash(normalizeSQL(sql))
	now := time.Now()
	if t, ok := d.cache[key]; ok { if now.Sub(t) < d.ttl { return true } }
	d.cache[key] = now
	return false
}

func (d *Deduper) Cleanup() {
	if d.ttl <= 0 { return }
	ticker := time.NewTicker(d.ttl); defer ticker.Stop()
	for range ticker.C {
		d.mu.Lock()
		now := time.Now()
		for k, t := range d.cache { if now.Sub(t) >= d.ttl { delete(d.cache, k) } }
		d.mu.Unlock()
	}
}
