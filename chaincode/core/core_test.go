package core_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/paperseal/chaincode/core"
	"github.com/paperseal/chaincode/core/memstate"
)

var (
	t0      = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	start   = t0.Add(2 * time.Hour)
	board   = core.Identity{ID: "board1", MSPID: "Org1MSP", Role: core.RoleBoard, PID: "board1"}
	board2  = core.Identity{ID: "board2", MSPID: "Org1MSP", Role: core.RoleBoard, PID: "board2"}
	cust1   = core.Identity{ID: "c1", MSPID: "Org1MSP", Role: core.RoleCustodian, PID: "custodian1"}
	cust2   = core.Identity{ID: "c2", MSPID: "Org2MSP", Role: core.RoleCustodian, PID: "custodian2"}
	cust3   = core.Identity{ID: "c3", MSPID: "Org2MSP", Role: core.RoleCustodian, PID: "custodian3"}
	courier = core.Identity{ID: "k1", MSPID: "Org1MSP", Role: core.RoleCourier, PID: "courier1"}
	centre1 = core.Identity{ID: "x1", MSPID: "Org1MSP", Role: core.RoleCentre, PID: "centre1"}
	centre2 = core.Identity{ID: "x2", MSPID: "Org1MSP", Role: core.RoleCentre, PID: "centre2"}
	invest  = core.Identity{ID: "i1", MSPID: "Org2MSP", Role: core.RoleInvestigator, PID: "investigator1"}
)

type env struct {
	t   *testing.T
	st  *memstate.Store
	seq int
}

func newEnv(t *testing.T) *env { return &env{t: t, st: memstate.New()} }

// run executes fn as id at time ts, committing only on success (Fabric semantics).
func run[T any](e *env, id core.Identity, ts time.Time, fn func(core.Stub) (T, error)) (T, *memstate.Tx, error) {
	e.seq++
	tx := e.st.Begin(fmt.Sprintf("tx%04d", e.seq), ts, ts, id)
	v, err := fn(tx)
	if err == nil {
		e.st.Commit(tx)
	}
	return v, tx, err
}

func h(s string) string { x := sha256.Sum256([]byte(s)); return hex.EncodeToString(x[:]) }

func code(err error) string {
	if e, ok := core.AsError(err); ok {
		return e.Code
	}
	return ""
}

func createInput() core.CreateExamInput {
	return core.CreateExamInput{ExamID: "EXAM-1", Title: "Physics", StartTime: start.Format(time.RFC3339), K: 2,
		Custodians: []string{"custodian1", "custodian2", "custodian3"}, CustodianMSPs: []string{"Org1MSP", "Org2MSP", "Org2MSP"},
		Centres: []string{"centre1", "centre2"}}
}

type shareMat struct{ share, salt string }

var shares = map[string]shareMat{
	"custodian1": {"0a0b0c01", strings.Repeat("11", 16)},
	"custodian2": {"0d0e0f02", strings.Repeat("22", 16)},
	"custodian3": {"10111203", strings.Repeat("33", 16)},
}

func sealInput() core.SealExamInput {
	in := core.SealExamInput{ExamID: "EXAM-1", PaperHash: h("paper"), KeyCommitment: h("key")}
	for i, c := range []string{"custodian1", "custodian2", "custodian3"} {
		sh, _ := hex.DecodeString(shares[c].share)
		sa, _ := hex.DecodeString(shares[c].salt)
		in.Shares = append(in.Shares, core.ShareCommitment{CustodianID: c, X: i + 1,
			Commitment: core.ShareCommitmentHash(sh, sa), SealedShareHash: h("sealed" + c)})
	}
	for _, c := range []string{"centre1", "centre2"} {
		in.Variants = append(in.Variants, core.VariantCommitment{CentreID: c, FingerprintHash: h("fp" + c), CiphertextHash: h("ct" + c)})
	}
	return in
}

