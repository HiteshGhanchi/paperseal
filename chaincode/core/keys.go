package core

import "fmt"

// Ledger object types used as composite key prefixes.
const (
	ObjExam     = "EXAM"
	ObjShare    = "SHARE"
	ObjRelease  = "RELEASE"
	ObjAttempt  = "ATTEMPT"
	ObjVariant  = "VARIANT"
	ObjFPIndex  = "FPIDX"
	ObjCustody  = "CUSTODY"
	ObjHandover = "HANDOVER"
	ObjAccess   = "ACCESS"
	ObjLeak     = "LEAK"
	ObjAudit    = "AUDIT"
)

func key(s Stub, obj string, attrs ...string) (string, error) {
	k, err := s.CreateCompositeKey(obj, attrs)
	if err != nil {
		return "", errf(CodeInternal, "composite key: %v", err)
	}
	return k, nil
}

func seqAttr(n int) string { return fmt.Sprintf("%06d", n) }
