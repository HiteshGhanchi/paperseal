package ledger

import (
	"errors"
	"testing"

	"github.com/paperseal/chaincode/core"
)

func TestParseError(t *testing.T) {
	if e := ParseError(&core.Error{Code: "STATE", Msg: "x"}); e == nil || e.Code != "STATE" {
		t.Fatal("direct core error not parsed")
	}
	gw := errors.New(`rpc error: code = Aborted desc = failed to endorse: chaincode response 500, PSERR|FORBIDDEN|only the current holder (board1) can hand over`)
	e := ParseError(gw)
	if e == nil || e.Code != "FORBIDDEN" || e.Msg != "only the current holder (board1) can hand over" {
		t.Fatalf("%+v", e)
	}
	if ParseError(errors.New("boom")) != nil {
		t.Fatal("plain error parsed")
	}
}