func sealedEnv(t *testing.T) *env {
	e := newEnv(t)
	if _, _, err := run(e, board, t0, func(s core.Stub) (*core.Exam, error) { return core.CreateExam(s, createInput()) }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(e, board, t0.Add(time.Minute), func(s core.Stub) (*core.Exam, error) { return core.SealExam(s, sealInput()) }); err != nil {
		t.Fatal(err)
	}
	return e
}

func release(e *env, id core.Identity, custodian string, ts time.Time) (*core.ReleaseResult, *memstate.Tx, error) {
	m := shares[custodian]
	return run(e, id, ts, func(s core.Stub) (*core.ReleaseResult, error) {
		return core.ReleaseShare(s, "EXAM-1", custodian, m.share, m.salt)
	})
}

func TestCreateExamValidation(t *testing.T) {
	cases := []struct {
		name string
		id   core.Identity
		mod  func(*core.CreateExamInput)
		want string
	}{
		{"ok", board, func(*core.CreateExamInput) {}, ""},
		{"k<2", board, func(i *core.CreateExamInput) { i.K = 1 }, core.CodeInvalid},
		{"k>n", board, func(i *core.CreateExamInput) { i.K = 4 }, core.CodeInvalid},
		{"dup custodian", board, func(i *core.CreateExamInput) { i.Custodians[1] = "custodian1" }, core.CodeInvalid},
		{"past start", board, func(i *core.CreateExamInput) { i.StartTime = t0.Add(-time.Hour).Format(time.RFC3339) }, core.CodeInvalid},
		{"bad id", board, func(i *core.CreateExamInput) { i.ExamID = "a b" }, core.CodeInvalid},
		{"no centres", board, func(i *core.CreateExamInput) { i.Centres = nil }, core.CodeInvalid},
		{"msp count mismatch", board, func(i *core.CreateExamInput) { i.CustodianMSPs = i.CustodianMSPs[:2] }, core.CodeInvalid},
		{"unknown msp", board, func(i *core.CreateExamInput) { i.CustodianMSPs[0] = "Org9MSP" }, core.CodeInvalid},
		{"not board", cust1, func(*core.CreateExamInput) {}, core.CodeForbidden},
		{"board wrong msp", core.Identity{MSPID: "Org2MSP", Role: core.RoleBoard, PID: "x"}, func(*core.CreateExamInput) {}, core.CodeForbidden},
		{"no attrs", core.Identity{MSPID: "Org1MSP"}, func(*core.CreateExamInput) {}, core.CodeForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			in := createInput()
			c.mod(&in)
			_, _, err := run(e, c.id, t0, func(s core.Stub) (*core.Exam, error) { return core.CreateExam(s, in) })
			if code(err) != c.want {
				t.Fatalf("want %q got %v", c.want, err)
			}
		})
	}
}

func TestCreateExamDuplicate(t *testing.T) {
	e := newEnv(t)
	create := func(s core.Stub) (*core.Exam, error) { return core.CreateExam(s, createInput()) }
	if _, _, err := run(e, board, t0, create); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(e, board, t0, create); code(err) != core.CodeConflict {
		t.Fatalf("want CONFLICT, got %v", err)
	}
}

func TestSealExamValidation(t *testing.T) {
	cases := []struct {
		name string
		id   core.Identity
		at   time.Time
		mod  func(*core.SealExamInput)
		want string
	}{
		{"ok", board, t0, func(*core.SealExamInput) {}, ""},
		{"non creator", board2, t0, func(*core.SealExamInput) {}, core.CodeForbidden},
		{"after start", board, start, func(*core.SealExamInput) {}, core.CodeState},
		{"missing custodian", board, t0, func(i *core.SealExamInput) { i.Shares = i.Shares[:2] }, core.CodeInvalid},
		{"unknown custodian", board, t0, func(i *core.SealExamInput) { i.Shares[0].CustodianID = "eve" }, core.CodeInvalid},
		{"dup x", board, t0, func(i *core.SealExamInput) { i.Shares[1].X = 1 }, core.CodeInvalid},
		{"dup fingerprint", board, t0, func(i *core.SealExamInput) { i.Variants[1].FingerprintHash = i.Variants[0].FingerprintHash }, core.CodeInvalid},
		{"bad hex", board, t0, func(i *core.SealExamInput) { i.PaperHash = "XYZ" }, core.CodeInvalid},
		{"missing variant", board, t0, func(i *core.SealExamInput) { i.Variants = i.Variants[:1] }, core.CodeInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			if _, _, err := run(e, board, t0, func(s core.Stub) (*core.Exam, error) { return core.CreateExam(s, createInput()) }); err != nil {
				t.Fatal(err)
			}
			in := sealInput()
			c.mod(&in)
			ex, _, err := run(e, c.id, c.at, func(s core.Stub) (*core.Exam, error) { return core.SealExam(s, in) })
			if code(err) != c.want {
				t.Fatalf("want %q got %v", c.want, err)
			}
			if c.want == "" && ex.Status != core.StatusSealed {
				t.Fatalf("status %s", ex.Status)
			}
		})
	}
}

