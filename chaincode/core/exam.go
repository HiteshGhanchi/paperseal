package core

import (
	"fmt"
	"sort"
)

const (
	maxCustodians = 16
	maxCentres    = 50
)

func loadExam(s Stub, examID string) (*Exam, error) {
	if err := validID("examId", examID); err != nil {
		return nil, err
	}
	k, err := key(s, ObjExam, examID)
	if err != nil {
		return nil, err
	}
	var e Exam
	ok, err := getJSON(s, k, &e)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errf(CodeNotFound, "exam %s not found", examID)
	}
	normaliseExam(&e)
	return &e, nil
}

func normaliseExam(e *Exam) {
	if e.Custodians == nil {
		e.Custodians = make([]string, 0)
	}
	if e.CustodianMSPs == nil {
		e.CustodianMSPs = make([]string, 0)
	}
	if e.Centres == nil {
		e.Centres = make([]string, 0)
	}
}

func saveExam(s Stub, e *Exam) error {
	k, err := key(s, ObjExam, e.ExamID)
	if err != nil {
		return err
	}
	return putJSON(s, k, e)
}

func uniqueIDs(field string, ids []string, min, max int) error {
	if len(ids) < min || len(ids) > max {
		return errf(CodeInvalid, "%s must have %d..%d entries", field, min, max)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if err := validID(field, id); err != nil {
			return err
		}
		if seen[id] {
			return errf(CodeInvalid, "duplicate %s %s", field, id)
		}
		seen[id] = true
	}
	return nil
}

// CreateExam registers a new exam with its custodians, threshold and centres.
func CreateExam(s Stub, in CreateExamInput) (*Exam, error) {
	id, err := requireRole(s, RoleBoard)
	if err != nil {
		return nil, err
	}
	if err := validID("examId", in.ExamID); err != nil {
		return nil, err
	}
	if err := lenBetween("title", in.Title, 1, 200); err != nil {
		return nil, err
	}
	start, err := parseTime("startTime", in.StartTime)
	if err != nil {
		return nil, err
	}
	now, err := s.TxTime()
	if err != nil {
		return nil, errf(CodeInternal, "tx time: %v", err)
	}
	if !start.After(now) {
		return nil, errf(CodeInvalid, "startTime must be in the future")
	}
	if err := uniqueIDs("custodian", in.Custodians, 2, maxCustodians); err != nil {
		return nil, err
	}
	if err := uniqueIDs("centre", in.Centres, 1, maxCentres); err != nil {
		return nil, err
	}
	if len(in.CustodianMSPs) != len(in.Custodians) {
		return nil, errf(CodeInvalid, "custodianMsps must list one organisation per custodian")
	}
	for i, m := range in.CustodianMSPs {
		if !RoleMSPAllowed(RoleCustodian, m) {
			return nil, errf(CodeInvalid, "custodian %s: organisation %q may not hold custodians", in.Custodians[i], m)
		}
	}
	n := len(in.Custodians)
	if in.K < 2 || in.K > n {
		return nil, errf(CodeInvalid, "threshold k must satisfy 2 <= k <= n (n=%d)", n)
	}
	k, err := key(s, ObjExam, in.ExamID)
	if err != nil {
		return nil, err
	}
	if b, err := s.GetState(k); err != nil {
		return nil, errf(CodeInternal, "get state: %v", err)
	} else if b != nil {
		return nil, errf(CodeConflict, "exam %s already exists", in.ExamID)
	}
	e := &Exam{
		DocType: "exam", ExamID: in.ExamID, Title: in.Title, StartTime: fmtTime(start),
		K: in.K, N: n, Custodians: append([]string{}, in.Custodians...),
		CustodianMSPs: append([]string{}, in.CustodianMSPs...), Centres: append([]string{}, in.Centres...),
		Status: StatusCreated, CreatedBy: id.PID, CreatedByMSP: id.MSPID, CreatedAt: fmtTime(now),
	}
	if err := saveExam(s, e); err != nil {
		return nil, err
	}
	detail := fmt.Sprintf("k=%d n=%d centres=%d start=%s", e.K, e.N, len(e.Centres), e.StartTime)
	if err := appendAudit(s, e.ExamID, AuditExamCreated, id, detail); err != nil {
		return nil, err
	}
	return e, nil
}

