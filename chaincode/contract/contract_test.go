package contract

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/hyperledger/fabric-chaincode-go/v2/pkg/cid"
	"github.com/hyperledger/fabric-chaincode-go/v2/shim"
	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
	"github.com/hyperledger/fabric-protos-go-apiv2/ledger/queryresult"
	"github.com/paperseal/chaincode/core"
	"github.com/paperseal/chaincode/core/memstate"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// fakeStub overrides only the shim methods PaperSeal uses.
type fakeStub struct {
	shim.ChaincodeStubInterface
	state     map[string][]byte
	transient map[string][]byte
	ts        time.Time
	txID      string
	event     string
}

func (f *fakeStub) GetState(k string) ([]byte, error) { return f.state[k], nil }
func (f *fakeStub) PutState(k string, v []byte) error  { f.state[k] = v; return nil }
func (f *fakeStub) CreateCompositeKey(o string, a []string) (string, error) {
	return (&shim.ChaincodeStub{}).CreateCompositeKey(o, a)
}
func (f *fakeStub) GetTxID() string                               { return f.txID }
func (f *fakeStub) GetTxTimestamp() (*timestamppb.Timestamp, error) { return timestamppb.New(f.ts), nil }
func (f *fakeStub) GetTransient() (map[string][]byte, error)     { return f.transient, nil }
func (f *fakeStub) SetEvent(n string, _ []byte) error             { f.event = n; return nil }
func (f *fakeStub) GetStateByPartialCompositeKey(o string, a []string) (shim.StateQueryIteratorInterface, error) {
	prefix, _ := f.CreateCompositeKey(o, a)
	it := &fakeIter{}
	for k, v := range f.state {
		if strings.HasPrefix(k, prefix) {
			it.kvs = append(it.kvs, &queryresult.KV{Key: k, Value: v})
		}
	}
	sort.Slice(it.kvs, func(i, j int) bool { return it.kvs[i].Key < it.kvs[j].Key })
	return it, nil
}

type fakeIter struct {
	kvs []*queryresult.KV
	i   int
}

func (it *fakeIter) HasNext() bool                         { return it.i < len(it.kvs) }
func (it *fakeIter) Close() error                          { return nil }
func (it *fakeIter) Next() (*queryresult.KV, error)        { it.i++; return it.kvs[it.i-1], nil }

type fakeCID struct {
	cid.ClientIdentity
	msp, role, pid string
}

func (c *fakeCID) GetID() (string, error)    { return "x509::CN=" + c.pid, nil }
func (c *fakeCID) GetMSPID() (string, error) { return c.msp, nil }
func (c *fakeCID) GetAttributeValue(a string) (string, bool, error) {
	switch a {
	case "role":
		return c.role, c.role != "", nil
	case "pid":
		return c.pid, c.pid != "", nil
	}
	return "", false, nil
}

func ctxFor(st *fakeStub, msp, role, pid string) contractapi.TransactionContextInterface {
	ctx := new(contractapi.TransactionContext)
	ctx.SetStub(st)
	ctx.SetClientIdentity(&fakeCID{msp: msp, role: role, pid: pid})
	return ctx
}

func TestChaincodeMetadataIsValid(t *testing.T) {
	if _, err := contractapi.NewChaincode(&PaperSealContract{}); err != nil {
		t.Fatal(err)
	}
}

func TestCompositeKeyFormatMatchesShim(t *testing.T) {
	want, _ := (&shim.ChaincodeStub{}).CreateCompositeKey("EXAM", []string{"E1", "c1"})
	got, _ := memstate.CompositeKey("EXAM", []string{"E1", "c1"})
	if want != got {
		t.Fatalf("memstate %q != shim %q", got, want)
	}
}

func TestContractFlowThroughFabricStub(t *testing.T) {
	now := time.Now().UTC()
	st := &fakeStub{state: map[string][]byte{}, ts: now, txID: "tx1"}
	c := &PaperSealContract{}
	in, _ := json.Marshal(core.CreateExamInput{ExamID: "EXAM-1", Title: "T", StartTime: now.Add(-time.Second).Add(time.Hour).Format(time.RFC3339),
		K: 2, Custodians: []string{"cus1", "cus2"}, CustodianMSPs: []string{"Org1MSP", "Org2MSP"}, Centres: []string{"cen1"}})
	ex, err := c.CreateExam(ctxFor(st, "Org1MSP", "board", "board1"), string(in))
	if err != nil || ex.Status != core.StatusCreated || st.event != core.AuditExamCreated {
		t.Fatalf("%+v %v %s", ex, err, st.event)
	}
	if _, err := c.CreateExam(ctxFor(st, "Org1MSP", "board", "board1"), `{"examId":"x","nope":1}`); err == nil {
		t.Fatal("unknown field accepted")
	}
	list, err := c.ListExams(ctxFor(st, "Org2MSP", "investigator", "inv"))
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	// Transient data is optional: an attempt without it is still evaluated and logged.
	st.txID = "tx2"
	if r, err := c.ReleaseShare(ctxFor(st, "Org1MSP", "custodian", "cus1"), "EXAM-1", "cus1"); err != nil || r.Outcome != core.OutcomeState {
		t.Fatalf("want STATE outcome without transient, got %+v %v", r, err)
	}
	st.txID = "tx3"
	st.transient = map[string][]byte{"share": []byte("0a0b"), "salt": []byte(strings.Repeat("00", 16))}
	r, err := c.ReleaseShare(ctxFor(st, "Org1MSP", "custodian", "cus1"), "EXAM-1", "cus1")
	if err != nil || r.Outcome != core.OutcomeState { // not sealed yet
		t.Fatalf("%+v %v", r, err)
	}
}
