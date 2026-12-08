// Package dev is the development ledger: it runs the chaincode core logic
// in-process against a memstate store persisted to Postgres, with Fabric's
// commit-on-success semantics. It also offers an adjustable clock so the
// time-lock can be demonstrated without waiting.
package dev

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/paperseal/backend/internal/ledger"
	"github.com/paperseal/backend/internal/store"
	"github.com/paperseal/chaincode/core"
	"github.com/paperseal/chaincode/core/memstate"
)

// Ledger is the dev ledger.
type Ledger struct {
	mu     sync.Mutex
	st     *memstate.Store
	db     *store.Store
	offset time.Duration
}

var (
	_ ledger.Ledger   = (*Ledger)(nil)
	_ ledger.DevClock = (*Ledger)(nil)
)

// New restores state from Postgres.
func New(ctx context.Context, db *store.Store) (*Ledger, error) {
	kv, hist, err := db.LoadLedger(ctx)
	if err != nil {
		return nil, err
	}
	off, err := db.ClockOffset(ctx)
	if err != nil {
		return nil, err
	}
	st := memstate.New()
	st.Restore(kv, hist)
	return &Ledger{st: st, db: db, offset: off}, nil
}

func (l *Ledger) Mode() string { return "dev" }
func (l *Ledger) Close() error { return nil }

func (l *Ledger) Now(context.Context) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return time.Now().Add(l.offset).UTC()
}

func (l *Ledger) Offset() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.offset
}