// SealExam atomically commits the paper hash, key commitment, share and variant
// commitments, and initial custody for every centre.
func SealExam(s Stub, in SealExamInput) (*Exam, error) {
	id, err := requireRole(s, RoleBoard)
	if err != nil {
		return nil, err
	}
	e, err := loadExam(s, in.ExamID)
	if err != nil {
		return nil, err
	}
	if id.PID != e.CreatedBy {
		return nil, errf(CodeForbidden, "only the exam creator may seal it")
	}
	if e.Status != StatusCreated {
		return nil, errf(CodeState, "exam is %s, expected %s", e.Status, StatusCreated)
	}
	now, err := s.TxTime()
	if err != nil {
		return nil, errf(CodeInternal, "tx time: %v", err)
	}
	start, _ := parseTime("startTime", e.StartTime)
	if !now.Before(start) {
		return nil, errf(CodeState, "cannot seal after start time")
	}
	if err := validHash("paperHash", in.PaperHash); err != nil {
		return nil, err
	}
	if err := validHash("keyCommitment", in.KeyCommitment); err != nil {
		return nil, err
	}

	// Shares must cover exactly the custodian set with unique x in 1..255.
	if len(in.Shares) != len(e.Custodians) {
		return nil, errf(CodeInvalid, "expected %d share commitments, got %d", len(e.Custodians), len(in.Shares))
	}
	seenC, seenX := map[string]bool{}, map[int]bool{}
	for _, sc := range in.Shares {
		if !contains(e.Custodians, sc.CustodianID) || seenC[sc.CustodianID] {
			return nil, errf(CodeInvalid, "share commitment for unknown or duplicate custodian %s", sc.CustodianID)
		}
		if sc.X < 1 || sc.X > 255 || seenX[sc.X] {
			return nil, errf(CodeInvalid, "share x must be unique in 1..255")
		}
		if err := validHash("commitment", sc.Commitment); err != nil {
			return nil, err
		}
		if err := validHash("sealedShareHash", sc.SealedShareHash); err != nil {
			return nil, err
		}
		seenC[sc.CustodianID], seenX[sc.X] = true, true
	}
	// Variants must cover exactly the centre set with unique fingerprints.
	if len(in.Variants) != len(e.Centres) {
		return nil, errf(CodeInvalid, "expected %d variant commitments, got %d", len(e.Centres), len(in.Variants))
	}
	seenV, seenFP := map[string]bool{}, map[string]bool{}
	for _, v := range in.Variants {
		if !contains(e.Centres, v.CentreID) || seenV[v.CentreID] {
			return nil, errf(CodeInvalid, "variant for unknown or duplicate centre %s", v.CentreID)
		}
		if err := validHash("fingerprintHash", v.FingerprintHash); err != nil {
			return nil, err
		}
		if err := validHash("ciphertextHash", v.CiphertextHash); err != nil {
			return nil, err
		}
		if seenFP[v.FingerprintHash] {
			return nil, errf(CodeInvalid, "duplicate fingerprint hash")
		}
		seenV[v.CentreID], seenFP[v.FingerprintHash] = true, true
	}

	for _, sc := range in.Shares {
		rec := ShareCommitment{DocType: "share", ExamID: e.ExamID, CustodianID: sc.CustodianID, X: sc.X,
			Commitment: sc.Commitment, SealedShareHash: sc.SealedShareHash}
		k, err := key(s, ObjShare, e.ExamID, sc.CustodianID)
		if err != nil {
			return nil, err
		}
		if err := putJSON(s, k, rec); err != nil {
			return nil, err
		}
	}
	for _, v := range in.Variants {
		rec := VariantCommitment{DocType: "variant", ExamID: e.ExamID, CentreID: v.CentreID,
			FingerprintHash: v.FingerprintHash, CiphertextHash: v.CiphertextHash}
		k, err := key(s, ObjVariant, e.ExamID, v.CentreID)
		if err != nil {
			return nil, err
		}
		if err := putJSON(s, k, rec); err != nil {
			return nil, err
		}
		fk, err := key(s, ObjFPIndex, e.ExamID, v.FingerprintHash)
		if err != nil {
			return nil, err
		}
		if err := putJSON(s, fk, FPIndex{DocType: "fpidx", CentreID: v.CentreID}); err != nil {
			return nil, err
		}
		ck, err := key(s, ObjCustody, e.ExamID, v.CentreID)
		if err != nil {
			return nil, err
		}
		cs := CustodyState{DocType: "custody", ExamID: e.ExamID, CentreID: v.CentreID, Holder: id.PID}
		if err := putJSON(s, ck, cs); err != nil {
			return nil, err
		}
	}
	e.Status = StatusSealed
	e.PaperHash = in.PaperHash
	e.KeyCommitment = in.KeyCommitment
	e.SealedAt = fmtTime(now)
	if err := saveExam(s, e); err != nil {
		return nil, err
	}
	detail := fmt.Sprintf("paperHash=%s shares=%d variants=%d", in.PaperHash, len(in.Shares), len(in.Variants))
	if err := appendAudit(s, e.ExamID, AuditExamSealed, id, detail); err != nil {
		return nil, err
	}
	return e, nil
}

