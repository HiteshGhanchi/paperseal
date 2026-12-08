package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/paperseal/backend/internal/paper"
)

// User is an application user.
type User struct {
	ID            string `json:"id"`
	DisplayName   string `json:"displayName"`
	Role          string `json:"role"`
	MSPID         string `json:"msp"`
	PasswordHash  string `json:"-"`
	BoxPublic     []byte `json:"-"`
	BoxPrivateEnc []byte `json:"-"`
	KDFSalt       []byte `json:"-"`
}

const userCols = `id, display_name, role, msp_id, password_hash, box_public, box_private_enc, kdf_salt`

func scanUser(r pgx.Row) (*User, error) {
	var u User
	if err := r.Scan(&u.ID, &u.DisplayName, &u.Role, &u.MSPID, &u.PasswordHash, &u.BoxPublic, &u.BoxPrivateEnc, &u.KDFSalt); err != nil {
		return nil, notFound(err)
	}
	return &u, nil
}

// UpsertUserIfMissing inserts a user unless it exists.
func (s *Store) UpsertUserIfMissing(ctx context.Context, u *User) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO users (`+userCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (id) DO NOTHING`,
		u.ID, u.DisplayName, u.Role, u.MSPID, u.PasswordHash, u.BoxPublic, u.BoxPrivateEnc, u.KDFSalt)
	return err
}

// GetUser loads a user.
func (s *Store) GetUser(ctx context.Context, id string) (*User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id=$1`, id))
}

// ListUsers lists users, optionally filtered by role.
func (s *Store) ListUsers(ctx context.Context, role string) ([]User, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+userCols+` FROM users WHERE $1='' OR role=$1 ORDER BY id`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]User, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// ExamRow is the off-chain exam record.
type ExamRow struct {
	ID        string
	Title     string
	StartTime time.Time
	K, N      int
	CreatedBy string
	CreateTx  string
}

// InsertExam stores the off-chain exam row.
func (s *Store) InsertExam(ctx context.Context, e ExamRow) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO exams (id,title,start_time,k,n,created_by,create_tx) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		e.ID, e.Title, e.StartTime, e.K, e.N, e.CreatedBy, e.CreateTx)
	return err
}

// PaperRow is the off-chain paper record.
type PaperRow struct {
	ExamID         string
	ObjectKey      string
	CiphertextHash string
	KeyCommitment  string
	Skeleton       paper.Skeleton
	QuestionCount  int
	SealTx         string
}

// SharedRow is a sealed share for one custodian.
type SharedRow struct {
	ExamID, CustodianID string
	X                   int
	Sealed              []byte
	SealedHash          string
	Commitment          string
	ReleaseTx           string
}

// VariantRow is one centre's variant.
type VariantRow struct {
	ExamID, CentreID string
	SeedEnc          []byte
	FingerprintHash  string
	ObjectKey        string
	CiphertextHash   string
}

// InsertSealed stores paper, shares and variants in one transaction.
func InsertSealed(ctx context.Context, tx pgx.Tx, p PaperRow, shares []SharedRow, vars []VariantRow) error {
	skel, _ := json.Marshal(p.Skeleton)
	if _, err := tx.Exec(ctx, `INSERT INTO papers (exam_id,object_key,ciphertext_hash,key_commitment,skeleton,question_count,seal_tx)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, p.ExamID, p.ObjectKey, p.CiphertextHash, p.KeyCommitment, skel, p.QuestionCount, p.SealTx); err != nil {
		return err
	}
	for _, sh := range shares {
		if _, err := tx.Exec(ctx, `INSERT INTO sealed_shares (exam_id,custodian_id,x,sealed,sealed_hash,commitment) VALUES ($1,$2,$3,$4,$5,$6)`,
			sh.ExamID, sh.CustodianID, sh.X, sh.Sealed, sh.SealedHash, sh.Commitment); err != nil {
			return err
		}
	}
	for _, v := range vars {
		if _, err := tx.Exec(ctx, `INSERT INTO variants (exam_id,centre_id,seed_enc,fingerprint_hash,object_key,ciphertext_hash) VALUES ($1,$2,$3,$4,$5,$6)`,
			v.ExamID, v.CentreID, v.SeedEnc, v.FingerprintHash, v.ObjectKey, v.CiphertextHash); err != nil {
			return err
		}
	}
	return nil
}

