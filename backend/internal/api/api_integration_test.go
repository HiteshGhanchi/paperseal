//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/paperseal/backend/internal/api"
	"github.com/paperseal/backend/internal/blob"
	"github.com/paperseal/backend/internal/ledger/dev"
	"github.com/paperseal/backend/internal/paper"
	"github.com/paperseal/backend/internal/pcrypto"
	"github.com/paperseal/backend/internal/seed"
	"github.com/paperseal/backend/internal/service"
	"github.com/paperseal/backend/internal/store"
)

type harness struct {
	t      *testing.T
	app    *fiber.App
	tokens map[string]string
	blob   *blob.Mem
}

func setup(t *testing.T) *harness {
	url := os.Getenv("PS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("PS_TEST_DATABASE_URL not set")
	}
	pcrypto.KDFParams = pcrypto.Argon2Params{Time: 1, Memory: 8 * 1024, Threads: 1}
	ctx := context.Background()
	schema := fmt.Sprintf("test_%d", time.Now().UnixNano())
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); admin.Close(context.Background()) })
	cfg, _ := pgxpool.ParseConfig(url)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := store.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := seed.EnsureUsers(ctx, db); err != nil {
		t.Fatal(err)
	}
	l, err := dev.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	mem := blob.NewMem()
	mk := make([]byte, 32)
	svc := &service.Service{DB: db, Blob: mem, Ledger: l, MasterKey: mk}
	h := &harness{t: t, app: api.New(&api.Server{Svc: svc, JWTSecret: []byte("test")}, api.Options{Quiet: true}), tokens: map[string]string{}, blob: mem}
	for _, u := range seed.Users {
		var out struct{ Token string }
		h.do("", "POST", "/api/auth/login", map[string]string{"username": u.ID, "password": seed.DemoPassword}, 200, &out)
		h.tokens[u.ID] = out.Token
	}
	return h
}

func (h *harness) do(as, method, path string, body any, want int, out any) {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	if as != "" {
		req.Header.Set("Authorization", "Bearer "+h.tokens[as])
	}
	resp, err := h.app.Test(req, 30000)
	if err != nil {
		h.t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		h.t.Fatalf("%s %s as %s: want %d got %d: %s", method, path, as, want, resp.StatusCode, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			h.t.Fatalf("decode: %v: %s", err, b)
		}
	}
}

func loadPaper(t *testing.T) paper.Paper {
	b, err := os.ReadFile("../../../scripts/data/paper.json")
	if err != nil {
		t.Fatal(err)
	}
	var p paper.Paper
	json.Unmarshal(b, &p)
	return p
}

