package core

// Transaction function names, shared by the Fabric contract and the client.
const (
	FnCreateExam               = "CreateExam"
	FnSealExam                 = "SealExam"
	FnReleaseShare             = "ReleaseShare"
	FnHandover                 = "Handover"
	FnLogPaperAccess           = "LogPaperAccess"
	FnRecordLeakTrace          = "RecordLeakTrace"
	FnGetExam                  = "GetExam"
	FnListExams                = "ListExams"
	FnGetShareCommitments      = "GetShareCommitments"
	FnGetReleasedShares        = "GetReleasedShares"
	FnGetVariantCommitments    = "GetVariantCommitments"
	FnFindVariantByFingerprint = "FindVariantByFingerprint"
	FnGetCustodyLog            = "GetCustodyLog"
	FnGetReleaseAttempts       = "GetReleaseAttempts"
	FnGetAuditTrail            = "GetAuditTrail"
	FnGetLeakTraces            = "GetLeakTraces"
	FnGetExamHistory           = "GetExamHistory"
)

// Exam statuses.
const (
	StatusCreated = "CREATED"
	StatusSealed  = "SEALED"
	StatusOpen    = "OPEN"
)

// Release attempt outcomes.
const (
	OutcomeAccepted     = "ACCEPTED"
	OutcomeTimelock     = "REJECTED_TIMELOCK"
	OutcomeBadShare     = "REJECTED_BAD_SHARE"
	OutcomeUnauthorized = "REJECTED_UNAUTHORIZED"
	OutcomeDuplicate    = "REJECTED_DUPLICATE"
	OutcomeClockSkew    = "REJECTED_CLOCK_SKEW"
	OutcomeState        = "REJECTED_STATE"
)

// Leak trace methods.
const (
	MethodExact        = "EXACT"
	MethodBestMatch    = "BEST_MATCH"
	MethodInconclusive = "INCONCLUSIVE"
)

// Audit event types.
const (
	AuditExamCreated    = "EXAM_CREATED"
	AuditExamSealed     = "EXAM_SEALED"
	AuditReleaseAttempt = "RELEASE_ATTEMPT"
	AuditExamOpened     = "EXAM_OPENED"
	AuditHandover       = "HANDOVER"
	AuditPaperAccess    = "PAPER_ACCESS"
	AuditLeakTrace      = "LEAK_TRACE"
)

// Exam is the root ledger record for one examination.
type Exam struct {
	DocType       string   `json:"docType"`
	ExamID        string   `json:"examId"`
	Title         string   `json:"title"`
	StartTime     string   `json:"startTime"`
	K             int      `json:"k"`
	N             int      `json:"n"`
	Custodians    []string `json:"custodians"`
	CustodianMSPs []string `json:"custodianMsps"`
	Centres       []string `json:"centres"`
	Status        string   `json:"status"`
	PaperHash     string   `json:"paperHash"`
	KeyCommitment string   `json:"keyCommitment"`
	ReleasedCount int      `json:"releasedCount"`
	CreatedBy     string   `json:"createdBy"`
	CreatedByMSP  string   `json:"createdByMsp"`
	CreatedAt     string   `json:"createdAt"`
	SealedAt      string   `json:"sealedAt"`
	OpenedAt      string   `json:"openedAt"`
}

// ShareCommitment binds a custodian to sha256(share||salt) at seal time.
type ShareCommitment struct {
	DocType         string `json:"docType"`
	ExamID          string `json:"examId"`
	CustodianID     string `json:"custodianId"`
	X               int    `json:"x"`
	Commitment      string `json:"commitment"`
	SealedShareHash string `json:"sealedShareHash"`
}

// ShareRelease is written when a custodian releases a share after start time.
type ShareRelease struct {
	DocType     string `json:"docType"`
	ExamID      string `json:"examId"`
	CustodianID string `json:"custodianId"`
	X           int    `json:"x"`
	Share       string `json:"share"`
	Salt        string `json:"salt"`
	ReleasedBy  string `json:"releasedBy"`
	ReleasedAt  string `json:"releasedAt"`
	TxID        string `json:"txId"`
}

// ReleaseAttempt logs every release attempt, accepted or not.
type ReleaseAttempt struct {
	DocType     string `json:"docType"`
	ExamID      string `json:"examId"`
	CustodianID string `json:"custodianId"`
	TxID        string `json:"txId"`
	TxTime      string `json:"txTime"`
	Caller      string `json:"caller"`
	CallerMSP   string `json:"callerMsp"`
	Outcome     string `json:"outcome"`
	Detail      string `json:"detail"`
}

// ReleaseResult is returned by ReleaseShare.
type ReleaseResult struct {
	Accepted      bool   `json:"accepted"`
	Outcome       string `json:"outcome"`
	ReleasedCount int    `json:"releasedCount"`
	K             int    `json:"k"`
	Status        string `json:"status"`
	TxID          string `json:"txId"`
}

