// Package core holds the PaperSeal business logic. It has no Fabric imports so
// the same rules run inside Fabric chaincode and inside the backend dev ledger.
package core

import "time"

// Identity is the authenticated caller of a transaction.
type Identity struct {
	ID    string // x509 identity string
	MSPID string // organisation MSP
	Role  string // board | custodian | courier | centre | investigator
	PID   string // PaperSeal user id
}

// KV is a key/value pair returned by range queries.
type KV struct {
	Key   string
	Value []byte
}

// Stub is the minimal ledger API the business logic depends on.
type Stub interface {
	// GetState returns committed state only (Fabric semantics: no read-your-writes).
	GetState(key string) ([]byte, error)
	PutState(key string, value []byte) error
	CreateCompositeKey(objectType string, attrs []string) (string, error)
	GetByPartialCompositeKey(objectType string, attrs []string) ([]KV, error)
	GetHistory(key string) ([]HistoryEntry, error)
	TxID() string
	TxTime() (time.Time, error)
	PeerTime() time.Time
	Caller() (Identity, error)
	SetEvent(name string, payload []byte) error
}
