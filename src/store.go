package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

var errKeyTaken = errors.New("key taken")

// record is an entry of a store: files keyed by hash, URLs by short code.
type record interface {
	key() string
	created() time.Time
	// expiry is when the record expires; zero means never.
	expiry() time.Time
}

const storeFlushDelay = 2 * time.Second

// syncFile flushes a saved store file to stable storage before it is renamed
// into place. Tests swap it for a no-op: on macOS it is a full fsync that
// costs milliseconds per save.
var syncFile = (*os.File).Sync

// store keeps records in memory for lookups and persists them as a JSON
// array when they change (updateDeferred waits a little). Each record with an expiry has a timer that
// removes it and then calls onExpire. onRemove runs after any removal:
// take, updateOrRemove or expiry. Both callbacks run without the store lock.
type store[T record] struct {
	mu         sync.RWMutex
	path       string
	items      map[string]T
	timers     map[string]*time.Timer
	onExpire   func(T)
	onRemove   func(T)
	dirty      bool
	flushTimer *time.Timer
	closed     bool
}

// openStore loads path, creating it when missing. prepare may adjust each
// loaded record in place and returns false to drop it; any change is saved.
// Timers start afterwards, so records that expired while the server was
// down are removed right away.
func openStore[T record](path string, prepare func(*T) (keep, changed bool), onExpire, onRemove func(T)) (*store[T], error) {
	s := &store[T]{
		path:     path,
		items:    make(map[string]T),
		timers:   make(map[string]*time.Timer),
		onExpire: onExpire,
		onRemove: onRemove,
	}
	var loaded []T
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &loaded); err != nil {
			return nil, err
		}
	}
	dirty := err != nil // missing file: create it
	for _, rec := range loaded {
		keep, changed := true, false
		if prepare != nil {
			keep, changed = prepare(&rec)
		}
		dirty = dirty || changed || !keep
		if keep {
			s.items[rec.key()] = rec
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if dirty {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	for _, rec := range s.items {
		s.scheduleLocked(rec)
	}
	return s, nil
}

// get returns the record for key unless it is missing or already expired.
func (s *store[T]) get(key string) (T, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.items[key]
	if !ok || expired(rec, time.Now()) {
		var zero T
		return zero, false
	}
	return rec, true
}

func (s *store[T]) has(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.items[key]
	return ok
}

// list returns all unexpired records, oldest first.
func (s *store[T]) list() []T {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	return slices.DeleteFunc(s.sortedLocked(), func(rec T) bool { return expired(rec, now) })
}

// add stores rec, failing with errKeyTaken when its key exists.
func (s *store[T]) add(rec T) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := rec.key()
	if _, ok := s.items[k]; ok {
		return errKeyTaken
	}
	s.items[k] = rec
	if err := s.saveLocked(); err != nil {
		delete(s.items, k)
		return err
	}
	s.scheduleLocked(rec)
	return nil
}

// addNew stores the record build makes under a random ID of length
// characters, trying again while the ID is taken.
func (s *store[T]) addNew(length int, build func(id string) T) (T, error) {
	for {
		rec := build(randomID(length))
		if err := s.add(rec); !errors.Is(err, errKeyTaken) {
			return rec, err
		}
	}
}

// take removes and returns the record for key. Expired records are taken
// too, so callers can clean up after them.
func (s *store[T]) take(key string) (rec T, found bool, err error) {
	// Deferred before the unlock, so it runs after it.
	defer func() {
		if found && s.onRemove != nil {
			s.onRemove(rec)
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, found = s.items[key]
	if !found {
		return rec, false, nil
	}
	delete(s.items, key)
	if err := s.saveLocked(); err != nil {
		s.items[key] = rec
		var zero T
		return zero, false, err
	}
	s.stopTimerLocked(key)
	return rec, true, nil
}

// update applies fn to the unexpired record for key and reschedules its expiry.
// fn must not change the key.
func (s *store[T]) update(key string, fn func(*T)) (T, bool, error) {
	rec, found, _, err := s.updateOrRemove(key, func(rec *T) bool { fn(rec); return false })
	return rec, found, err
}

// updateDeferred applies fn to the record for key in memory and schedules a
// debounced save to disk. Use for non-critical metadata like view or click
// counters where losing a few increments on a hard crash is acceptable.
func (s *store[T]) updateDeferred(key string, fn func(*T)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.items[key]
	if !ok || expired(rec, time.Now()) {
		return
	}
	fn(&rec)
	s.items[key] = rec
	s.dirty = true
	if !s.closed && s.flushTimer == nil {
		s.flushTimer = time.AfterFunc(storeFlushDelay, s.flush)
	}
}

func (s *store[T]) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushTimer = nil
	// A timer that fired while close held the lock must not write after it.
	if s.closed || !s.dirty {
		return
	}
	if err := s.saveLocked(); err != nil {
		log.Printf("Error flushing %s: %v", s.path, err)
		if !s.closed {
			s.flushTimer = time.AfterFunc(storeFlushDelay, s.flush)
		}
	}
}

// close stops all expiry timers and flushes any pending deferred updates.
func (s *store[T]) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	for k, t := range s.timers {
		t.Stop()
		delete(s.timers, k)
	}
	if s.flushTimer != nil {
		s.flushTimer.Stop()
		s.flushTimer = nil
	}
	if s.dirty {
		if err := s.saveLocked(); err != nil {
			log.Printf("Error flushing %s on close: %v", s.path, err)
		}
	}
}

// updateOrRemove applies fn to the unexpired record for key and removes the
// record when fn returns true. Reading, changing and removing happen under
// one lock, so concurrent callers each see the others' changes. It returns
// the record as fn left it.
func (s *store[T]) updateOrRemove(key string, fn func(*T) (remove bool)) (rec T, found, removed bool, err error) {
	// Deferred before the unlock, so it runs after it.
	defer func() {
		if removed && s.onRemove != nil {
			s.onRemove(rec)
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.items[key]
	if !ok || expired(old, time.Now()) {
		return rec, false, false, nil
	}
	rec = old
	removed = fn(&rec)
	if removed {
		delete(s.items, key)
	} else {
		s.items[key] = rec
	}
	if err := s.saveLocked(); err != nil {
		s.items[key] = old
		var zero T
		return zero, false, false, err
	}
	if removed {
		s.stopTimerLocked(key)
	} else {
		s.scheduleLocked(rec)
	}
	return rec, true, removed, nil
}

func expired(rec record, now time.Time) bool {
	at := rec.expiry()
	return !at.IsZero() && !at.After(now)
}

func (s *store[T]) sortedLocked() []T {
	recs := make([]T, 0, len(s.items))
	for _, rec := range s.items {
		recs = append(recs, rec)
	}
	slices.SortFunc(recs, func(a, b T) int {
		return cmp.Or(a.created().Compare(b.created()), cmp.Compare(a.key(), b.key()))
	})
	return recs
}

// saveLocked writes all records to a temporary file and renames it over
// path, so a crash mid-write can't leave a truncated file behind.
func (s *store[T]) saveLocked() error {
	data, err := json.MarshalIndent(s.sortedLocked(), "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), filepath.Base(s.path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := syncFile(tmp); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0644); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return err
	}
	s.dirty = false
	if s.flushTimer != nil {
		s.flushTimer.Stop()
		s.flushTimer = nil
	}
	return nil
}

func (s *store[T]) scheduleLocked(rec T) {
	k := rec.key()
	s.stopTimerLocked(k)
	at := rec.expiry()
	if at.IsZero() {
		return
	}
	s.timers[k] = time.AfterFunc(time.Until(at), func() { s.expire(k) })
}

func (s *store[T]) stopTimerLocked(key string) {
	if t, ok := s.timers[key]; ok {
		t.Stop()
		delete(s.timers, key)
	}
}

// expire removes key if it is still expired; an update may have extended
// it after the timer fired.
func (s *store[T]) expire(key string) {
	s.mu.Lock()
	rec, ok := s.items[key]
	// close stops pending timers, but one that already fired may be waiting
	// on the lock; once closed, the store makes no more changes.
	if s.closed || !ok || !expired(rec, time.Now()) {
		s.mu.Unlock()
		return
	}
	delete(s.items, key)
	delete(s.timers, key)
	err := s.saveLocked()
	if err != nil {
		// Keep the record so the next change or restart retries.
		s.items[key] = rec
		s.timers[key] = time.AfterFunc(time.Minute, func() { s.expire(key) })
	}
	s.mu.Unlock()
	if err != nil {
		log.Printf("Error saving %s after expiry of %s: %v", s.path, key, err)
		return
	}
	if s.onExpire != nil {
		s.onExpire(rec)
	}
	if s.onRemove != nil {
		s.onRemove(rec)
	}
}