func TestSealTwiceRejected(t *testing.T) {
	e := sealedEnv(t)
	if _, _, err := run(e, board, t0.Add(2*time.Minute), func(s core.Stub) (*core.Exam, error) { return core.SealExam(s, sealInput()) }); code(err) != core.CodeState {
		t.Fatalf("want STATE got %v", err)
	}
}

func attempts(t *testing.T, e *env) []core.ReleaseAttempt {
	a, _, err := run(e, board, start.Add(time.Hour), func(s core.Stub) ([]core.ReleaseAttempt, error) { return core.GetReleaseAttempts(s, "EXAM-1") })
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestReleaseTimelockIsLoggedAndHidesNothing(t *testing.T) {
	e := sealedEnv(t)
	r, tx, err := release(e, cust1, "custodian1", start.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if r.Accepted || r.Outcome != core.OutcomeTimelock {
		t.Fatalf("got %+v", r)
	}
	for _, w := range tx.Writes() {
		if strings.Contains(w.Key, core.ObjRelease) {
			t.Fatal("early attempt wrote a RELEASE key")
		}
		if strings.Contains(string(w.Value), shares["custodian1"].share) {
			t.Fatal("early attempt persisted the share")
		}
	}
	if name, _ := tx.Event(); name != core.AuditReleaseAttempt {
		t.Fatalf("event %q", name)
	}
	a := attempts(t, e)
	if len(a) != 1 || a[0].Outcome != core.OutcomeTimelock {
		t.Fatalf("attempts %+v", a)
	}
}

func TestEarlyBadShareStillReportsTimelock(t *testing.T) {
	e := sealedEnv(t)
	r, _, err := run(e, cust1, start.Add(-time.Minute), func(s core.Stub) (*core.ReleaseResult, error) {
		return core.ReleaseShare(s, "EXAM-1", "custodian1", "ffff", strings.Repeat("00", 16))
	})
	if err != nil || r.Outcome != core.OutcomeTimelock {
		t.Fatalf("want TIMELOCK (no validity oracle), got %+v %v", r, err)
	}
}

func TestReleaseOutcomes(t *testing.T) {
	after := start.Add(time.Minute)
	cases := []struct {
		name string
		id   core.Identity
		cust string
		mut  func(*shareMat)
		want string
	}{
		{"accepted", cust1, "custodian1", nil, core.OutcomeAccepted},
		{"wrong custodian identity", cust2, "custodian1", nil, core.OutcomeUnauthorized},
		{"wrong role", centre1, "custodian1", nil, core.OutcomeUnauthorized},
		{"bad share", cust1, "custodian1", func(m *shareMat) { m.share = "deadbeef" }, core.OutcomeBadShare},
		{"bad salt", cust1, "custodian1", func(m *shareMat) { m.salt = strings.Repeat("44", 16) }, core.OutcomeBadShare},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := sealedEnv(t)
			m := shares[c.cust]
			if c.mut != nil {
				c.mut(&m)
			}
			r, _, err := run(e, c.id, after, func(s core.Stub) (*core.ReleaseResult, error) {
				return core.ReleaseShare(s, "EXAM-1", c.cust, m.share, m.salt)
			})
			if err != nil || r.Outcome != c.want {
				t.Fatalf("want %s got %+v %v", c.want, r, err)
			}
		})
	}
}

