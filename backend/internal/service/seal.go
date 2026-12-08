package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"time"

	"github.com/paperseal/backend/internal/ledger"
	"github.com/paperseal/backend/internal/paper"
	"github.com/paperseal/backend/internal/pcrypto"
	"github.com/paperseal/backend/internal/store"
	"github.com/paperseal/backend/internal/variant"
	"github.com/paperseal/chaincode/core"
)

func parseRFC3339(s string) (time.Time, error) { return time.Parse(time.RFC3339, s) }

// SharePayload is what gets sealed to each custodian.
type SharePayload struct {
	V           int    `json:"v"`
	ExamID      string `json:"examId"`
	CustodianID string `json:"custodianId"`
	X           int    `json:"x"`
	Share       string `json:"share"`
	Salt        string `json:"salt"`
}

// SealResult is returned after a paper is uploaded and sealed.
type SealResult struct {
	Exam          *core.Exam               `json:"exam"`
	PaperHash     string                   `json:"paperHash"`
	KeyCommitment string                   `json:"keyCommitment"`
	Variants      []core.VariantCommitment `json:"variants"`
	TxID          string                   `json:"txId"`
}

// minOrderingLog10 is the minimum size (as log10) of a paper's variant space.
// Smaller papers would make centre fingerprints collide and be enumerable.
const minOrderingLog10 = 6

func orderingSpaceLog10(skel paper.Skeleton) float64 {
	lf := func(n int) float64 { v, _ := math.Lgamma(float64(n + 1)); return v / math.Ln10 }
	total := lf(len(skel))
	for _, q := range skel {
		total += lf(len(q.OptionIDs))
	}
	return total
}

// UploadPaper encrypts the paper and every centre variant under a fresh key K,
// splits K k-of-n among custodians, and seals all commitments on the ledger in
// one transaction. K is never stored.
//
// Failure handling: object keys are unique per upload attempt, and the papers
// row is committed as a per-exam claim BEFORE the ledger call, so a concurrent
// or repeated upload can never overwrite or delete a winning upload's data.
// Off-chain data is removed only when the ledger definitely rejected the seal.
func (s *Service) UploadPaper(ctx context.Context, u *store.User, examID string, p paper.Paper) (*SealResult, error) {
	if err := p.Validate(); err != nil {
		return nil, fail(http.StatusBadRequest, "INVALID", "%v", err)
	}
	skel := p.Skeleton()
	if orderingSpaceLog10(skel) < minOrderingLog10 {
		return nil, fail(http.StatusBadRequest, "INVALID", "paper too small: it needs enough questions/options for at least 10^%d distinct variants", minOrderingLog10)
	}
	c := Caller(u)
	exam, err := s.Ledger.GetExam(ctx, c, examID)
	if err != nil {
		return nil, err
	}
	if exam.Status != core.StatusCreated {
		return nil, fail(http.StatusConflict, "STATE", "exam is already %s", exam.Status)
	}
	if st, _ := parseRFC3339(exam.StartTime); !s.Ledger.Now(ctx).Before(st) {
		return nil, fail(http.StatusConflict, "STATE", "exam start time has passed")
	}
	if err := s.clearStaleClaim(ctx, examID); err != nil {
		return nil, err
	}

	key, err := pcrypto.NewKey()
	if err != nil {
		return nil, err
	}
	defer pcrypto.Zero(key)
	uploadID := hex.EncodeToString(mustRandom(6))

	var written []string
	cleanup := func() {
		for _, k := range written {
			_ = s.Blob.Delete(context.Background(), k)
		}
	}
	put := func(k string, b []byte) error {
		if err := s.Blob.Put(ctx, k, b); err != nil {
			return err
		}
		written = append(written, k)
		return nil
	}
	sealed, err := s.buildSeal(ctx, examID, uploadID, exam, p, skel, key, put)
	if err != nil {
		cleanup()
		return nil, err
	}

	// 1. Claim the exam off-chain (committed) before touching the ledger.
	if err := s.DB.InsertSealed(ctx, sealed.paper, sealed.shares, sealed.variants); err != nil {
		cleanup()
		if errors.Is(err, store.ErrConflict) {
			return nil, fail(http.StatusConflict, "CONFLICT", "another upload for this exam is in progress or already done")
		}
		return nil, err
	}
	// 2. Seal on the ledger.
	ex, txID, err := s.Ledger.SealExam(ctx, c, sealed.input)
	if err != nil {
		if ledger.ParseError(err) != nil { // definite chaincode rejection: undo off-chain state
			_ = s.DB.DeleteSealed(context.Background(), examID)
			cleanup()
			return nil, err
		}
		// Unknown outcome (timeout, network): keep everything. If the seal did
		// commit, the off-chain data matches it; otherwise the claim goes stale
		// and is cleared on the next attempt.
		log.Printf("seal of %s: ledger outcome unknown: %v", examID, err)
		return nil, fail(http.StatusServiceUnavailable, "LEDGER_UNKNOWN", "ledger did not confirm the seal; refresh the exam before retrying")
	}
	if err := s.DB.SetSealTx(ctx, examID, txID); err != nil {
		log.Printf("seal of %s committed in %s but recording tx id failed: %v", examID, txID, err)
	}
	return &SealResult{Exam: ex, PaperHash: sealed.input.PaperHash, KeyCommitment: sealed.input.KeyCommitment, Variants: sealed.input.Variants, TxID: txID}, nil
}

