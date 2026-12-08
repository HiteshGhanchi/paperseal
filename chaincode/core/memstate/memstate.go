// Package memstate is a map-backed implementation of core.Stub with Fabric-like
// semantics (reads see committed state only; writes apply on Commit). It backs
// both the chaincode unit tests and the backend dev ledger.
package memstate

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/paperseal/chaincode/core"
)

const (
	minUnicodeRuneValue = 0
	compositeKeyNS      = "\x00"
)

// Write is one pending state change.
type Write struct {
	Key   string
	Value []byte
}

// Store is the committed world state plus key history.
type Store struct {
	mu   sync.RWMutex
	kv   map[string][]byte
	hist map[string][]core.HistoryEntry
}

// New returns an empty store.
func New() *Store {
	return &Store{kv: map[string][]byte{}, hist: map[string][]core.HistoryEntry{}}
}

// Restore replaces the store contents (used when loading from Postgres).
func (s *Store) Restore(kv map[string][]byte, hist map[string][]core.HistoryEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kv, s.hist = kv, hist
	if s.kv == nil {
		s.kv = map[string][]byte{}
	}
	if s.hist == nil {
		s.hist = map[string][]core.HistoryEntry{}
	}
}

// Tx is one simulated transaction. It implements core.Stub.
type Tx struct {
	st       *Store
	txID     string
	ts       time.Time
	peerTime time.Time
	caller   core.Identity
	writes   []Write
	pending  map[string]int
	evName   string
	evData   []byte
}

// Begin starts a transaction.
func (s *Store) Begin(txID string, ts, peerTime time.Time, caller core.Identity) *Tx {
	return &Tx{st: s, txID: txID, ts: ts.UTC(), peerTime: peerTime.UTC(), caller: caller, pending: map[string]int{}}
}

// Commit applies the transaction's writes and appends history.
func (s *Store) Commit(t *Tx) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range t.writes {
		s.kv[w.Key] = w.Value
		s.hist[w.Key] = append(s.hist[w.Key], core.HistoryEntry{
			TxID: t.txID, Timestamp: t.ts.Format(time.RFC3339Nano), Value: string(w.Value)})
	}
}

// Writes returns the pending writes in insertion order (last write per key wins).
func (t *Tx) Writes() []Write { return t.writes }

// Event returns the chaincode event set by the transaction.
func (t *Tx) Event() (string, []byte) { return t.evName, t.evData }

func (t *Tx) GetState(key string) ([]byte, error) {
	t.st.mu.RLock()
	defer t.st.mu.RUnlock()
	v, ok := t.st.kv[key]
	if !ok {
		return nil, nil
	}
	return append([]byte(nil), v...), nil
}

func (t *Tx) PutState(key string, value []byte) error {
	if key == "" {
		return fmt.Errorf("empty key")
	}
	v := append([]byte(nil), value...)
	if i, ok := t.pending[key]; ok {
		t.writes[i].Value = v
		return nil
	}
	t.pending[key] = len(t.writes)
	t.writes = append(t.writes, Write{Key: key, Value: v})
	return nil
}

// CreateCompositeKey mirrors the Fabric shim format: \x00TYPE\x00a1\x00a2\x00.
func (t *Tx) CreateCompositeKey(objectType string, attrs []string) (string, error) {
	return CompositeKey(objectType, attrs)
}

// CompositeKey builds a Fabric-format composite key.
func CompositeKey(objectType string, attrs []string) (string, error) {
	if err := validateKeyPart(objectType); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(compositeKeyNS + objectType + string(rune(minUnicodeRuneValue)))
	for _, a := range attrs {
		if err := validateKeyPart(a); err != nil {
			return "", err
		}
		b.WriteString(a + string(rune(minUnicodeRuneValue)))
	}
	return b.String(), nil
}

func validateKeyPart(s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("not a valid utf8 string: %q", s)
	}
	if strings.ContainsRune(s, 0) || strings.ContainsRune(s, utf8.MaxRune) {
		return fmt.Errorf("key part contains reserved rune: %q", s)
	}
	return nil
}

func (t *Tx) GetByPartialCompositeKey(objectType string, attrs []string) ([]core.KV, error) {
	prefix, err := CompositeKey(objectType, attrs)
	if err != nil {
		return nil, err
	}
	t.st.mu.RLock()
	defer t.st.mu.RUnlock()
	keys := make([]string, 0)
	for k := range t.st.kv {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([]core.KV, 0, len(keys))
	for _, k := range keys {
		out = append(out, core.KV{Key: k, Value: append([]byte(nil), t.st.kv[k]...)})
	}
	return out, nil
}

func (t *Tx) GetHistory(key string) ([]core.HistoryEntry, error) {
	t.st.mu.RLock()
	defer t.st.mu.RUnlock()
	h := t.st.hist[key]
	out := make([]core.HistoryEntry, len(h))
	copy(out, h)
	// Fabric returns newest first.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func (t *Tx) TxID() string                  { return t.txID }
func (t *Tx) TxTime() (time.Time, error)    { return t.ts, nil }
func (t *Tx) PeerTime() time.Time           { return t.peerTime }
func (t *Tx) Caller() (core.Identity, error) { return t.caller, nil }

func (t *Tx) SetEvent(name string, payload []byte) error {
	if name == "" {
		return fmt.Errorf("event name empty")
	}
	t.evName, t.evData = name, append([]byte(nil), payload...)
	return nil
}
