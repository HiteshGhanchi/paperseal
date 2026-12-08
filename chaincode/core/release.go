package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// MaxClockSkew bounds how far a client-chosen tx timestamp may be from the
// endorsing peer's clock. It stops a client from back- or forward-dating.
const MaxClockSkew = 5 * time.Minute

// ShareCommitmentHash is the commitment scheme: hex(sha256(share || salt)).
func ShareCommitmentHash(share, salt []byte) string {
	h := sha256.New()
	h.Write(share)
	h.Write(salt)
	return hex.EncodeToString(h.Sum(nil))
}

// ReleaseShare is the time-locked release of a custodian's key share.
//
// Policy rejections do NOT return an error: they are committed as a
// ReleaseAttempt so that early or unauthorised attempts are permanently on the
// ledger. The share arrives as transient data (never in a block) and is only
// looked at once the time-lock has passed, so an early attempt can be made
// without sending the share to any peer and reveals nothing about validity.
func ReleaseShare(s Stub, examID, custodianID, shareHex, saltHex string) (*ReleaseResult, error) {
	e, err := loadExam(s, examID)
	if err != nil {
		return nil, err
	}
	if err := validID("custodianId", custodianID); err != nil {
		return nil, err
	}
	id, err := s.Caller()
	if err != nil {
		return nil, errf(CodeForbidden, "cannot read caller identity: %v", err)
	}
	txTime, err := s.TxTime()
	if err != nil {
		return nil, errf(CodeInternal, "tx time: %v", err)
	}
	start, _ := parseTime("startTime", e.StartTime)
	relKey, err := key(s, ObjRelease, examID, custodianID)
	if err != nil {
		return nil, err
	}
	idx := indexOf(e.Custodians, custodianID)
	wantMSP := ""
	if idx >= 0 && idx < len(e.CustodianMSPs) {
		wantMSP = e.CustodianMSPs[idx]
	}

	// Every detail string below depends only on the transaction (never on the
	// endorsing peer's clock), so all endorsers produce identical write sets.
	outcome, detail := OutcomeAccepted, ""
	var sc ShareCommitment
	peerNow := s.PeerTime()
	skew := peerNow.Sub(txTime)
	switch {
	case idx < 0:
		outcome, detail = OutcomeUnauthorized, fmt.Sprintf("%s is not a custodian of this exam", custodianID)
	case id.Role != RoleCustodian || id.PID != custodianID || id.MSPID != wantMSP || !RoleMSPAllowed(id.Role, id.MSPID):
		outcome, detail = OutcomeUnauthorized, fmt.Sprintf("caller %s (%s, %s) is not custodian %s (%s)", id.PID, id.Role, id.MSPID, custodianID, wantMSP)
	case skew > MaxClockSkew || skew < -MaxClockSkew:
		outcome, detail = OutcomeClockSkew, fmt.Sprintf("tx time outside +/-%s of peer clock", MaxClockSkew)
	case e.Status != StatusSealed && e.Status != StatusOpen:
		outcome, detail = OutcomeState, "exam is "+e.Status
	case txTime.Before(start) || peerNow.Before(start):
		// Both the client-chosen tx time and the peer clock must have passed
		// the start time, so forward-dating within the skew window gains nothing.
		left := start.Sub(txTime)
		if left < 0 {
			left = 0
		}
		outcome, detail = OutcomeTimelock, fmt.Sprintf("%s before start time", left.Round(time.Second))
	default:
		if b, err := s.GetState(relKey); err != nil {
			return nil, errf(CodeInternal, "get state: %v", err)
		} else if b != nil {
			outcome, detail = OutcomeDuplicate, "share already released"
			break
		}
		// The share is only inspected after the time-lock has passed; early
		// attempts need not (and should not) carry it at all.
		share, err1 := validHex("share", shareHex, 2, 512)
		salt, err2 := validHex("salt", saltHex, 32, 32)
		if err1 != nil || err2 != nil {
			outcome, detail = OutcomeBadShare, "share/salt missing or malformed"
			break
		}
		sk, err := key(s, ObjShare, examID, custodianID)
		if err != nil {
			return nil, err
		}
		ok, err := getJSON(s, sk, &sc)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errf(CodeInternal, "missing share commitment for %s", custodianID)
		}
		if ShareCommitmentHash(share, salt) != sc.Commitment {
			outcome, detail = OutcomeBadShare, "share does not match on-chain commitment"
		}
	}

	auditType := AuditReleaseAttempt
	if outcome == OutcomeAccepted {
		rel := ShareRelease{DocType: "release", ExamID: examID, CustodianID: custodianID, X: sc.X,
			Share: shareHex, Salt: saltHex, ReleasedBy: id.PID, ReleasedAt: fmtTime(txTime), TxID: s.TxID()}
		if err := putJSON(s, relKey, rel); err != nil {
			return nil, err
		}
		e.ReleasedCount++
		if e.ReleasedCount == e.K {
			e.Status = StatusOpen
			e.OpenedAt = fmtTime(txTime)
			auditType = AuditExamOpened
		}
		if err := saveExam(s, e); err != nil {
			return nil, err
		}
		detail = fmt.Sprintf("released %d/%d", e.ReleasedCount, e.K)
	}

	att := ReleaseAttempt{DocType: "attempt", ExamID: examID, CustodianID: custodianID, TxID: s.TxID(),
		TxTime: fmtTime(txTime), Caller: id.PID, CallerMSP: id.MSPID, Outcome: outcome, Detail: detail}
	ak, err := key(s, ObjAttempt, examID, s.TxID())
	if err != nil {
		return nil, err
	}
	if err := putJSON(s, ak, att); err != nil {
		return nil, err
	}
	if err := appendAudit(s, examID, auditType, id, outcome+": custodian="+custodianID+" "+detail); err != nil {
		return nil, err
	}
	return &ReleaseResult{Accepted: outcome == OutcomeAccepted, Outcome: outcome,
		ReleasedCount: e.ReleasedCount, K: e.K, Status: e.Status, TxID: s.TxID()}, nil
}

// GetReleasedShares returns the shares released so far (board, centres).
func GetReleasedShares(s Stub, examID string) ([]ShareRelease, error) {
	id, err := requireRole(s, RoleBoard, RoleCentre)
	if err != nil {
		return nil, err
	}
	e, err := loadExam(s, examID)
	if err != nil {
		return nil, err
	}
	if id.Role == RoleCentre && !contains(e.Centres, id.PID) {
		return nil, errf(CodeForbidden, "centre is not part of this exam")
	}
	return listJSON[ShareRelease](s, ObjRelease, examID)
}

// GetReleaseAttempts returns every release attempt in time order.
func GetReleaseAttempts(s Stub, examID string) ([]ReleaseAttempt, error) {
	if _, err := requireRole(s, RoleBoard, RoleInvestigator); err != nil {
		return nil, err
	}
	if _, err := loadExam(s, examID); err != nil {
		return nil, err
	}
	out, err := listJSON[ReleaseAttempt](s, ObjAttempt, examID)
	if err != nil {
		return nil, err
	}
	sortByTime(out, func(a ReleaseAttempt) (string, string) { return a.TxTime, a.TxID })
	return out, nil
}
