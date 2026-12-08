package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/paperseal/backend/internal/paper"
	"github.com/paperseal/backend/internal/pcrypto"
	"github.com/paperseal/backend/internal/store"
	"github.com/paperseal/chaincode/core"
)

// MyShare is a custodian's view of their share.
type MyShare struct {
	X               int    `json:"x"`
	Commitment      string `json:"commitment"`
	SealedShareHash string `json:"sealedShareHash"`
	Released        bool   `json:"released"`
	ReleaseTx       string `json:"releaseTx"`
}

// GetMyShare returns the caller's share metadata.
func (s *Service) GetMyShare(ctx context.Context, u *store.User, examID string) (*MyShare, error) {
	r, err := s.DB.GetShare(ctx, examID, u.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, fail(http.StatusNotFound, "NOT_FOUND", "no share for you in exam %s", examID)
	} else if err != nil {
		return nil, err
	}
	return &MyShare{X: r.X, Commitment: r.Commitment, SealedShareHash: r.SealedHash, Released: r.ReleaseTx != "", ReleaseTx: r.ReleaseTx}, nil
}

// ReleaseShare unseals the custodian's share with their password and submits
// it to the ledger, which enforces the time-lock and logs the attempt.
func (s *Service) ReleaseShare(ctx context.Context, u *store.User, examID, password string) (*core.ReleaseResult, error) {
	full, err := s.DB.GetUser(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if len(full.BoxPublic) != 32 {
		return nil, fail(http.StatusForbidden, "FORBIDDEN", "user has no custodian key")
	}
	row, err := s.DB.GetShare(ctx, examID, u.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, fail(http.StatusNotFound, "NOT_FOUND", "no share for you in exam %s", examID)
	} else if err != nil {
		return nil, err
	}
	// The sealed share must be byte-for-byte the one committed at seal time.
	scs, err := s.Ledger.GetShareCommitments(ctx, Caller(u), examID)
	if err != nil {
		return nil, err
	}
	matched := false
	for _, sc := range scs {
		if sc.CustodianID == u.ID && sc.SealedShareHash == pcrypto.SHA256Hex(row.Sealed) {
			matched = true
		}
	}
	if !matched {
		return nil, fail(http.StatusInternalServerError, "INTEGRITY", "stored sealed share does not match its on-chain hash")
	}
	priv, err := pcrypto.UnwrapPrivateKey(full.BoxPrivateEnc, full.KDFSalt, password)
	if err != nil {
		return nil, fail(http.StatusUnauthorized, "UNAUTHORIZED", "wrong password")
	}
	defer pcrypto.Zero(priv[:])
	var pub [32]byte
	copy(pub[:], full.BoxPublic)
	pt, err := pcrypto.OpenSealed(&pcrypto.BoxKeyPair{Public: &pub, Private: priv}, row.Sealed)
	if err != nil {
		return nil, fail(http.StatusInternalServerError, "INTERNAL", "cannot open sealed share")
	}
	defer pcrypto.Zero(pt)
	var p SharePayload
	if err := json.Unmarshal(pt, &p); err != nil || p.ExamID != examID || p.CustodianID != u.ID {
		return nil, fail(http.StatusInternalServerError, "INTERNAL", "sealed share does not belong to this exam/custodian")
	}
	// Before the start time the attempt is submitted WITHOUT the share: the
	// chaincode still records it (REJECTED_TIMELOCK) but no peer of any
	// organisation ever receives the share early.
	exam, err := s.Ledger.GetExam(ctx, Caller(u), examID)
	if err != nil {
		return nil, err
	}
	share, salt := p.Share, p.Salt
	if st, _ := parseRFC3339(exam.StartTime); s.Ledger.Now(ctx).Before(st) {
		share, salt = "", ""
	}
	res, err := s.Ledger.ReleaseShare(ctx, Caller(u), examID, u.ID, share, salt)
	if err != nil {
		return nil, err
	}
	if res.Accepted {
		if err := s.DB.SetReleaseTx(ctx, examID, u.ID, res.TxID); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// VariantView is a decrypted centre paper with verification results.
type VariantView struct {
	Variant  paper.Paper     `json:"variant"`
	Verified map[string]bool `json:"verified"`
	AccessTx string          `json:"accessTx"`
}

// DecryptVariant reconstructs K from released shares, checks it against the
// on-chain key commitment, checks the ciphertext against its on-chain hash,
// decrypts the centre's variant and logs the access on the ledger.
func (s *Service) DecryptVariant(ctx context.Context, u *store.User, examID string) (*VariantView, error) {
	c := Caller(u)
	exam, err := s.Ledger.GetExam(ctx, c, examID)
	if err != nil {
		return nil, err
	}
	if !contains(exam.Centres, u.ID) {
		return nil, fail(http.StatusForbidden, "FORBIDDEN", "you are not a centre of this exam")
	}
	rel, err := s.Ledger.GetReleasedShares(ctx, c, examID)
	if err != nil {
		return nil, err
	}
	if len(rel) < exam.K {
		return nil, fail(http.StatusLocked, "LOCKED", "only %d of %d key shares released; paper is still sealed", len(rel), exam.K)
	}
	shares := make([][]byte, 0, len(rel))
	for _, r := range rel {
		b, err := hex.DecodeString(r.Share)
		if err != nil {
			return nil, err
		}
		shares = append(shares, b)
	}
	key, err := pcrypto.Combine(shares)
	if err != nil {
		return nil, err
	}
	defer pcrypto.Zero(key)
	if pcrypto.KeyCommitment(key) != exam.KeyCommitment {
		return nil, fail(http.StatusInternalServerError, "INTEGRITY", "reconstructed key does not match on-chain commitment")
	}
	vcs, err := s.Ledger.GetVariantCommitments(ctx, c, examID)
	if err != nil || len(vcs) != 1 {
		return nil, fail(http.StatusInternalServerError, "INTEGRITY", "variant commitment missing")
	}
	vrow, err := s.DB.GetVariant(ctx, examID, u.ID)
	if err != nil {
		return nil, err
	}
	blobData, err := s.Blob.Get(ctx, vrow.ObjectKey)
	if err != nil {
		return nil, err
	}
	if pcrypto.SHA256Hex(blobData) != vcs[0].CiphertextHash {
		return nil, fail(http.StatusInternalServerError, "INTEGRITY", "ciphertext was modified: hash does not match ledger")
	}
	pt, err := pcrypto.Open(key, blobData, pcrypto.AAD(examID, "variant:"+u.ID))
	if err != nil {
		return nil, fail(http.StatusInternalServerError, "INTEGRITY", "decryption failed")
	}
	var v paper.Paper
	if err := json.Unmarshal(pt, &v); err != nil {
		return nil, err
	}
	acc, err := s.Ledger.LogPaperAccess(ctx, c, examID)
	if err != nil {
		return nil, err
	}
	return &VariantView{Variant: v, Verified: map[string]bool{"keyCommitment": true, "ciphertextHash": true}, AccessTx: acc.TxID}, nil
}
