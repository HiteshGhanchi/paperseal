package variant

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"github.com/paperseal/backend/internal/paper"
)

func skel(n int) paper.Skeleton {
	s := make(paper.Skeleton, n)
	for i := range s {
		s[i] = paper.SkelQ{ID: fmt.Sprintf("Q%d", i+1), OptionIDs: []string{"A", "B", "C", "D"}}
	}
	return s
}

func seed(b byte) []byte {
	s := make([]byte, 32)
	for i := range s {
		s[i] = b + byte(i)
	}
	return s
}

func TestGenerateDeterministicAndValid(t *testing.T) {
	sk := skel(8)
	a, b := Generate(sk, seed(0)), Generate(sk, seed(0))
	if Canonical(a) != Canonical(b) {
		t.Fatal("not deterministic")
	}
	if Canonical(a) == Canonical(Generate(sk, seed(1))) {
		t.Fatal("different seeds gave same ordering")
	}
	seen := map[string]bool{}
	for _, q := range a {
		seen[q.ID] = true
		o := append([]string{}, q.OptionIDs...)
		sort.Strings(o)
		if strings.Join(o, "") != "ABCD" {
			t.Fatalf("bad option permutation %v", q.OptionIDs)
		}
	}
	if len(seen) != 8 {
		t.Fatal("not a permutation")
	}
}

func TestGoldenVector(t *testing.T) {
	// Pinned so the derivation can never silently change between versions.
	got := Canonical(Generate(skel(5), seed(0)))
	const want = "PSFP1\nQ4:B,D,A,C\nQ5:A,D,C,B\nQ2:A,D,C,B\nQ1:A,B,D,C\nQ3:B,C,D,A\n"
	if got != want {
		t.Fatalf("golden vector changed:\n%s", got)
	}
}

func TestUniformity(t *testing.T) {
	counts := map[string]int{}
	for i := 0; i < 6000; i++ {
		xs := []string{"a", "b", "c"}
		shuffle(xs, NewDRBG([]byte(fmt.Sprint(i)), "u"))
		counts[strings.Join(xs, "")]++
	}
	if len(counts) != 6 {
		t.Fatalf("got %d permutations", len(counts))
	}
	for k, c := range counts {
		if c < 850 || c > 1150 {
			t.Fatalf("permutation %s count %d not uniform", k, c)
		}
	}
}

func TestApplyAndExact(t *testing.T) {
	p := paper.Paper{Title: "T"}
	for _, q := range skel(4) {
		pq := paper.Question{ID: q.ID, Text: "text " + q.ID}
		for _, o := range q.OptionIDs {
			pq.Options = append(pq.Options, paper.Option{ID: o, Text: o})
		}
		p.Questions = append(p.Questions, pq)
	}
	o := Generate(p.Skeleton(), seed(3))
	v := Apply(p, o)
	obs, err := FromLeakedPaper(v, p.Skeleton())
	if err != nil {
		t.Fatal(err)
	}
	ex, ok := ExactOrdering(obs, p.Skeleton())
	if !ok || FingerprintHash(ex) != FingerprintHash(o) {
		t.Fatal("exact reconstruction failed")
	}
	if bp, _ := Score(obs, o); bp != 10000 {
		t.Fatalf("full score %d", bp)
	}
}

func TestPartialMatchAccuracy(t *testing.T) {
	sk := skel(8)
	r := rand.New(rand.NewSource(1))
	correct := 0
	for trial := 0; trial < 50; trial++ {
		cands := map[string]Ordering{}
		for c := 0; c < 5; c++ {
			cands[fmt.Sprintf("centre%d", c)] = Generate(sk, seed(byte(trial*10+c)))
		}
		truth := fmt.Sprintf("centre%d", r.Intn(5))
		o := cands[truth]
		var obs []Observed
		for _, i := range r.Perm(8)[:3] {
			obs = append(obs, Observed{QuestionID: o[i].ID, Position: i + 1, OptionIDs: o[i].OptionIDs})
		}
		rank, ok := Rank(obs, cands)
		if ok && rank[0].CentreID == truth {
			correct++
		}
	}
	if correct < 48 {
		t.Fatalf("partial match accuracy %d/50", correct)
	}
}

func TestWeakObservationInconclusive(t *testing.T) {
	sk := skel(8)
	cands := map[string]Ordering{"a": Generate(sk, seed(1)), "b": Generate(sk, seed(2))}
	if _, ok := Rank([]Observed{{QuestionID: "Q1"}}, cands); ok {
		t.Fatal("no-evidence observation was conclusive")
	}
}

func TestValidateRejectsUnknown(t *testing.T) {
	if err := Validate([]Observed{{QuestionID: "Q99"}}, skel(3)); err == nil {
		t.Fatal("unknown question accepted")
	}
	if err := Validate([]Observed{{QuestionID: "Q1", OptionIDs: []string{"Z"}}}, skel(3)); err == nil {
		t.Fatal("unknown option accepted")
	}
}