func TestFullStory(t *testing.T) {
	h := setup(t)
	exam := "EXAM-IT-1"
	start := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	create := map[string]any{"examId": exam, "title": "Physics", "startTime": start, "k": 2,
		"custodians": []string{"custodian1", "custodian2", "custodian3"}, "centres": []string{"centre1", "centre2", "centre3"}}

	// Role checks.
	h.do("custodian1", "POST", "/api/exams", create, 403, nil)
	h.do("", "GET", "/api/exams", nil, 401, nil)
	bad := map[string]any{}
	for k, v := range create {
		bad[k] = v
	}
	bad["custodians"] = []string{"custodian1", "centre1"}
	h.do("board1", "POST", "/api/exams", bad, 400, nil)

	h.do("board1", "POST", "/api/exams", create, 201, nil)
	h.do("board1", "POST", "/api/exams", create, 409, nil)

	var sealed service.SealResult
	h.do("board1", "POST", "/api/exams/"+exam+"/paper", loadPaper(t), 200, &sealed)
	if sealed.Exam.Status != "SEALED" || len(sealed.Variants) != 3 {
		t.Fatalf("%+v", sealed)
	}
	h.do("board1", "POST", "/api/exams/"+exam+"/paper", loadPaper(t), 409, nil)

	// Early release is rejected by the time-lock and logged.
	var rr map[string]any
	h.do("custodian1", "POST", "/api/exams/"+exam+"/release", map[string]string{"password": "wrong"}, 401, nil)
	h.do("custodian1", "POST", "/api/exams/"+exam+"/release", map[string]string{"password": seed.DemoPassword}, 423, &rr)
	if rr["outcome"] != "REJECTED_TIMELOCK" {
		t.Fatalf("%v", rr)
	}
	h.do("centre2", "GET", "/api/exams/"+exam+"/variant", nil, 423, nil)

	// Custody chain: board -> courier -> centre (centre1 with a wrong seal).
	for _, c := range []string{"centre1", "centre2", "centre3"} {
		h.do("board1", "POST", "/api/exams/"+exam+"/custody/"+c+"/handover", map[string]string{"to": "courier1", "location": "Press", "sealNo": "SEAL-" + c}, 200, nil)
		seal := "SEAL-" + c
		if c == "centre1" {
			seal = "SEAL-TAMPERED"
		}
		h.do("courier1", "POST", "/api/exams/"+exam+"/custody/"+c+"/handover", map[string]string{"to": c, "location": "Centre", "sealNo": seal}, 200, nil)
	}
	h.do("courier1", "POST", "/api/exams/"+exam+"/custody/centre1/handover", map[string]string{"to": "courier1", "location": "x", "sealNo": "y"}, 403, nil)
	h.do("board1", "POST", "/api/exams/"+exam+"/custody/centre2/handover", map[string]string{"to": "centre_2_typo", "location": "x", "sealNo": "y"}, 400, nil)
	var log1 struct {
		Events []struct{ SealMismatch bool }
	}
	h.do("investigator1", "GET", "/api/exams/"+exam+"/custody/centre1", nil, 200, &log1)
	if len(log1.Events) != 2 || !log1.Events[1].SealMismatch {
		t.Fatalf("%+v", log1)
	}

	// Advance the dev clock past the start time.
	h.do("board1", "POST", "/api/dev/clock", map[string]int{"advanceSeconds": 3700}, 200, nil)
	h.do("custodian1", "POST", "/api/exams/"+exam+"/release", map[string]string{"password": seed.DemoPassword}, 200, &rr)
	h.do("custodian2", "POST", "/api/exams/"+exam+"/release", map[string]string{"password": seed.DemoPassword}, 200, &rr)
	if rr["status"] != "OPEN" {
		t.Fatalf("%v", rr)
	}
	h.do("custodian2", "POST", "/api/exams/"+exam+"/release", map[string]string{"password": seed.DemoPassword}, 409, nil)

	var v service.VariantView
	h.do("centre2", "GET", "/api/exams/"+exam+"/variant", nil, 200, &v)
	if len(v.Variant.Questions) != 8 || v.Variant.Questions[0].Number != 1 {
		t.Fatalf("%+v", v.Variant)
	}

	// Full leak: exact match through the on-chain fingerprint index.
	var tr service.TraceResult
	h.do("investigator1", "POST", "/api/exams/"+exam+"/leak-trace", map[string]any{"leakedVariant": v.Variant}, 200, &tr)
	if tr.Method != "EXACT" || tr.MatchedCentreID != "centre2" || !tr.VerifiedOnChain || tr.CustodyLog == nil {
		t.Fatalf("%+v", tr)
	}
	// Partial leak (3 questions): best match, verified against the commitment.
	part := v.Variant
	part.Questions = part.Questions[2:5]
	h.do("investigator1", "POST", "/api/exams/"+exam+"/leak-trace", map[string]any{"leakedVariant": part}, 200, &tr)
	if tr.Method != "BEST_MATCH" || tr.MatchedCentreID != "centre2" || tr.VerifiedOnChain || !tr.SeedConsistent || tr.MarginBP < 1000 {
		t.Fatalf("%+v", tr)
	}
	h.do("board1", "POST", "/api/exams/"+exam+"/leak-trace", map[string]any{"leakedVariant": part}, 403, nil)

	var audit struct {
		Events []struct{ Type, Detail string }
	}
	h.do("investigator1", "GET", "/api/exams/"+exam+"/audit", nil, 200, &audit)
	var sawTimelock, sawOpen bool
	for _, e := range audit.Events {
		sawTimelock = sawTimelock || strings.Contains(e.Detail, "REJECTED_TIMELOCK")
		sawOpen = sawOpen || e.Type == "EXAM_OPENED"
	}
	if !sawTimelock || !sawOpen {
		t.Fatalf("audit missing events: %+v", audit.Events)
	}
	h.do("custodian3", "GET", "/api/exams/"+exam+"/audit", nil, 403, nil)
}

