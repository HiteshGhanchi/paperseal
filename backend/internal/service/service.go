// Package service implements PaperSeal's application workflows on top of the
// ledger, Postgres and the encrypted blob store.
package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/paperseal/backend/internal/blob"
	"github.com/paperseal/backend/internal/ledger"
	"github.com/paperseal/backend/internal/store"
	"github.com/paperseal/chaincode/core"
)

// Error is an application error carrying an HTTP status.
type Error struct {
	Status int
	Code   string
	Msg    string
}

func (e *Error) Error() string { return e.Code + ": " + e.Msg }

func fail(status int, code, format string, a ...any) error {
	return &Error{Status: status, Code: code, Msg: fmt.Sprintf(format, a...)}
}

// Service bundles dependencies.
type Service struct {
	DB        *store.Store
	Blob      blob.Store
	Ledger    ledger.Ledger
	MasterKey []byte
}

// Caller converts a user into a ledger caller.
func Caller(u *store.User) ledger.Caller {
	return ledger.Caller{UserID: u.ID, Role: u.Role, MSPID: u.MSPID}
}

// Object keys include a per-upload id so concurrent uploads never collide.
func objMaster(examID, uploadID string) string {
	return "exams/" + examID + "/" + uploadID + "/master.psl"
}
func objVariant(examID, uploadID, centreID string) string {
	return "exams/" + examID + "/" + uploadID + "/variants/" + centreID + ".psl"
}
func seedAAD(examID, centreID string) []byte {
	return []byte("paperseal/seed/v1|" + examID + "|" + centreID)
}

// ExamsFor lists the exams visible to a user.
func (s *Service) ExamsFor(ctx context.Context, u *store.User) ([]core.Exam, error) {
	all, err := s.Ledger.ListExams(ctx, Caller(u))
	if err != nil {
		return nil, err
	}
	out := make([]core.Exam, 0, len(all))
	for _, e := range all {
		switch u.Role {
		case core.RoleCustodian:
			if !contains(e.Custodians, u.ID) {
				continue
			}
		case core.RoleCentre:
			if !contains(e.Centres, u.ID) {
				continue
			}
		case core.RoleCourier:
			if e.Status == core.StatusCreated {
				continue
			}
		}
		out = append(out, e)
	}
	return out, nil
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// CreateExam creates an exam: off-chain row first, then the ledger, so a
// ledger rejection can be cleanly undone and a DB failure never orphans an
// on-chain exam.
func (s *Service) CreateExam(ctx context.Context, u *store.User, in core.CreateExamInput) (*core.Exam, error) {
	in.CustodianMSPs = make([]string, 0, len(in.Custodians))
	for _, id := range in.Custodians {
		cu, err := s.userWithRole(ctx, id, core.RoleCustodian)
		if err != nil {
			return nil, err
		}
		in.CustodianMSPs = append(in.CustodianMSPs, cu.MSPID)
	}
	for _, id := range in.Centres {
		if _, err := s.userWithRole(ctx, id, core.RoleCentre); err != nil {
			return nil, err
		}
	}
	st, err := parseRFC3339(in.StartTime)
	if err != nil {
		return nil, fail(http.StatusBadRequest, "INVALID", "startTime must be RFC3339")
	}
	if err := s.DB.InsertExam(ctx, store.ExamRow{ID: in.ExamID, Title: in.Title, StartTime: st, K: in.K, N: len(in.Custodians),
		CreatedBy: u.ID}); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, fail(http.StatusConflict, "CONFLICT", "exam %s already exists", in.ExamID)
		}
		return nil, err
	}
	e, txID, err := s.Ledger.CreateExam(ctx, Caller(u), in)
	if err != nil {
		if ledger.ParseError(err) != nil {
			_ = s.DB.DeleteExam(context.Background(), in.ExamID)
		}
		return nil, err
	}
	_ = s.DB.SetCreateTx(ctx, e.ExamID, txID)
	return e, nil
}

func (s *Service) userWithRole(ctx context.Context, id, role string) (*store.User, error) {
	u, err := s.DB.GetUser(ctx, id)
	if err != nil || u.Role != role {
		return nil, fail(http.StatusBadRequest, "INVALID", "%s is not a registered %s", id, role)
	}
	return u, nil
}

// Handover validates the recipient off-chain (a mistyped id would strand the
// packet forever, since nobody could sign the next handover) and submits it.
func (s *Service) Handover(ctx context.Context, u *store.User, in core.HandoverInput) (*core.CustodyEvent, error) {
	to, err := s.DB.GetUser(ctx, in.To)
	ok := err == nil && (to.Role == core.RoleCourier || to.Role == core.RoleBoard || (to.Role == core.RoleCentre && to.ID == in.CentreID))
	if !ok {
		return nil, fail(http.StatusBadRequest, "INVALID", "%s cannot receive this packet: hand over to a courier, the board, or centre %s itself", in.To, in.CentreID)
	}
	return s.Ledger.Handover(ctx, Caller(u), in)
}

// ExamDetail is the combined on/off-chain view of an exam.
type ExamDetail struct {
	Exam             *core.Exam               `json:"exam"`
	Paper            *PaperInfo               `json:"paper"`
	ShareCommitments []core.ShareCommitment   `json:"shareCommitments"`
	Variants         []core.VariantCommitment `json:"variants,omitempty"`
	LedgerTime       string                   `json:"ledgerTime"`
}

// PaperInfo is public paper metadata.
type PaperInfo struct {
	CiphertextHash string `json:"ciphertextHash"`
	KeyCommitment  string `json:"keyCommitment"`
	QuestionCount  int    `json:"questionCount"`
	SealTx         string `json:"sealTx"`
}

// Detail returns an exam's detail view.
func (s *Service) Detail(ctx context.Context, u *store.User, examID string) (*ExamDetail, error) {
	c := Caller(u)
	e, err := s.Ledger.GetExam(ctx, c, examID)
	if err != nil {
		return nil, err
	}
	d := &ExamDetail{Exam: e, LedgerTime: s.Ledger.Now(ctx).Format("2006-01-02T15:04:05Z07:00")}
	if p, err := s.DB.GetPaper(ctx, examID); err == nil {
		d.Paper = &PaperInfo{CiphertextHash: p.CiphertextHash, KeyCommitment: p.KeyCommitment, QuestionCount: p.QuestionCount, SealTx: p.SealTx}
	}
	if d.ShareCommitments, err = s.Ledger.GetShareCommitments(ctx, c, examID); err != nil {
		return nil, err
	}
	if u.Role == core.RoleBoard || u.Role == core.RoleInvestigator {
		if d.Variants, err = s.Ledger.GetVariantCommitments(ctx, c, examID); err != nil {
			return nil, err
		}
	}
	return d, nil
}
