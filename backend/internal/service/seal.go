package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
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

// UploadPaper encrypts the paper and every centre variant under a fresh key K,
// splits K k-of-n among custodians, and seals all commitments on the ledger in
// one transaction. K is never stored.
func (s *Service) UploadPaper(ctx context.Context, u *store.User, examID string, p paper.Paper) (res *SealResult, err error) {
	if err := p.Validate(); err != nil {
		return nil, fail(http.StatusBadRequest, "INVALID", "%v", err)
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

	key, err := pcrypto.NewKey()
	if err != nil {
		return nil, err
	}
	defer pcrypto.Zero(key)

	var written []string
	defer func() { // best-effort cleanup if sealing fails
		if err != nil {
			for _, k := range written {
				_ = s.Blob.Delete(context.Background(), k)
			}
		}
	}()
	put := func(k string, b []byte) error {
		if err := s.Blob.Put(ctx, k, b); err != nil {
			return err
		}
		written = append(written, k)
		return nil
	}

	master, _ := p.Marshal()
	mblob, err := pcrypto.Seal(key, master, pcrypto.AAD(examID, "master"))
	if err != nil {
		return nil, err
	}
	if err := put(objMaster(examID), mblob); err != nil {
		return nil, err
	}
	paperRow := store.PaperRow{ExamID: examID, ObjectKey: objMaster(examID), CiphertextHash: pcrypto.SHA256Hex(mblob),
		KeyCommitment: pcrypto.KeyCommitment(key), Skeleton: p.Skeleton(), QuestionCount: len(p.Questions)}

	in := core.SealExamInput{ExamID: examID, PaperHash: paperRow.CiphertextHash, KeyCommitment: paperRow.KeyCommitment}
	var varRows []store.VariantRow
	for _, centre := range exam.Centres {
		seed, err := pcrypto.RandomBytes(32)
		if err != nil {
			return nil, err
		}
		ord := variant.Generate(paperRow.Skeleton, seed)
		vp := variant.Apply(p, ord)
		vb, _ := vp.Marshal()
		vblob, err := pcrypto.Seal(key, vb, pcrypto.AAD(examID, "variant:"+centre))
		if err != nil {
			return nil, err
		}
		if err := put(objVariant(examID, centre), vblob); err != nil {
			return nil, err
		}
		seedEnc, err := pcrypto.Seal(s.MasterKey, seed, seedAAD(examID, centre))
		if err != nil {
			return nil, err
		}
		vc := core.VariantCommitment{CentreID: centre, FingerprintHash: variant.FingerprintHash(ord), CiphertextHash: pcrypto.SHA256Hex(vblob)}
		in.Variants = append(in.Variants, vc)
		varRows = append(varRows, store.VariantRow{ExamID: examID, CentreID: centre, SeedEnc: seedEnc,
			FingerprintHash: vc.FingerprintHash, ObjectKey: objVariant(examID, centre), CiphertextHash: vc.CiphertextHash})
	}

	shares, err := pcrypto.Split(key, exam.N, exam.K)
	if err != nil {
		return nil, err
	}
	var shareRows []store.SharedRow
	for i, cid := range exam.Custodians {
		cu, err := s.DB.GetUser(ctx, cid)
		if err != nil || len(cu.BoxPublic) != 32 {
			return nil, fail(http.StatusBadRequest, "INVALID", "custodian %s has no public key", cid)
		}
		salt, err := pcrypto.RandomBytes(16)
		if err != nil {
			return nil, err
		}
		x := int(shares[i][len(shares[i])-1])
		payload, _ := json.Marshal(SharePayload{V: 1, ExamID: examID, CustodianID: cid, X: x,
			Share: hex.EncodeToString(shares[i]), Salt: hex.EncodeToString(salt)})
		var pub [32]byte
		copy(pub[:], cu.BoxPublic)
		sealed, err := pcrypto.SealTo(&pub, payload)
		pcrypto.Zero(payload)
		if err != nil {
			return nil, err
		}
		commit := core.ShareCommitmentHash(shares[i], salt)
		pcrypto.Zero(shares[i])
		in.Shares = append(in.Shares, core.ShareCommitment{CustodianID: cid, X: x, Commitment: commit, SealedShareHash: pcrypto.SHA256Hex(sealed)})
		shareRows = append(shareRows, store.SharedRow{ExamID: examID, CustodianID: cid, X: x, Sealed: sealed,
			SealedHash: pcrypto.SHA256Hex(sealed), Commitment: commit})
	}

	err = s.DB.InTx(ctx, func(tx pgx.Tx) error {
		if err := store.InsertSealed(ctx, tx, paperRow, shareRows, varRows); err != nil {
			return err
		}
		sealed, txID, err := s.Ledger.SealExam(ctx, c, in)
		if err != nil {
			return err
		}
		res = &SealResult{Exam: sealed, PaperHash: in.PaperHash, KeyCommitment: in.KeyCommitment, Variants: in.Variants, TxID: txID}
		return store.SetSealTx(ctx, tx, examID, txID)
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