func TestTamperedCiphertextDetected(t *testing.T) {
	h := setup(t)
	exam := "EXAM-IT-2"
	h.do("board1", "POST", "/api/exams", map[string]any{"examId": exam, "title": "T", "startTime": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		"k": 2, "custodians": []string{"custodian1", "custodian2"}, "centres": []string{"centre1"}}, 201, nil)
	h.do("board1", "POST", "/api/exams/"+exam+"/paper", loadPaper(t), 200, nil)
	h.do("board1", "POST", "/api/dev/clock", map[string]int{"advanceSeconds": 3700}, 200, nil)
	h.do("custodian1", "POST", "/api/exams/"+exam+"/release", map[string]string{"password": seed.DemoPassword}, 200, nil)
	h.do("custodian2", "POST", "/api/exams/"+exam+"/release", map[string]string{"password": seed.DemoPassword}, 200, nil)
	var k string
	for _, key := range h.blob.Keys() {
		if strings.HasPrefix(key, "exams/"+exam+"/") && strings.HasSuffix(key, "/variants/centre1.psl") {
			k = key
		}
	}
	b, err := h.blob.Get(context.Background(), k)
	if err != nil {
		t.Fatalf("variant blob %q: %v", k, err)
	}
	b[len(b)-1] ^= 0xff
	h.blob.Put(context.Background(), k, b)
	var e struct{ Error struct{ Code string } }
	h.do("centre1", "GET", "/api/exams/"+exam+"/variant", nil, http.StatusInternalServerError, &e)
	if e.Error.Code != "INTEGRITY" {
		t.Fatalf("%+v", e)
	}
}

func TestIsolationAndUploadClaim(t *testing.T) {
	h := setup(t)
	exam := "EXAM-IT-3"
	h.do("board1", "POST", "/api/exams", map[string]any{"examId": exam, "title": "T", "startTime": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		"k": 2, "custodians": []string{"custodian1", "custodian2"}, "centres": []string{"centre1"}}, 201, nil)
	// Non-participants cannot read the exam.
	h.do("centre2", "GET", "/api/exams/"+exam, nil, 403, nil)
	h.do("custodian3", "GET", "/api/exams/"+exam, nil, 403, nil)
	var list []map[string]any
	h.do("custodian3", "GET", "/api/exams", nil, 200, &list)
	if len(list) != 0 {
		t.Fatalf("custodian3 sees %d exams", len(list))
	}
	// Too-small papers are rejected.
	tiny := paper.Paper{Title: "tiny", Questions: []paper.Question{
		{ID: "Q1", Text: "a", Options: []paper.Option{{ID: "A", Text: "x"}, {ID: "B", Text: "y"}}},
		{ID: "Q2", Text: "b", Options: []paper.Option{{ID: "A", Text: "x"}, {ID: "B", Text: "y"}}}}}
	h.do("board1", "POST", "/api/exams/"+exam+"/paper", tiny, 400, nil)
	// Two concurrent uploads: exactly one wins, and the winner stays decryptable.
	ch := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() {
			b, _ := json.Marshal(loadPaper(t))
			req := httptest.NewRequest("POST", "/api/exams/"+exam+"/paper", bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+h.tokens["board1"])
			resp, err := h.app.Test(req, 30000)
			if err != nil {
				ch <- 0
				return
			}
			ch <- resp.StatusCode
		}()
	}
	a, b := <-ch, <-ch
	if !((a == 200 && b == 409) || (a == 409 && b == 200)) {
		t.Fatalf("concurrent uploads returned %d and %d", a, b)
	}
	h.do("board1", "POST", "/api/dev/clock", map[string]int{"advanceSeconds": 3700}, 200, nil)
	h.do("custodian1", "POST", "/api/exams/"+exam+"/release", map[string]string{"password": seed.DemoPassword}, 200, nil)
	h.do("custodian2", "POST", "/api/exams/"+exam+"/release", map[string]string{"password": seed.DemoPassword}, 200, nil)
	h.do("centre1", "GET", "/api/exams/"+exam+"/variant", nil, 200, nil)
}
