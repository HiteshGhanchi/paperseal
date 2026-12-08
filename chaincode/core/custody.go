package core

import "fmt"

func loadCustody(s Stub, examID, centreID string) (string, *CustodyState, error) {
	k, err := key(s, ObjCustody, examID, centreID)
	if err != nil {
		return "", nil, err
	}
	var cs CustodyState
	ok, err := getJSON(s, k, &cs)
	if err != nil {
		return "", nil, err
	}
	if !ok {
		return "", nil, errf(CodeNotFound, "no custody record for centre %s", centreID)
	}
	return k, &cs, nil
}

// Handover transfers custody of a centre's sealed packet. Only the current
// holder can sign it; a changed seal number is flagged.
func Handover(s Stub, in HandoverInput) (*CustodyEvent, error) {
	id, err := requireRole(s, RoleBoard, RoleCourier, RoleCentre)
	if err != nil {
		return nil, err
	}
	e, err := loadExam(s, in.ExamID)
	if err != nil {
		return nil, err
	}
	if e.Status != StatusSealed && e.Status != StatusOpen {
		return nil, errf(CodeState, "exam is %s", e.Status)
	}
	if !contains(e.Centres, in.CentreID) {
		return nil, errf(CodeInvalid, "centre %s is not part of this exam", in.CentreID)
	}
	if err := validID("to", in.To); err != nil {
		return nil, err
	}
	if err := lenBetween("location", in.Location, 1, 200); err != nil {
		return nil, err
	}
	if err := lenBetween("sealNo", in.SealNo, 1, 64); err != nil {
		return nil, err
	}
	if err := lenBetween("note", in.Note, 0, 500); err != nil {
		return nil, err
	}
	ck, cs, err := loadCustody(s, in.ExamID, in.CentreID)
	if err != nil {
		return nil, err
	}
	if cs.Holder != id.PID {
		return nil, errf(CodeForbidden, "only the current holder (%s) can hand over", cs.Holder)
	}
	if cs.Delivered {
		return nil, errf(CodeState, "packet already delivered to centre")
	}
	if in.To == id.PID {
		return nil, errf(CodeInvalid, "cannot hand over to yourself")
	}
	ts, err := s.TxTime()
	if err != nil {
		return nil, errf(CodeInternal, "tx time: %v", err)
	}
	ev := CustodyEvent{DocType: "handover", ExamID: in.ExamID, CentreID: in.CentreID, Seq: cs.Seq + 1,
		From: id.PID, FromMSP: id.MSPID, To: in.To, Location: in.Location, SealNo: in.SealNo,
		SealMismatch: cs.SealNo != "" && cs.SealNo != in.SealNo, Note: in.Note,
		TxID: s.TxID(), Timestamp: fmtTime(ts)}
	hk, err := key(s, ObjHandover, in.ExamID, in.CentreID, seqAttr(ev.Seq))
	if err != nil {
		return nil, err
	}
	if err := putJSON(s, hk, ev); err != nil {
		return nil, err
	}
	cs.Holder, cs.Seq, cs.Delivered = in.To, ev.Seq, in.To == in.CentreID
	if cs.SealNo == "" {
		cs.SealNo = in.SealNo
	}
	if err := putJSON(s, ck, cs); err != nil {
		return nil, err
	}
	detail := fmt.Sprintf("centre=%s seq=%d %s -> %s seal=%s", in.CentreID, ev.Seq, ev.From, ev.To, ev.SealNo)
	if ev.SealMismatch {
		detail += " SEAL_MISMATCH"
	}
	if err := appendAudit(s, in.ExamID, AuditHandover, id, detail); err != nil {
		return nil, err
	}
	return &ev, nil
}

// GetCustodyLog returns current custody plus full handover history.
func GetCustodyLog(s Stub, examID, centreID string) (*CustodyLog, error) {
	id, err := requireRole(s, RoleBoard, RoleInvestigator, RoleCourier, RoleCentre)
	if err != nil {
		return nil, err
	}
	if _, err := loadExam(s, examID); err != nil {
		return nil, err
	}
	if id.Role == RoleCentre && id.PID != centreID {
		return nil, errf(CodeForbidden, "a centre may only read its own custody log")
	}
	_, cs, err := loadCustody(s, examID, centreID)
	if err != nil {
		return nil, err
	}
	evs, err := listJSON[CustodyEvent](s, ObjHandover, examID, centreID)
	if err != nil {
		return nil, err
	}
	return &CustodyLog{State: *cs, Events: evs}, nil
}

// LogPaperAccess records that a centre decrypted its variant.
func LogPaperAccess(s Stub, examID string) (*AccessRecord, error) {
	id, err := requireRole(s, RoleCentre)
	if err != nil {
		return nil, err
	}
	e, err := loadExam(s, examID)
	if err != nil {
		return nil, err
	}
	if !contains(e.Centres, id.PID) {
		return nil, errf(CodeForbidden, "centre is not part of this exam")
	}
	if e.Status != StatusOpen {
		return nil, errf(CodeState, "exam is %s, not yet open", e.Status)
	}
	ts, err := s.TxTime()
	if err != nil {
		return nil, errf(CodeInternal, "tx time: %v", err)
	}
	rec := AccessRecord{DocType: "access", ExamID: examID, CentreID: id.PID, Accessor: id.PID,
		TxID: s.TxID(), Timestamp: fmtTime(ts)}
	k, err := key(s, ObjAccess, examID, id.PID, s.TxID())
	if err != nil {
		return nil, err
	}
	if err := putJSON(s, k, rec); err != nil {
		return nil, err
	}
	detail := "centre=" + id.PID + " decrypted its variant"
	if _, cs, err := loadCustody(s, examID, id.PID); err == nil && !cs.Delivered {
		detail += " CUSTODY_NOT_DELIVERED"
	}
	if err := appendAudit(s, examID, AuditPaperAccess, id, detail); err != nil {
		return nil, err
	}
	return &rec, nil
}