// GetExam returns one exam.
func GetExam(s Stub, examID string) (*Exam, error) {
	id, err := caller(s)
	if err != nil {
		return nil, err
	}
	e, err := loadExam(s, examID)
	if err != nil {
		return nil, err
	}
	if !canView(id, e) {
		return nil, errf(CodeForbidden, "you are not a participant of exam %s", examID)
	}
	return e, nil
}

// ListExams returns the exams visible to the caller, sorted by id.
func ListExams(s Stub) ([]Exam, error) {
	id, err := caller(s)
	if err != nil {
		return nil, err
	}
	all, err := listJSON[Exam](s, ObjExam)
	if err != nil {
		return nil, err
	}
	out := make([]Exam, 0, len(all))
	for i := range all {
		normaliseExam(&all[i])
		if canView(id, &all[i]) {
			out = append(out, all[i])
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ExamID < out[j].ExamID })
	return out, nil
}

// GetShareCommitments returns the share commitments of an exam.
func GetShareCommitments(s Stub, examID string) ([]ShareCommitment, error) {
	if _, err := GetExam(s, examID); err != nil {
		return nil, err
	}
	return listJSON[ShareCommitment](s, ObjShare, examID)
}

// GetVariantCommitments returns variant commitments; a centre sees only its own.
func GetVariantCommitments(s Stub, examID string) ([]VariantCommitment, error) {
	id, err := requireRole(s, RoleBoard, RoleInvestigator, RoleCentre)
	if err != nil {
		return nil, err
	}
	e, err := loadExam(s, examID)
	if err != nil {
		return nil, err
	}
	if id.Role == RoleCentre {
		if !contains(e.Centres, id.PID) {
			return nil, errf(CodeForbidden, "centre is not part of this exam")
		}
		return listJSON[VariantCommitment](s, ObjVariant, examID, id.PID)
	}
	return listJSON[VariantCommitment](s, ObjVariant, examID)
}

// FindVariantByFingerprint looks up which centre a fingerprint hash belongs to.
func FindVariantByFingerprint(s Stub, examID, fpHash string) (*VariantCommitment, error) {
	if _, err := requireRole(s, RoleBoard, RoleInvestigator); err != nil {
		return nil, err
	}
	if _, err := loadExam(s, examID); err != nil {
		return nil, err
	}
	if err := validHash("fingerprintHash", fpHash); err != nil {
		return nil, err
	}
	return lookupFingerprint(s, examID, fpHash)
}

func lookupFingerprint(s Stub, examID, fpHash string) (*VariantCommitment, error) {
	fk, err := key(s, ObjFPIndex, examID, fpHash)
	if err != nil {
		return nil, err
	}
	var idx FPIndex
	ok, err := getJSON(s, fk, &idx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errf(CodeNotFound, "no variant with that fingerprint")
	}
	return loadVariant(s, examID, idx.CentreID)
}

func loadVariant(s Stub, examID, centreID string) (*VariantCommitment, error) {
	k, err := key(s, ObjVariant, examID, centreID)
	if err != nil {
		return nil, err
	}
	var v VariantCommitment
	ok, err := getJSON(s, k, &v)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errf(CodeNotFound, "no variant for centre %s", centreID)
	}
	return &v, nil
}
