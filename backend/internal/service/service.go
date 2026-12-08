// Package service implements PaperSeal's application workflows on top of the
// ledger, Postgres and the encrypted blob store.
package service

import (
	"context"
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

func objMaster(examID string) string { return "exams/" + examID + "/master.psl" }
func objVariant(examID, centreID string) string {
	return "exams/" + examID + "/variants/" + centreID + ".psl"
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

// CreateExam creates an exam on the ledger and mirrors it in Postgres.
func (s *Service) CreateExam(ctx context.Context, u *store.User, in core.CreateExamInput) (*core.Exam, error) {
	for _, id := range in.Custodians {
		if err := s.requireRole(ctx, id, core.RoleCustodian); err != nil {
			return nil, err
		}
	}
	for _, id := range in.Centres {
		if err := s.requireRole(ctx, id, core.RoleCentre); err != nil {
			return nil, err
		}
	}
	e, txID, err := s.Ledger.CreateExam(ctx, Caller(u), in)
	if err != nil {
		return nil, err
	}
	st, _ := parseRFC3339(e.StartTime)
	if err := s.DB.InsertExam(ctx, store.ExamRow{ID: e.ExamID, Title: e.Title, StartTime: st, K: e.K, N: e.N,
		CreatedBy: u.ID, CreateTx: txID}); err != nil {
		return nil, err
	}
	return e, nil
}

func (s *Service) requireRole(ctx context.Context, id, role string) error {
	u, err := s.DB.GetUser(ctx, id)
	if err != nil || u.Role != role {
		return fail(http.StatusBadRequest, "INVALID", "%s is not a registered %s", id, role)
	}
	return nil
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