// staleClaimAge is how long an unconfirmed upload claim is kept before retry.
const staleClaimAge = 2 * time.Minute

// clearStaleClaim removes an earlier upload claim that never reached the
// ledger (the exam is still CREATED on-chain).
func (s *Service) clearStaleClaim(ctx context.Context, examID string) error {
	p, err := s.DB.GetPaper(ctx, examID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	if time.Since(p.UploadedAt) < staleClaimAge {
		return fail(http.StatusConflict, "CONFLICT", "an upload for this exam is in progress; try again in a few minutes")
	}
	vars, _ := s.DB.ListVariants(ctx, examID)
	if err := s.DB.DeleteSealed(ctx, examID); err != nil {
		return err
	}
	_ = s.Blob.Delete(ctx, p.ObjectKey)
	for _, v := range vars {
		_ = s.Blob.Delete(ctx, v.ObjectKey)
	}
	return nil
}

type sealBundle struct {
	paper    store.PaperRow
	shares   []store.SharedRow
	variants []store.VariantRow
	input    core.SealExamInput
}

func mustRandom(n int) []byte {
	b, err := pcrypto.RandomBytes(n)
	if err != nil {
		panic(err)
	}
	return b
}

// buildSeal encrypts the master and variants, splits and seals the key, and
// assembles the ledger input. It writes blobs through put.
func (s *Service) buildSeal(ctx context.Context, examID, uploadID string, exam *core.Exam, p paper.Paper, skel paper.Skeleton,
	key []byte, put func(string, []byte) error) (*sealBundle, error) {
	master, _ := p.Marshal()
	mblob, err := pcrypto.Seal(key, master, pcrypto.AAD(examID, "master"))
	pcrypto.Zero(master)
	if err != nil {
		return nil, err
	}
	mkey := objMaster(examID, uploadID)
	if err := put(mkey, mblob); err != nil {
		return nil, err
	}
	b := &sealBundle{paper: store.PaperRow{ExamID: examID, ObjectKey: mkey, CiphertextHash: pcrypto.SHA256Hex(mblob),
		KeyCommitment: pcrypto.KeyCommitment(key), Skeleton: skel, QuestionCount: len(p.Questions)}}
	b.input = core.SealExamInput{ExamID: examID, PaperHash: b.paper.CiphertextHash, KeyCommitment: b.paper.KeyCommitment}

	seenFP := map[string]bool{}
	for _, centre := range exam.Centres {
		var seed []byte
		var ord variant.Ordering
		var fp string
		for try := 0; ; try++ { // re-draw on the (rare) fingerprint collision
			seed = mustRandom(32)
			ord = variant.Generate(skel, seed)
			fp = variant.FingerprintHash(ord)
			if !seenFP[fp] {
				break
			}
			if try > 20 {
				return nil, fail(http.StatusBadRequest, "INVALID", "cannot generate distinct variants for every centre")
			}
		}
		seenFP[fp] = true
		vp := variant.Apply(p, ord)
		vb, _ := vp.Marshal()
		vblob, err := pcrypto.Seal(key, vb, pcrypto.AAD(examID, "variant:"+centre))
		pcrypto.Zero(vb)
		if err != nil {
			return nil, err
		}
		vkey := objVariant(examID, uploadID, centre)
		if err := put(vkey, vblob); err != nil {
			return nil, err
		}
		seedEnc, err := pcrypto.Seal(s.MasterKey, seed, seedAAD(examID, centre))
		pcrypto.Zero(seed)
		if err != nil {
			return nil, err
		}
		vc := core.VariantCommitment{CentreID: centre, FingerprintHash: fp, CiphertextHash: pcrypto.SHA256Hex(vblob)}
		b.input.Variants = append(b.input.Variants, vc)
		b.variants = append(b.variants, store.VariantRow{ExamID: examID, CentreID: centre, SeedEnc: seedEnc,
			FingerprintHash: fp, ObjectKey: vkey, CiphertextHash: vc.CiphertextHash})
	}

	shares, err := pcrypto.Split(key, exam.N, exam.K)
	if err != nil {
		return nil, err
	}
	for i, cid := range exam.Custodians {
		cu, err := s.DB.GetUser(ctx, cid)
		if err != nil || len(cu.BoxPublic) != 32 {
			return nil, fail(http.StatusBadRequest, "INVALID", "custodian %s has no public key", cid)
		}
		salt := mustRandom(16)
		x := int(shares[i][len(shares[i])-1])
		payload, _ := json.Marshal(SharePayload{V: 1, ExamID: examID, CustodianID: cid, X: x,
			Share: hex.EncodeToString(shares[i]), Salt: hex.EncodeToString(salt)})
		var pub [32]byte
		copy(pub[:], cu.BoxPublic)
		sealedShare, err := pcrypto.SealTo(&pub, payload)
		pcrypto.Zero(payload)
		if err != nil {
			return nil, err
		}
		commit := core.ShareCommitmentHash(shares[i], salt)
		pcrypto.Zero(shares[i])
		b.input.Shares = append(b.input.Shares, core.ShareCommitment{CustodianID: cid, X: x, Commitment: commit, SealedShareHash: pcrypto.SHA256Hex(sealedShare)})
		b.shares = append(b.shares, store.SharedRow{ExamID: examID, CustodianID: cid, X: x, Sealed: sealedShare,
			SealedHash: pcrypto.SHA256Hex(sealedShare), Commitment: commit})
	}
	return b, nil
}
