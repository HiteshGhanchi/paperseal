// Package contract exposes the PaperSeal core logic as a Fabric smart contract.
package contract

import (
	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
	"github.com/paperseal/chaincode/core"
)

// PaperSealContract is a thin wrapper: each method decodes its arguments and
// delegates to the Fabric-independent core package.
type PaperSealContract struct {
	contractapi.Contract
}

// CreateExam registers an exam. inputJSON is core.CreateExamInput.
func (c *PaperSealContract) CreateExam(ctx contractapi.TransactionContextInterface, inputJSON string) (*core.Exam, error) {
	var in core.CreateExamInput
	if err := core.DecodeInput(inputJSON, &in); err != nil {
		return nil, err
	}
	return core.CreateExam(newStub(ctx), in)
}

// SealExam commits paper hash, share commitments and variant commitments.
func (c *PaperSealContract) SealExam(ctx contractapi.TransactionContextInterface, inputJSON string) (*core.Exam, error) {
	var in core.SealExamInput
	if err := core.DecodeInput(inputJSON, &in); err != nil {
		return nil, err
	}
	return core.SealExam(newStub(ctx), in)
}

// ReleaseShare releases a key share. The share and salt are passed as
// transient data ("share", "salt") so rejected attempts never put them in a block.
func (c *PaperSealContract) ReleaseShare(ctx contractapi.TransactionContextInterface, examID, custodianID string) (*core.ReleaseResult, error) {
	tm, err := ctx.GetStub().GetTransient()
	if err != nil {
		return nil, &core.Error{Code: core.CodeInvalid, Msg: "cannot read transient data"}
	}
	share, ok1 := tm["share"]
	salt, ok2 := tm["salt"]
	if !ok1 || !ok2 {
		return nil, &core.Error{Code: core.CodeInvalid, Msg: "transient fields share and salt are required"}
	}
	return core.ReleaseShare(newStub(ctx), examID, custodianID, string(share), string(salt))
}

// Handover transfers custody. inputJSON is core.HandoverInput.
func (c *PaperSealContract) Handover(ctx contractapi.TransactionContextInterface, inputJSON string) (*core.CustodyEvent, error) {
	var in core.HandoverInput
	if err := core.DecodeInput(inputJSON, &in); err != nil {
		return nil, err
	}
	return core.Handover(newStub(ctx), in)
}

// LogPaperAccess records a centre opening its paper.
func (c *PaperSealContract) LogPaperAccess(ctx contractapi.TransactionContextInterface, examID string) (*core.AccessRecord, error) {
	return core.LogPaperAccess(newStub(ctx), examID)
}

// RecordLeakTrace stores a leak attribution. inputJSON is core.LeakTraceInput.
func (c *PaperSealContract) RecordLeakTrace(ctx contractapi.TransactionContextInterface, inputJSON string) (*core.LeakTrace, error) {
	var in core.LeakTraceInput
	if err := core.DecodeInput(inputJSON, &in); err != nil {
		return nil, err
	}
	return core.RecordLeakTrace(newStub(ctx), in)
}

// GetExam returns an exam.
func (c *PaperSealContract) GetExam(ctx contractapi.TransactionContextInterface, examID string) (*core.Exam, error) {
	return core.GetExam(newStub(ctx), examID)
}

// ListExams returns all exams.
func (c *PaperSealContract) ListExams(ctx contractapi.TransactionContextInterface) ([]core.Exam, error) {
	return core.ListExams(newStub(ctx))
}

// GetShareCommitments returns share commitments.
func (c *PaperSealContract) GetShareCommitments(ctx contractapi.TransactionContextInterface, examID string) ([]core.ShareCommitment, error) {
	return core.GetShareCommitments(newStub(ctx), examID)
}

// GetReleasedShares returns released shares.
func (c *PaperSealContract) GetReleasedShares(ctx contractapi.TransactionContextInterface, examID string) ([]core.ShareRelease, error) {
	return core.GetReleasedShares(newStub(ctx), examID)
}

// GetVariantCommitments returns variant commitments.
func (c *PaperSealContract) GetVariantCommitments(ctx contractapi.TransactionContextInterface, examID string) ([]core.VariantCommitment, error) {
	return core.GetVariantCommitments(newStub(ctx), examID)
}

// FindVariantByFingerprint looks up a centre by fingerprint hash.
func (c *PaperSealContract) FindVariantByFingerprint(ctx contractapi.TransactionContextInterface, examID, fpHash string) (*core.VariantCommitment, error) {
	return core.FindVariantByFingerprint(newStub(ctx), examID, fpHash)
}

// GetCustodyLog returns the custody chain of one centre.
func (c *PaperSealContract) GetCustodyLog(ctx contractapi.TransactionContextInterface, examID, centreID string) (*core.CustodyLog, error) {
	return core.GetCustodyLog(newStub(ctx), examID, centreID)
}

// GetReleaseAttempts returns all release attempts.
func (c *PaperSealContract) GetReleaseAttempts(ctx contractapi.TransactionContextInterface, examID string) ([]core.ReleaseAttempt, error) {
	return core.GetReleaseAttempts(newStub(ctx), examID)
}

// GetAuditTrail returns the audit trail.
func (c *PaperSealContract) GetAuditTrail(ctx contractapi.TransactionContextInterface, examID string) ([]core.AuditEvent, error) {
	return core.GetAuditTrail(newStub(ctx), examID)
}

// GetLeakTraces returns recorded leak traces.
func (c *PaperSealContract) GetLeakTraces(ctx contractapi.TransactionContextInterface, examID string) ([]core.LeakTrace, error) {
	return core.GetLeakTraces(newStub(ctx), examID)
}

// GetExamHistory returns the ledger history of the exam record.
func (c *PaperSealContract) GetExamHistory(ctx contractapi.TransactionContextInterface, examID string) ([]core.HistoryEntry, error) {
	return core.GetExamHistory(newStub(ctx), examID)
}