// Advance moves the dev clock forward (never backwards).
func (l *Ledger) Advance(ctx context.Context, d time.Duration) error {
	if d < 0 {
		d = 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.db.SetClockOffset(ctx, l.offset+d); err != nil {
		return err
	}
	l.offset += d
	return nil
}

func txID() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func identity(c ledger.Caller) core.Identity {
	return core.Identity{ID: "x509::CN=" + c.UserID + "::" + c.MSPID, MSPID: c.MSPID, Role: c.Role, PID: c.UserID}
}

// run simulates one transaction. Writes are persisted and committed only on
// success and only for submit (write) transactions, mirroring Fabric.
func run[T any](ctx context.Context, l *Ledger, c ledger.Caller, fn string, write bool, f func(core.Stub) (T, error)) (T, string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now().Add(l.offset).UTC()
	id := txID()
	tx := l.st.Begin(id, now, now, identity(c))
	v, err := f(tx)
	if err != nil || !write {
		return v, id, err
	}
	name, payload := tx.Event()
	lt := store.LedgerTx{TxID: id, Fn: fn, CreatorID: c.UserID, CreatorMSP: c.MSPID, TS: now, EventName: name, EventPayload: payload}
	for _, w := range tx.Writes() {
		lt.Writes = append(lt.Writes, store.LedgerWrite{Key: w.Key, Value: w.Value})
	}
	if err := l.db.PersistLedgerTx(ctx, lt); err != nil {
		var zero T
		return zero, id, err
	}
	l.st.Commit(tx)
	return v, id, nil
}

func (l *Ledger) CreateExam(ctx context.Context, c ledger.Caller, in core.CreateExamInput) (*core.Exam, string, error) {
	return run(ctx, l, c, core.FnCreateExam, true, func(s core.Stub) (*core.Exam, error) { return core.CreateExam(s, in) })
}

func (l *Ledger) SealExam(ctx context.Context, c ledger.Caller, in core.SealExamInput) (*core.Exam, string, error) {
	return run(ctx, l, c, core.FnSealExam, true, func(s core.Stub) (*core.Exam, error) { return core.SealExam(s, in) })
}

func (l *Ledger) ReleaseShare(ctx context.Context, c ledger.Caller, examID, custodianID, share, salt string) (*core.ReleaseResult, error) {
	v, _, err := run(ctx, l, c, core.FnReleaseShare, true, func(s core.Stub) (*core.ReleaseResult, error) {
		return core.ReleaseShare(s, examID, custodianID, share, salt)
	})
	return v, err
}

func (l *Ledger) Handover(ctx context.Context, c ledger.Caller, in core.HandoverInput) (*core.CustodyEvent, error) {
	v, _, err := run(ctx, l, c, core.FnHandover, true, func(s core.Stub) (*core.CustodyEvent, error) { return core.Handover(s, in) })
	return v, err
}

func (l *Ledger) LogPaperAccess(ctx context.Context, c ledger.Caller, examID string) (*core.AccessRecord, error) {
	v, _, err := run(ctx, l, c, core.FnLogPaperAccess, true, func(s core.Stub) (*core.AccessRecord, error) { return core.LogPaperAccess(s, examID) })
	return v, err
}

func (l *Ledger) RecordLeakTrace(ctx context.Context, c ledger.Caller, in core.LeakTraceInput) (*core.LeakTrace, error) {
	v, _, err := run(ctx, l, c, core.FnRecordLeakTrace, true, func(s core.Stub) (*core.LeakTrace, error) { return core.RecordLeakTrace(s, in) })
	return v, err
}

func query[T any](ctx context.Context, l *Ledger, c ledger.Caller, fn string, f func(core.Stub) (T, error)) (T, error) {
	v, _, err := run(ctx, l, c, fn, false, f)
	return v, err
}

func (l *Ledger) GetExam(ctx context.Context, c ledger.Caller, id string) (*core.Exam, error) {
	return query(ctx, l, c, core.FnGetExam, func(s core.Stub) (*core.Exam, error) { return core.GetExam(s, id) })
}

func (l *Ledger) ListExams(ctx context.Context, c ledger.Caller) ([]core.Exam, error) {
	return query(ctx, l, c, core.FnListExams, core.ListExams)
}

func (l *Ledger) GetShareCommitments(ctx context.Context, c ledger.Caller, id string) ([]core.ShareCommitment, error) {
	return query(ctx, l, c, core.FnGetShareCommitments, func(s core.Stub) ([]core.ShareCommitment, error) { return core.GetShareCommitments(s, id) })
}

func (l *Ledger) GetReleasedShares(ctx context.Context, c ledger.Caller, id string) ([]core.ShareRelease, error) {
	return query(ctx, l, c, core.FnGetReleasedShares, func(s core.Stub) ([]core.ShareRelease, error) { return core.GetReleasedShares(s, id) })
}

func (l *Ledger) GetVariantCommitments(ctx context.Context, c ledger.Caller, id string) ([]core.VariantCommitment, error) {
	return query(ctx, l, c, core.FnGetVariantCommitments, func(s core.Stub) ([]core.VariantCommitment, error) { return core.GetVariantCommitments(s, id) })
}

func (l *Ledger) FindVariantByFingerprint(ctx context.Context, c ledger.Caller, id, fp string) (*core.VariantCommitment, error) {
	return query(ctx, l, c, core.FnFindVariantByFingerprint, func(s core.Stub) (*core.VariantCommitment, error) {
		return core.FindVariantByFingerprint(s, id, fp)
	})
}

func (l *Ledger) GetCustodyLog(ctx context.Context, c ledger.Caller, id, centre string) (*core.CustodyLog, error) {
	return query(ctx, l, c, core.FnGetCustodyLog, func(s core.Stub) (*core.CustodyLog, error) { return core.GetCustodyLog(s, id, centre) })
}

func (l *Ledger) GetReleaseAttempts(ctx context.Context, c ledger.Caller, id string) ([]core.ReleaseAttempt, error) {
	return query(ctx, l, c, core.FnGetReleaseAttempts, func(s core.Stub) ([]core.ReleaseAttempt, error) { return core.GetReleaseAttempts(s, id) })
}

func (l *Ledger) GetAuditTrail(ctx context.Context, c ledger.Caller, id string) ([]core.AuditEvent, error) {
	return query(ctx, l, c, core.FnGetAuditTrail, func(s core.Stub) ([]core.AuditEvent, error) { return core.GetAuditTrail(s, id) })
}

func (l *Ledger) GetLeakTraces(ctx context.Context, c ledger.Caller, id string) ([]core.LeakTrace, error) {
	return query(ctx, l, c, core.FnGetLeakTraces, func(s core.Stub) ([]core.LeakTrace, error) { return core.GetLeakTraces(s, id) })
}

func (l *Ledger) GetExamHistory(ctx context.Context, c ledger.Caller, id string) ([]core.HistoryEntry, error) {
	return query(ctx, l, c, core.FnGetExamHistory, func(s core.Stub) ([]core.HistoryEntry, error) { return core.GetExamHistory(s, id) })
}
