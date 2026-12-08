// Package ledger defines the backend's view of the PaperSeal ledger. Two
// implementations exist: dev (in-process core logic + Postgres) and fabric
// (Hyperledger Fabric Gateway).
package ledger

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/paperseal/chaincode/core"
)

// Caller is the user on whose behalf a transaction is made.
type Caller struct {
	UserID string
	Role   string
	MSPID  string
}

// Ledger is the typed ledger API.
type Ledger interface {
	Mode() string
	Now(ctx context.Context) time.Time
	CreateExam(ctx context.Context, c Caller, in core.CreateExamInput) (*core.Exam, string, error)
	SealExam(ctx context.Context, c Caller, in core.SealExamInput) (*core.Exam, string, error)
	ReleaseShare(ctx context.Context, c Caller, examID, custodianID, shareHex, saltHex string) (*core.ReleaseResult, error)
	Handover(ctx context.Context, c Caller, in core.HandoverInput) (*core.CustodyEvent, error)
	LogPaperAccess(ctx context.Context, c Caller, examID string) (*core.AccessRecord, error)
	RecordLeakTrace(ctx context.Context, c Caller, in core.LeakTraceInput) (*core.LeakTrace, error)
	GetExam(ctx context.Context, c Caller, examID string) (*core.Exam, error)
	ListExams(ctx context.Context, c Caller) ([]core.Exam, error)
	GetShareCommitments(ctx context.Context, c Caller, examID string) ([]core.ShareCommitment, error)
	GetReleasedShares(ctx context.Context, c Caller, examID string) ([]core.ShareRelease, error)
	GetVariantCommitments(ctx context.Context, c Caller, examID string) ([]core.VariantCommitment, error)
	FindVariantByFingerprint(ctx context.Context, c Caller, examID, fpHash string) (*core.VariantCommitment, error)
	GetCustodyLog(ctx context.Context, c Caller, examID, centreID string) (*core.CustodyLog, error)
	GetReleaseAttempts(ctx context.Context, c Caller, examID string) ([]core.ReleaseAttempt, error)
	GetAuditTrail(ctx context.Context, c Caller, examID string) ([]core.AuditEvent, error)
	GetLeakTraces(ctx context.Context, c Caller, examID string) ([]core.LeakTrace, error)
	GetExamHistory(ctx context.Context, c Caller, examID string) ([]core.HistoryEntry, error)
	Close() error
}

// DevClock is implemented only by the dev ledger, for demoing the time-lock.
type DevClock interface {
	Offset() time.Duration
	Advance(ctx context.Context, d time.Duration) error
}

var errRe = regexp.MustCompile(`PSERR\|([A-Z_]+)\|([^\n]*)`)

// ParseError recovers a typed chaincode error from err (directly, or from the
// "PSERR|CODE|msg" text carried in Fabric gateway error details).
func ParseError(err error) *core.Error {
	if err == nil {
		return nil
	}
	if e, ok := core.AsError(err); ok {
		return e
	}
	if m := errRe.FindStringSubmatch(err.Error()); m != nil {
		msg := m[2]
		if i := strings.Index(msg, "; "); i >= 0 { // further joined gateway details
			msg = msg[:i]
		}
		return &core.Error{Code: m[1], Msg: strings.TrimRight(msg, `"}) `)}
	}
	return nil
}
