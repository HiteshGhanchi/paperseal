package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/paperseal/backend/internal/paper"
	"github.com/paperseal/backend/internal/pcrypto"
	"github.com/paperseal/backend/internal/store"
	"github.com/paperseal/backend/internal/variant"
	"github.com/paperseal/chaincode/core"
)

// LeakRequest is either a leaked (possibly partial) variant or raw observations.
type LeakRequest struct {
	LeakedVariant *paper.Paper       `json:"leakedVariant,omitempty"`
	Observed      []variant.Observed `json:"observed,omitempty"`
}

// TraceResult is the outcome of a leak investigation.
type TraceResult struct {
	TraceID         string           `json:"traceId"`
	Method          string           `json:"method"`
	MatchedCentreID string           `json:"matchedCentreId"`
	ScoreBP         int              `json:"scoreBp"`
	Ranking         []variant.Ranked `json:"ranking"`
	FingerprintHash string           `json:"fingerprintHash"`
	VerifiedOnChain bool             `json:"verifiedOnChain"` // EXACT only: leaked copy's fingerprint is on-chain
	SeedConsistent  bool             `json:"seedConsistent"`  // BEST_MATCH: scored variant equals the committed one
	MarginBP        int              `json:"marginBp"`        // BEST_MATCH: lead over the runner-up
	ObservedCount   int              `json:"observedCount"`
	CustodyLog      *core.CustodyLog `json:"custodyLog,omitempty"`
	TraceTx         string           `json:"traceTx"`
}

// TraceLeak attributes a leaked copy to a centre. A complete copy is matched
// exactly via the on-chain fingerprint index (no secrets needed). A partial copy
// is scored against every centre's regenerated variant, and the winner is then
// verified against its pre-committed on-chain fingerprint.
func (s *Service) TraceLeak(ctx context.Context, u *store.User, examID string, req LeakRequest) (*TraceResult, error) {
	c := Caller(u)
	p, err := s.DB.GetPaper(ctx, examID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, fail(http.StatusConflict, "STATE", "exam has no sealed paper")
	} else if err != nil {
		return nil, err
	}
	var obs []variant.Observed
	switch {
	case req.LeakedVariant != nil:
		obs, err = variant.FromLeakedPaper(*req.LeakedVariant, p.Skeleton)
	case len(req.Observed) > 0:
		obs, err = req.Observed, variant.Validate(req.Observed, p.Skeleton)
	default:
		err = errors.New("provide leakedVariant or observed")
	}
	if err != nil {
		return nil, fail(http.StatusBadRequest, "INVALID", "%v", err)
	}
	obsJSON, _ := json.Marshal(obs)
	res := &TraceResult{Method: core.MethodInconclusive, Ranking: []variant.Ranked{}, ObservedCount: len(obs)}

	// 1. Exact match through the on-chain fingerprint index.
	if ord, ok := variant.ExactOrdering(obs, p.Skeleton); ok {
		fp := variant.FingerprintHash(ord)
		if vc, err := s.Ledger.FindVariantByFingerprint(ctx, c, examID, fp); err == nil {
			res.Method, res.MatchedCentreID, res.ScoreBP, res.FingerprintHash, res.VerifiedOnChain = core.MethodExact, vc.CentreID, 10000, fp, true
			res.Ranking = []variant.Ranked{{CentreID: vc.CentreID, ScoreBP: 10000}}
		}
	}
	// 2. Best match by regenerating each centre's variant from its seed.
	if res.Method != core.MethodExact {
		rows, err := s.DB.ListVariants(ctx, examID)
		if err != nil {
			return nil, err
		}
		cands := map[string]variant.Ordering{}
		for _, r := range rows {
			seed, err := pcrypto.Open(s.MasterKey, r.SeedEnc, seedAAD(examID, r.CentreID))
			if err != nil {
				return nil, fail(http.StatusInternalServerError, "INTEGRITY", "cannot decrypt seed for %s", r.CentreID)
			}
			cands[r.CentreID] = variant.Generate(p.Skeleton, seed)
			pcrypto.Zero(seed)
		}
		ranking, conclusive := variant.Rank(obs, cands)
		res.Ranking = ranking
		if conclusive {
			best := ranking[0]
			res.Method, res.MatchedCentreID, res.ScoreBP = core.MethodBestMatch, best.CentreID, best.ScoreBP
			if len(ranking) > 1 {
				res.MarginBP = best.ScoreBP - ranking[1].ScoreBP
			} else {
				res.MarginBP = best.ScoreBP
			}
			res.FingerprintHash = variant.FingerprintHash(cands[best.CentreID])
			vcs, err := s.Ledger.GetVariantCommitments(ctx, c, examID)
			if err != nil {
				return nil, err
			}
			for _, vc := range vcs {
				if vc.CentreID == best.CentreID && vc.FingerprintHash == res.FingerprintHash {
					res.SeedConsistent = true
				}
			}
			if !res.SeedConsistent {
				return nil, fail(http.StatusInternalServerError, "INTEGRITY", "stored seed for %s does not match its on-chain commitment", best.CentreID)
			}
		}
	}

	rnd, _ := pcrypto.RandomBytes(6)
	res.TraceID = "TR-" + pcrypto.SHA256Hex(rnd)[:12]
	lt, err := s.Ledger.RecordLeakTrace(ctx, c, core.LeakTraceInput{ExamID: examID, TraceID: res.TraceID,
		ObservedHash: pcrypto.SHA256Hex(obsJSON), FingerprintHash: res.FingerprintHash, MatchedCentreID: res.MatchedCentreID,
		Method: res.Method, ScoreBP: res.ScoreBP, VerifiedOnChain: res.VerifiedOnChain})
	if err != nil {
		return nil, err
	}
	res.TraceTx, res.VerifiedOnChain = lt.TxID, lt.VerifiedOnChain
	if res.MatchedCentreID != "" {
		if log, err := s.Ledger.GetCustodyLog(ctx, c, examID, res.MatchedCentreID); err == nil {
			res.CustodyLog = log
		}
	}
	if err := s.DB.InsertLeakReport(ctx, res.TraceID, examID, u.ID, obs, res, res.TraceTx); err != nil {
		return nil, err
	}
	return res, nil
}
