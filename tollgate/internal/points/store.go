// Package points remembers quotes until a burn consumes them or an hour passes.
package points

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"
)

// Store is an in-memory quote map. A restart drops it.
type Store struct {
	mu sync.Mutex
	m  map[[32]byte]entry
}

type entry struct {
	points *big.Int
	exp    time.Time
	used   bool
}

// Issue returns a new 0x-prefixed payment id holding points until now+1h.
func (s *Store) Issue(points *big.Int, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[[32]byte]entry{}
	}
	s.dropExpired(now)
	var id [32]byte
	for {
		if _, err := rand.Read(id[:]); err != nil {
			return "", err
		}
		if _, ok := s.m[id]; !ok {
			break
		}
	}
	s.m[id] = entry{points: new(big.Int).Set(points), exp: now.Add(time.Hour)}
	return "0x" + hex.EncodeToString(id[:]), nil
}

// Known reports whether id is an unused, unexpired quote.
func (s *Store) Known(id [32]byte, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.known(id, now)
}

// Take marks id used. A miss, an expiry, or a second take is an error.
func (s *Store) Take(id [32]byte, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.known(id, now); err != nil {
		return err
	}
	e := s.m[id]
	e.used = true
	s.m[id] = e
	return nil
}

func (s *Store) known(id [32]byte, now time.Time) error {
	e, ok := s.m[id]
	if !ok {
		return errors.New("unknown payment id")
	}
	if !now.Before(e.exp) {
		delete(s.m, id)
		return errors.New("payment id expired")
	}
	if e.used {
		return errors.New("payment id already used")
	}
	return nil
}

// Consume marks id used when got is at least the quoted points.
// A miss, an expiry, a short burn, or a second consume leaves the entry unused
// except expiry, which drops it.
func (s *Store) Consume(id [32]byte, got *big.Int, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[id]
	if !ok {
		return errors.New("unknown payment id")
	}
	if !now.Before(e.exp) {
		delete(s.m, id)
		return errors.New("payment id expired")
	}
	if e.used {
		return errors.New("payment id already used")
	}
	if got == nil || got.Cmp(e.points) < 0 {
		return fmt.Errorf("burn %s is below quoted %s", got, e.points)
	}
	e.used = true
	s.m[id] = e
	return nil
}

func (s *Store) dropExpired(now time.Time) {
	for id, e := range s.m {
		if !now.Before(e.exp) {
			delete(s.m, id)
		}
	}
}