// VariantCommitment pins one centre's variant fingerprint and ciphertext hash.
type VariantCommitment struct {
	DocType         string `json:"docType"`
	ExamID          string `json:"examId"`
	CentreID        string `json:"centreId"`
	FingerprintHash string `json:"fingerprintHash"`
	CiphertextHash  string `json:"ciphertextHash"`
}

// FPIndex maps a fingerprint hash to its centre for O(1) lookup.
type FPIndex struct {
	DocType  string `json:"docType"`
	CentreID string `json:"centreId"`
}

// CustodyState is the current holder of a centre's sealed packet.
type CustodyState struct {
	DocType   string `json:"docType"`
	ExamID    string `json:"examId"`
	CentreID  string `json:"centreId"`
	Holder    string `json:"holder"`
	SealNo    string `json:"sealNo"`
	Seq       int    `json:"seq"`
	Delivered bool   `json:"delivered"`
}

// CustodyEvent is one signed handover.
type CustodyEvent struct {
	DocType      string `json:"docType"`
	ExamID       string `json:"examId"`
	CentreID     string `json:"centreId"`
	Seq          int    `json:"seq"`
	From         string `json:"from"`
	FromMSP      string `json:"fromMsp"`
	To           string `json:"to"`
	Location     string `json:"location"`
	SealNo       string `json:"sealNo"`
	SealMismatch bool   `json:"sealMismatch"`
	Note         string `json:"note"`
	TxID         string `json:"txId"`
	Timestamp    string `json:"timestamp"`
}

// CustodyLog is the state plus full handover history for a centre.
type CustodyLog struct {
	State  CustodyState   `json:"state"`
	Events []CustodyEvent `json:"events"`
}

// AccessRecord logs a centre decrypting its paper.
type AccessRecord struct {
	DocType   string `json:"docType"`
	ExamID    string `json:"examId"`
	CentreID  string `json:"centreId"`
	Accessor  string `json:"accessor"`
	TxID      string `json:"txId"`
	Timestamp string `json:"timestamp"`
}

// LeakTrace records an investigator's attribution of a leaked copy.
type LeakTrace struct {
	DocType         string `json:"docType"`
	ExamID          string `json:"examId"`
	TraceID         string `json:"traceId"`
	Investigator    string `json:"investigator"`
	ObservedHash    string `json:"observedHash"`
	FingerprintHash string `json:"fingerprintHash"`
	MatchedCentreID string `json:"matchedCentreId"`
	Method          string `json:"method"`
	ScoreBP         int    `json:"scoreBp"`
	VerifiedOnChain bool   `json:"verifiedOnChain"`
	TxID            string `json:"txId"`
	Timestamp       string `json:"timestamp"`
}

// AuditEvent: exactly one is written per mutating transaction.
type AuditEvent struct {
	DocType   string `json:"docType"`
	ExamID    string `json:"examId"`
	TxID      string `json:"txId"`
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Actor     string `json:"actor"`
	ActorMSP  string `json:"actorMsp"`
	Detail    string `json:"detail"`
}

// HistoryEntry is one version of a key.
type HistoryEntry struct {
	TxID      string `json:"txId"`
	Timestamp string `json:"timestamp"`
	IsDelete  bool   `json:"isDelete"`
	Value     string `json:"value"`
}

// CreateExamInput is the argument to CreateExam.
type CreateExamInput struct {
	ExamID     string   `json:"examId"`
	Title      string   `json:"title"`
	StartTime  string   `json:"startTime"`
	K             int      `json:"k"`
	Custodians    []string `json:"custodians"`
	CustodianMSPs []string `json:"custodianMsps"` // organisation of each custodian, same order
	Centres       []string `json:"centres"`
}

// SealExamInput is the argument to SealExam.
type SealExamInput struct {
	ExamID        string              `json:"examId"`
	PaperHash     string              `json:"paperHash"`
	KeyCommitment string              `json:"keyCommitment"`
	Shares        []ShareCommitment   `json:"shares"`
	Variants      []VariantCommitment `json:"variants"`
}

// HandoverInput is the argument to Handover.
type HandoverInput struct {
	ExamID   string `json:"examId"`
	CentreID string `json:"centreId"`
	To       string `json:"to"`
	Location string `json:"location"`
	SealNo   string `json:"sealNo"`
	Note     string `json:"note"`
}

// LeakTraceInput is the argument to RecordLeakTrace.
type LeakTraceInput struct {
	ExamID          string `json:"examId"`
	TraceID         string `json:"traceId"`
	ObservedHash    string `json:"observedHash"`
	FingerprintHash string `json:"fingerprintHash"`
	MatchedCentreID string `json:"matchedCentreId"`
	Method          string `json:"method"`
	ScoreBP         int    `json:"scoreBp"`
	VerifiedOnChain bool   `json:"verifiedOnChain"`
}