func TestReleaseClockSkew(t *testing.T) {
	e := sealedEnv(t)
	m := shares["custodian1"]
	e.seq++
	tx := e.st.Begin("skew", start.Add(time.Minute), start.Add(time.Hour), cust1)
	r, err := core.ReleaseShare(tx, "EXAM-1", "custodian1", m.share, m.salt)
	if err != nil || r.Outcome != core.OutcomeClockSkew {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestReleaseStateBeforeSeal(t *testing.T) {
	e := newEnv(t)
	run(e, board, t0, func(s core.Stub) (*core.Exam, error) { return core.CreateExam(s, createInput()) })
	r, _, err := release(e, cust1, "custodian1", start.Add(time.Minute))
	if err != nil || r.Outcome != core.OutcomeState {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestReleaseOpensAtThresholdAndRejectsDuplicate(t *testing.T) {
	e := sealedEnv(t)
	after := start.Add(time.Minute)
	r, _, _ := release(e, cust1, "custodian1", after)
	if r.Status != core.StatusSealed || r.ReleasedCount != 1 {
		t.Fatalf("first: %+v", r)
	}
	r, tx, _ := release(e, cust2, "custodian2", after.Add(time.Second))
	if !r.Accepted || r.Status != core.StatusOpen || r.ReleasedCount != 2 {
		t.Fatalf("second: %+v", r)
	}
	if name, _ := tx.Event(); name != core.AuditExamOpened {
		t.Fatalf("event %q", name)
	}
	r, _, _ = release(e, cust2, "custodian2", after.Add(2*time.Second))
	if r.Outcome != core.OutcomeDuplicate {
		t.Fatalf("dup: %+v", r)
	}
	rel, _, err := run(e, centre1, after.Add(time.Minute), func(s core.Stub) ([]core.ShareRelease, error) { return core.GetReleasedShares(s, "EXAM-1") })
	if err != nil || len(rel) != 2 {
		t.Fatalf("released %v %v", rel, err)
	}
}

func TestReleaseMalformedShareIsLoggedAsBadShare(t *testing.T) {
	e := sealedEnv(t)
	r, _, err := run(e, cust1, start, func(s core.Stub) (*core.ReleaseResult, error) {
		return core.ReleaseShare(s, "EXAM-1", "custodian1", "XYZ", "00")
	})
	if err != nil || r.Outcome != core.OutcomeBadShare {
		t.Fatalf("got %+v %v", r, err)
	}
	if len(attempts(t, e)) != 1 {
		t.Fatal("malformed attempt after start must be logged")
	}
}

func TestEarlyAttemptNeedsNoShare(t *testing.T) {
	e := sealedEnv(t)
	r, tx, err := run(e, cust1, start.Add(-time.Minute), func(s core.Stub) (*core.ReleaseResult, error) {
		return core.ReleaseShare(s, "EXAM-1", "custodian1", "", "")
	})
	if err != nil || r.Outcome != core.OutcomeTimelock {
		t.Fatalf("got %+v %v", r, err)
	}
	if len(tx.Writes()) == 0 {
		t.Fatal("share-less early attempt was not recorded")
	}
}

func TestReleaseNonMemberIsLoggedUnauthorized(t *testing.T) {
	e := sealedEnv(t)
	eve := core.Identity{MSPID: "Org1MSP", Role: core.RoleCustodian, PID: "eve01"}
	r, _, err := run(e, eve, start.Add(time.Minute), func(s core.Stub) (*core.ReleaseResult, error) {
		return core.ReleaseShare(s, "EXAM-1", "eve01", "", "")
	})
	if err != nil || r.Outcome != core.OutcomeUnauthorized || len(attempts(t, e)) != 1 {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestReleaseOtherOrgImpersonationRejected(t *testing.T) {
	// Org1's CA issues a cert claiming to be custodian2 (an Org2 custodian).
	e := sealedEnv(t)
	fake := core.Identity{MSPID: "Org1MSP", Role: core.RoleCustodian, PID: "custodian2"}
	r, _, err := release(e, fake, "custodian2", start.Add(time.Minute))
	if err != nil || r.Outcome != core.OutcomeUnauthorized {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestForwardDatedReleaseStillTimelocked(t *testing.T) {
	// The client claims txTime = start, but the peer clock is 4 minutes earlier
	// (inside the skew window). The peer clock must also have passed start.
	e := sealedEnv(t)
	m := shares["custodian1"]
	tx := e.st.Begin("fwd", start, start.Add(-4*time.Minute), cust1)
	r, err := core.ReleaseShare(tx, "EXAM-1", "custodian1", m.share, m.salt)
	if err != nil || r.Outcome != core.OutcomeTimelock {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestExamVisibility(t *testing.T) {
	e := sealedEnv(t)
	outsider := core.Identity{MSPID: "Org1MSP", Role: core.RoleCentre, PID: "centre9"}
	if _, _, err := run(e, outsider, t0, func(s core.Stub) (*core.Exam, error) { return core.GetExam(s, "EXAM-1") }); code(err) != core.CodeForbidden {
		t.Fatalf("outsider read exam: %v", err)
	}
	l, _, _ := run(e, outsider, t0, func(s core.Stub) ([]core.Exam, error) { return core.ListExams(s) })
	if len(l) != 0 {
		t.Fatal("outsider listed exam")
	}
	if _, _, err := run(e, centre1, t0, func(s core.Stub) (*core.Exam, error) { return core.GetExam(s, "EXAM-1") }); err != nil {
		t.Fatal(err)
	}
}

func handover(e *env, id core.Identity, centre, to, seal string, ts time.Time) (*core.CustodyEvent, error) {
	v, _, err := run(e, id, ts, func(s core.Stub) (*core.CustodyEvent, error) {
		return core.Handover(s, core.HandoverInput{ExamID: "EXAM-1", CentreID: centre, To: to, Location: "Mumbai", SealNo: seal})
	})
	return v, err
}

func TestHandoverChain(t *testing.T) {
	e := sealedEnv(t)
	ts := t0.Add(10 * time.Minute)
	if _, err := handover(e, courier, "centre1", "courier1", "S1", ts); code(err) != core.CodeForbidden {
		t.Fatalf("non-holder: %v", err)
	}
	ev, err := handover(e, board, "centre1", "courier1", "S1", ts)
	if err != nil || ev.Seq != 1 || ev.SealMismatch {
		t.Fatalf("%+v %v", ev, err)
	}
	ev, err = handover(e, courier, "centre1", "centre1", "S9", ts.Add(time.Minute))
	if err != nil || ev.Seq != 2 || !ev.SealMismatch {
		t.Fatalf("%+v %v", ev, err)
	}
	if _, err := handover(e, centre1, "centre1", "courier1", "S1", ts.Add(2*time.Minute)); code(err) != core.CodeState {
		t.Fatalf("after delivery: %v", err)
	}
	log, _, err := run(e, invest, ts, func(s core.Stub) (*core.CustodyLog, error) { return core.GetCustodyLog(s, "EXAM-1", "centre1") })
	if err != nil || len(log.Events) != 2 || !log.State.Delivered || log.State.Holder != "centre1" {
		t.Fatalf("%+v %v", log, err)
	}
	if _, _, err := run(e, centre2, ts, func(s core.Stub) (*core.CustodyLog, error) { return core.GetCustodyLog(s, "EXAM-1", "centre1") }); code(err) != core.CodeForbidden {
		t.Fatalf("other centre read: %v", err)
	}
}

func TestPaperAccessRequiresOpen(t *testing.T) {
	e := sealedEnv(t)
	access := func(s core.Stub) (*core.AccessRecord, error) { return core.LogPaperAccess(s, "EXAM-1") }
	if _, _, err := run(e, centre1, start.Add(time.Minute), access); code(err) != core.CodeState {
		t.Fatalf("got %v", err)
	}
	release(e, cust1, "custodian1", start.Add(time.Minute))
	release(e, cust3, "custodian3", start.Add(time.Minute))
	if _, _, err := run(e, centre1, start.Add(2*time.Minute), access); err != nil {
		t.Fatal(err)
	}
}

func TestLeakTrace(t *testing.T) {
	e := sealedEnv(t)
	ts := start.Add(-30 * time.Minute)
	rec := func(in core.LeakTraceInput) (*core.LeakTrace, error) {
		v, _, err := run(e, invest, ts, func(s core.Stub) (*core.LeakTrace, error) { return core.RecordLeakTrace(s, in) })
		return v, err
	}
	base := core.LeakTraceInput{ExamID: "EXAM-1", ObservedHash: h("obs"), FingerprintHash: h("fpcentre2"), Method: core.MethodExact, ScoreBP: 10000}

	in := base
	in.TraceID, in.MatchedCentreID = "T-1", "centre1"
	if _, err := rec(in); code(err) != core.CodeInvalid {
		t.Fatalf("wrong centre accused: %v", err)
	}
	in.TraceID, in.MatchedCentreID = "T-2", "centre2"
	lt, err := rec(in)
	if err != nil || !lt.VerifiedOnChain {
		t.Fatalf("%+v %v", lt, err)
	}
	if _, err := rec(in); code(err) != core.CodeConflict {
		t.Fatalf("dup trace: %v", err)
	}
	in = base
	in.TraceID, in.Method, in.MatchedCentreID, in.ScoreBP = "T-3", core.MethodBestMatch, "centre1", 7500
	in.FingerprintHash = h("fpcentre1")
	lt, err = rec(in)
	if err != nil || lt.VerifiedOnChain {
		t.Fatalf("best match must never be marked verified: %+v %v", lt, err)
	}
	in.TraceID, in.FingerprintHash = "T-4", h("wrong")
	if _, err = rec(in); code(err) != core.CodeInvalid {
		t.Fatalf("best match with non-committed fingerprint: %v", err)
	}
	in.TraceID = "T-5"
	if _, _, err := run(e, board, ts, func(s core.Stub) (*core.LeakTrace, error) { return core.RecordLeakTrace(s, in) }); code(err) != core.CodeForbidden {
		t.Fatalf("board recording trace: %v", err)
	}
	v, _, err := run(e, invest, ts, func(s core.Stub) (*core.VariantCommitment, error) {
		return core.FindVariantByFingerprint(s, "EXAM-1", h("fpcentre2"))
	})
	if err != nil || v.CentreID != "centre2" {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestVariantVisibility(t *testing.T) {
	e := sealedEnv(t)
	get := func(id core.Identity) ([]core.VariantCommitment, error) {
		v, _, err := run(e, id, t0, func(s core.Stub) ([]core.VariantCommitment, error) { return core.GetVariantCommitments(s, "EXAM-1") })
		return v, err
	}
	if v, err := get(board); err != nil || len(v) != 2 {
		t.Fatalf("%v %v", v, err)
	}
	if v, err := get(centre1); err != nil || len(v) != 1 || v[0].CentreID != "centre1" {
		t.Fatalf("%v %v", v, err)
	}
	if _, err := get(cust1); code(err) != core.CodeForbidden {
		t.Fatalf("%v", err)
	}
}

func TestAuditTrailAndHistory(t *testing.T) {
	e := sealedEnv(t)
	release(e, cust1, "custodian1", start.Add(-time.Minute))
	release(e, cust1, "custodian1", start.Add(time.Minute))
	release(e, cust2, "custodian2", start.Add(2*time.Minute))
	ev, _, err := run(e, invest, start.Add(time.Hour), func(s core.Stub) ([]core.AuditEvent, error) { return core.GetAuditTrail(s, "EXAM-1") })
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, x := range ev {
		types = append(types, x.Type)
	}
	want := "EXAM_CREATED,EXAM_SEALED,RELEASE_ATTEMPT,RELEASE_ATTEMPT,EXAM_OPENED"
	if strings.Join(types, ",") != want {
		t.Fatalf("got %v", types)
	}
	if !strings.Contains(ev[2].Detail, core.OutcomeTimelock) {
		t.Fatalf("detail %q", ev[2].Detail)
	}
	hist, _, err := run(e, board, start.Add(time.Hour), func(s core.Stub) ([]core.HistoryEntry, error) { return core.GetExamHistory(s, "EXAM-1") })
	if err != nil || len(hist) != 4 { // create, seal, release, open
		t.Fatalf("history %d %v", len(hist), err)
	}
}

func TestQueryResultsHaveNoNullArrays(t *testing.T) {
	e := sealedEnv(t)
	res := []any{}
	a, _, _ := run(e, board, t0, func(s core.Stub) ([]core.ReleaseAttempt, error) { return core.GetReleaseAttempts(s, "EXAM-1") })
	l, _, _ := run(e, board, t0, func(s core.Stub) ([]core.LeakTrace, error) { return core.GetLeakTraces(s, "EXAM-1") })
	c, _, _ := run(e, board, t0, func(s core.Stub) (*core.CustodyLog, error) { return core.GetCustodyLog(s, "EXAM-1", "centre2") })
	ex, _, _ := run(e, board, t0, func(s core.Stub) ([]core.Exam, error) { return core.ListExams(s) })
	res = append(res, a, l, c, ex)
	for _, r := range res {
		b, _ := json.Marshal(r)
		if strings.Contains(string(b), "null") {
			t.Fatalf("null in %s", b)
		}
	}
}

func TestDecodeInputStrict(t *testing.T) {
	var in core.CreateExamInput
	if err := core.DecodeInput(`{"examId":"X","bogus":1}`, &in); code(err) != core.CodeInvalid {
		t.Fatalf("got %v", err)
	}
}
