package core

import "fmt"

// RecordLeakTrace stores an investigator's attribution. For EXACT matches the
// chaincode itself re-checks the fingerprint index, so a centre can only be
// accused exactly if its pre-committed fingerprint matches.
func RecordLeakTrace(s Stub, in LeakTraceInput) (*LeakTrace, error) {
	id, err := requireRole(s, RoleInvestigator)
	if err != nil {
		return nil, err
	}
	e, err := loadExam(s, in.ExamID)
	if err != nil {
		return nil, err
	}
	if e.Status == StatusCreated {
		return nil, errf(CodeState, "exam is not sealed")
	}
	if err := validID("traceId", in.TraceID); err != nil {
		return nil, err
	}
	if err := validHash("observedHash", in.ObservedHash); err != nil {
		return nil, err
	}
	if in.ScoreBP < 0 || in.ScoreBP > 10000 {
		return nil, errf(CodeInvalid, "scoreBp must be 0..10000")
	}
	switch in.Method {
	case MethodExact:
		if err := validHash("fingerprintHash", in.FingerprintHash); err != nil {
			return nil, err
		}
		v, err := lookupFingerprint(s, in.ExamID, in.FingerprintHash)
		if err != nil {
			return nil, err
		}
		if v.CentreID != in.MatchedCentreID {
			return nil, errf(CodeInvalid, "fingerprint belongs to %s, not %s", v.CentreID, in.MatchedCentreID)
		}
		in.VerifiedOnChain = true
	case MethodBestMatch:
		// A statistical match is never "verified". The backend must submit the
		// full fingerprint it regenerated for the accused centre, and it must
		// equal that centre's pre-committed fingerprint: this proves the seed
		// used for scoring is the one committed before the exam.
		if err := validHash("fingerprintHash", in.FingerprintHash); err != nil {
			return nil, err
		}
		v, err := loadVariant(s, in.ExamID, in.MatchedCentreID)
		if err != nil {
			return nil, err
		}
		if v.FingerprintHash != in.FingerprintHash {
			return nil, errf(CodeInvalid, "regenerated fingerprint does not match the commitment for %s", in.MatchedCentreID)
		}
		in.VerifiedOnChain = false
	case MethodInconclusive:
		in.MatchedCentreID, in.FingerprintHash, in.VerifiedOnChain = "", "", false
	default:
		return nil, errf(CodeInvalid, "unknown method %q", in.Method)
	}
	k, err := key(s, ObjLeak, in.ExamID, in.TraceID)
	if err != nil {
		return nil, err
	}
	if b, err := s.GetState(k); err != nil {
		return nil, errf(CodeInternal, "get state: %v", err)
	} else if b != nil {
		return nil, errf(CodeConflict, "trace %s already exists", in.TraceID)
	}
	ts, err := s.TxTime()
	if err != nil {
		return nil, errf(CodeInternal, "tx time: %v", err)
	}
	lt := LeakTrace{DocType: "leak", ExamID: in.ExamID, TraceID: in.TraceID, Investigator: id.PID,
		ObservedHash: in.ObservedHash, FingerprintHash: in.FingerprintHash, MatchedCentreID: in.MatchedCentreID,
		Method: in.Method, ScoreBP: in.ScoreBP, VerifiedOnChain: in.VerifiedOnChain, TxID: s.TxID(), Timestamp: fmtTime(ts)}
	if err := putJSON(s, k, lt); err != nil {
		return nil, err
	}
	detail := fmt.Sprintf("method=%s centre=%s score=%d verified=%t", lt.Method, lt.MatchedCentreID, lt.ScoreBP, lt.VerifiedOnChain)
	if err := appendAudit(s, in.ExamID, AuditLeakTrace, id, detail); err != nil {
		return nil, err
	}
	return &lt, nil
}

// GetLeakTraces lists recorded leak traces.
func GetLeakTraces(s Stub, examID string) ([]LeakTrace, error) {
	if _, err := requireRole(s, RoleBoard, RoleInvestigator); err != nil {
		return nil, err
	}
	if _, err := loadExam(s, examID); err != nil {
		return nil, err
	}
	out, err := listJSON[LeakTrace](s, ObjLeak, examID)
	if err != nil {
		return nil, err
	}
	sortByTime(out, func(l LeakTrace) (string, string) { return l.Timestamp, l.TxID })
	return out, nil
}