// SetSealTx records the seal transaction id.
func SetSealTx(ctx context.Context, tx pgx.Tx, examID, txID string) error {
	_, err := tx.Exec(ctx, `UPDATE papers SET seal_tx=$2 WHERE exam_id=$1`, examID, txID)
	return err
}

// GetPaper loads the paper row.
func (s *Store) GetPaper(ctx context.Context, examID string) (*PaperRow, error) {
	var p PaperRow
	var skel []byte
	err := s.Pool.QueryRow(ctx, `SELECT exam_id,object_key,ciphertext_hash,key_commitment,skeleton,question_count,seal_tx FROM papers WHERE exam_id=$1`, examID).
		Scan(&p.ExamID, &p.ObjectKey, &p.CiphertextHash, &p.KeyCommitment, &skel, &p.QuestionCount, &p.SealTx)
	if err != nil {
		return nil, notFound(err)
	}
	if err := json.Unmarshal(skel, &p.Skeleton); err != nil {
		return nil, err
	}
	return &p, nil
}

// GetShare loads one custodian's sealed share.
func (s *Store) GetShare(ctx context.Context, examID, custodianID string) (*SharedRow, error) {
	var r SharedRow
	err := s.Pool.QueryRow(ctx, `SELECT exam_id,custodian_id,x,sealed,sealed_hash,commitment,release_tx FROM sealed_shares WHERE exam_id=$1 AND custodian_id=$2`,
		examID, custodianID).Scan(&r.ExamID, &r.CustodianID, &r.X, &r.Sealed, &r.SealedHash, &r.Commitment, &r.ReleaseTx)
	if err != nil {
		return nil, notFound(err)
	}
	return &r, nil
}

// SetReleaseTx records a custodian's accepted release.
func (s *Store) SetReleaseTx(ctx context.Context, examID, custodianID, txID string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE sealed_shares SET release_tx=$3 WHERE exam_id=$1 AND custodian_id=$2`, examID, custodianID, txID)
	return err
}

// ListVariants loads all variant rows of an exam.
func (s *Store) ListVariants(ctx context.Context, examID string) ([]VariantRow, error) {
	rows, err := s.Pool.Query(ctx, `SELECT exam_id,centre_id,seed_enc,fingerprint_hash,object_key,ciphertext_hash FROM variants WHERE exam_id=$1 ORDER BY centre_id`, examID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]VariantRow, 0)
	for rows.Next() {
		var v VariantRow
		if err := rows.Scan(&v.ExamID, &v.CentreID, &v.SeedEnc, &v.FingerprintHash, &v.ObjectKey, &v.CiphertextHash); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetVariant loads one centre's variant row.
func (s *Store) GetVariant(ctx context.Context, examID, centreID string) (*VariantRow, error) {
	var v VariantRow
	err := s.Pool.QueryRow(ctx, `SELECT exam_id,centre_id,seed_enc,fingerprint_hash,object_key,ciphertext_hash FROM variants WHERE exam_id=$1 AND centre_id=$2`,
		examID, centreID).Scan(&v.ExamID, &v.CentreID, &v.SeedEnc, &v.FingerprintHash, &v.ObjectKey, &v.CiphertextHash)
	if err != nil {
		return nil, notFound(err)
	}
	return &v, nil
}

// InsertLeakReport stores the investigator's input and result.
func (s *Store) InsertLeakReport(ctx context.Context, id, examID, investigator string, observed, result any, traceTx string) error {
	o, _ := json.Marshal(observed)
	r, _ := json.Marshal(result)
	_, err := s.Pool.Exec(ctx, `INSERT INTO leak_reports (id,exam_id,investigator_id,observed,result,trace_tx) VALUES ($1,$2,$3,$4,$5,$6)`,
		id, examID, investigator, o, r, traceTx)
	return err
}
