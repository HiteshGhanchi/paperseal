package core

import "encoding/json"

// appendAudit writes the transaction's single audit record and emits it as the
// transaction's chaincode event.
func appendAudit(s Stub, examID, typ string, actor Identity, detail string) error {
	ts, err := s.TxTime()
	if err != nil {
		return errf(CodeInternal, "tx time: %v", err)
	}
	ev := AuditEvent{
		DocType: "audit", ExamID: examID, TxID: s.TxID(), Timestamp: fmtTime(ts),
		Type: typ, Actor: actor.PID, ActorMSP: actor.MSPID, Detail: detail,
	}
	k, err := key(s, ObjAudit, examID, s.TxID())
	if err != nil {
		return err
	}
	if err := putJSON(s, k, ev); err != nil {
		return err
	}
	b, _ := json.Marshal(ev)
	if err := s.SetEvent(typ, b); err != nil {
		return errf(CodeInternal, "set event: %v", err)
	}
	return nil
}

// GetAuditTrail returns every audit event for an exam in time order.
func GetAuditTrail(s Stub, examID string) ([]AuditEvent, error) {
	if _, err := requireRole(s, RoleBoard, RoleInvestigator); err != nil {
		return nil, err
	}
	if _, err := loadExam(s, examID); err != nil {
		return nil, err
	}
	out, err := listJSON[AuditEvent](s, ObjAudit, examID)
	if err != nil {
		return nil, err
	}
	sortByTime(out, func(e AuditEvent) (string, string) { return e.Timestamp, e.TxID })
	return out, nil
}

// GetExamHistory returns every committed version of the exam record.
func GetExamHistory(s Stub, examID string) ([]HistoryEntry, error) {
	if _, err := requireRole(s, RoleBoard, RoleInvestigator); err != nil {
		return nil, err
	}
	k, err := key(s, ObjExam, examID)
	if err != nil {
		return nil, err
	}
	h, err := s.GetHistory(k)
	if err != nil {
		return nil, errf(CodeInternal, "history: %v", err)
	}
	if h == nil {
		h = make([]HistoryEntry, 0)
	}
	return h, nil
}
