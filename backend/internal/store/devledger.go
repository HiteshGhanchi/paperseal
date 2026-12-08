package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/paperseal/chaincode/core"
)

// LedgerWrite is one key write of a committed dev-ledger transaction.
type LedgerWrite struct {
	Key   string
	Value []byte
}

// LedgerTx describes a committed dev-ledger transaction.
type LedgerTx struct {
	TxID, Fn, CreatorID, CreatorMSP string
	TS                              time.Time
	EventName                       string
	EventPayload                    []byte
	Writes                          []LedgerWrite
}

// PersistLedgerTx stores a dev-ledger transaction atomically.
func (s *Store) PersistLedgerTx(ctx context.Context, t LedgerTx) error {
	return s.InTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_tx (tx_id,fn,creator_id,creator_msp,ts,event_name,event_payload) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			t.TxID, t.Fn, t.CreatorID, t.CreatorMSP, t.TS, t.EventName, t.EventPayload); err != nil {
			return err
		}
		for _, w := range t.Writes {
			if _, err := tx.Exec(ctx, `INSERT INTO ledger_state (key,value) VALUES ($1,$2) ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`,
				[]byte(w.Key), w.Value); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO ledger_history (key,tx_id,ts,value) VALUES ($1,$2,$3,$4)`,
				[]byte(w.Key), t.TxID, t.TS, w.Value); err != nil {
				return err
			}
		}
		return nil
	})
}

// LoadLedger loads dev-ledger state and history.
func (s *Store) LoadLedger(ctx context.Context) (map[string][]byte, map[string][]core.HistoryEntry, error) {
	kv := map[string][]byte{}
	rows, err := s.Pool.Query(ctx, `SELECT key, value FROM ledger_state`)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var k, v []byte
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return nil, nil, err
		}
		kv[string(k)] = v
	}
	rows.Close()
	hist := map[string][]core.HistoryEntry{}
	rows, err = s.Pool.Query(ctx, `SELECT key, tx_id, ts, value, is_delete FROM ledger_history ORDER BY id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v []byte
		var txID string
		var ts time.Time
		var del bool
		if err := rows.Scan(&k, &txID, &ts, &v, &del); err != nil {
			return nil, nil, err
		}
		hist[string(k)] = append(hist[string(k)], core.HistoryEntry{TxID: txID, Timestamp: ts.UTC().Format(time.RFC3339Nano), IsDelete: del, Value: string(v)})
	}
	return kv, hist, rows.Err()
}

// ClockOffset returns the persisted dev clock offset.
func (s *Store) ClockOffset(ctx context.Context) (time.Duration, error) {
	var sec int64
	err := s.Pool.QueryRow(ctx, `SELECT offset_seconds FROM dev_clock WHERE id=1`).Scan(&sec)
	if err != nil {
		if notFound(err) == ErrNotFound {
			return 0, nil
		}
		return 0, err
	}
	return time.Duration(sec) * time.Second, nil
}

// SetClockOffset persists the dev clock offset.
func (s *Store) SetClockOffset(ctx context.Context, d time.Duration) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO dev_clock (id, offset_seconds) VALUES (1,$1) ON CONFLICT (id) DO UPDATE SET offset_seconds=EXCLUDED.offset_seconds`,
		int64(d/time.Second))
	return err
}
