package contract

import (
	"time"

	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
	"github.com/paperseal/chaincode/core"
)

// fabricStub adapts a Fabric transaction context to core.Stub.
type fabricStub struct {
	ctx contractapi.TransactionContextInterface
}

func newStub(ctx contractapi.TransactionContextInterface) core.Stub { return &fabricStub{ctx: ctx} }

func (f *fabricStub) GetState(key string) ([]byte, error) { return f.ctx.GetStub().GetState(key) }

func (f *fabricStub) PutState(key string, value []byte) error {
	return f.ctx.GetStub().PutState(key, value)
}

func (f *fabricStub) CreateCompositeKey(objectType string, attrs []string) (string, error) {
	return f.ctx.GetStub().CreateCompositeKey(objectType, attrs)
}

func (f *fabricStub) GetByPartialCompositeKey(objectType string, attrs []string) ([]core.KV, error) {
	it, err := f.ctx.GetStub().GetStateByPartialCompositeKey(objectType, attrs)
	if err != nil {
		return nil, err
	}
	defer it.Close()
	out := make([]core.KV, 0)
	for it.HasNext() {
		kv, err := it.Next()
		if err != nil {
			return nil, err
		}
		out = append(out, core.KV{Key: kv.Key, Value: kv.Value})
	}
	return out, nil
}

func (f *fabricStub) GetHistory(key string) ([]core.HistoryEntry, error) {
	it, err := f.ctx.GetStub().GetHistoryForKey(key)
	if err != nil {
		return nil, err
	}
	defer it.Close()
	out := make([]core.HistoryEntry, 0)
	for it.HasNext() {
		m, err := it.Next()
		if err != nil {
			return nil, err
		}
		ts := ""
		if m.Timestamp != nil {
			ts = m.Timestamp.AsTime().UTC().Format(time.RFC3339Nano)
		}
		out = append(out, core.HistoryEntry{TxID: m.TxId, Timestamp: ts, IsDelete: m.IsDelete, Value: string(m.Value)})
	}
	return out, nil
}

func (f *fabricStub) TxID() string { return f.ctx.GetStub().GetTxID() }

func (f *fabricStub) TxTime() (time.Time, error) {
	ts, err := f.ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return time.Time{}, err
	}
	return ts.AsTime().UTC(), nil
}

func (f *fabricStub) PeerTime() time.Time { return time.Now().UTC() }

func (f *fabricStub) Caller() (core.Identity, error) {
	ci := f.ctx.GetClientIdentity()
	id, err := ci.GetID()
	if err != nil {
		return core.Identity{}, err
	}
	msp, err := ci.GetMSPID()
	if err != nil {
		return core.Identity{}, err
	}
	role, _, err := ci.GetAttributeValue("role")
	if err != nil {
		return core.Identity{}, err
	}
	pid, _, err := ci.GetAttributeValue("pid")
	if err != nil {
		return core.Identity{}, err
	}
	return core.Identity{ID: id, MSPID: msp, Role: role, PID: pid}, nil
}

func (f *fabricStub) SetEvent(name string, payload []byte) error {
	return f.ctx.GetStub().SetEvent(name, payload)
}
