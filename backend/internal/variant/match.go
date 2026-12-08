package variant

import (
	"fmt"
	"sort"

	"github.com/paperseal/backend/internal/paper"
)

// Observed is what an investigator sees for one leaked question.
type Observed struct {
	QuestionID string   `json:"questionId"`
	Position   int      `json:"position,omitempty"`  // 1-based printed number; 0 = unknown
	OptionIDs  []string `json:"optionIds,omitempty"` // printed option order; nil = unknown
}

// FromLeakedPaper converts a leaked (possibly partial) variant into observations.
func FromLeakedPaper(p paper.Paper, skel paper.Skeleton) ([]Observed, error) {
	full := len(p.Questions) == len(skel)
	out := make([]Observed, 0, len(p.Questions))
	for i, q := range p.Questions {
		ob := Observed{QuestionID: q.ID, Position: q.Number}
		if ob.Position == 0 && full {
			ob.Position = i + 1
		}
		if len(q.Options) > 0 {
			for _, o := range q.Options {
				ob.OptionIDs = append(ob.OptionIDs, o.ID)
			}
		}
		out = append(out, ob)
	}
	return out, Validate(out, skel)
}

// Validate checks observations reference real questions/options.
func Validate(obs []Observed, skel paper.Skeleton) error {
	if len(obs) == 0 {
		return fmt.Errorf("no observations")
	}
	byID := map[string]paper.SkelQ{}
	for _, q := range skel {
		byID[q.ID] = q
	}
	seen := map[string]bool{}
	for _, o := range obs {
		sq, ok := byID[o.QuestionID]
		if !ok {
			return fmt.Errorf("unknown question id %q", o.QuestionID)
		}
		if seen[o.QuestionID] {
			return fmt.Errorf("duplicate question id %q", o.QuestionID)
		}
		seen[o.QuestionID] = true
		if o.Position < 0 || o.Position > len(skel) {
			return fmt.Errorf("question %s: position out of range", o.QuestionID)
		}
		valid := map[string]bool{}
		for _, id := range sq.OptionIDs {
			valid[id] = true
		}
		for _, id := range o.OptionIDs {
			if !valid[id] {
				return fmt.Errorf("question %s: unknown option %q", o.QuestionID, id)
			}
		}
	}
	return nil
}

// ExactOrdering returns the full ordering if the observation is complete
// (every question with a known position and full option list).
func ExactOrdering(obs []Observed, skel paper.Skeleton) (Ordering, bool) {
	if len(obs) != len(skel) {
		return nil, false
	}
	optCount := map[string]int{}
	for _, q := range skel {
		optCount[q.ID] = len(q.OptionIDs)
	}
	out := make(Ordering, len(skel))
	for _, o := range obs {
		if o.Position < 1 || len(o.OptionIDs) != optCount[o.QuestionID] || out[o.Position-1].ID != "" {
			return nil, false
		}
		out[o.Position-1] = OrderedQ{ID: o.QuestionID, OptionIDs: o.OptionIDs}
	}
	return out, true
}

// Score rates how well an observation matches a candidate ordering, in basis
// points (0..10000). ok=false if the observation carries no usable evidence.
//
//	pos  - fraction of known positions that match
//	pair - fraction of observed question pairs in the same relative order
//	opt  - mean fraction of option positions that match
//
// Weighted mean of available components (pos 1, pair 1, opt 2).
func Score(obs []Observed, cand Ordering) (bp int, ok bool) {
	posOf := map[string]int{}
	opts := map[string][]string{}
	for i, q := range cand {
		posOf[q.ID] = i + 1
		opts[q.ID] = q.OptionIDs
	}
	var wsum, total float64
	// Positions.
	var posN, posHit int
	for _, o := range obs {
		if o.Position > 0 {
			posN++
			if posOf[o.QuestionID] == o.Position {
				posHit++
			}
		}
	}
	if posN > 0 {
		total += 1 * float64(posHit) / float64(posN)
		wsum += 1
	}
	// Relative order (in observed order, or by position if given).
	ordered := append([]Observed{}, obs...)
	if posN == len(obs) {
		sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Position < ordered[j].Position })
	}
	if len(ordered) >= 2 {
		var pairs, conc int
		for i := 0; i < len(ordered); i++ {
			for j := i + 1; j < len(ordered); j++ {
				pairs++
				if posOf[ordered[i].QuestionID] < posOf[ordered[j].QuestionID] {
					conc++
				}
			}
		}
		total += 1 * float64(conc) / float64(pairs)
		wsum += 1
	}
	// Options.
	var optN int
	var optSum float64
	for _, o := range obs {
		if len(o.OptionIDs) == 0 {
			continue
		}
		c := opts[o.QuestionID]
		hit := 0
		for i := 0; i < len(o.OptionIDs) && i < len(c); i++ {
			if o.OptionIDs[i] == c[i] {
				hit++
			}
		}
		optN++
		optSum += float64(hit) / float64(len(o.OptionIDs))
	}
	if optN > 0 {
		total += 2 * optSum / float64(optN)
		wsum += 2
	}
	if wsum == 0 {
		return 0, false
	}
	return int(total / wsum * 10000), true
}

// Ranked is one centre's match score.
type Ranked struct {
	CentreID string `json:"centreId"`
	ScoreBP  int    `json:"scoreBp"`
}

// Thresholds for a conclusive best match.
const (
	MinScoreBP  = 6000
	MinMarginBP = 1000
)

// Rank scores every candidate and decides whether the best is conclusive.
func Rank(obs []Observed, cands map[string]Ordering) (ranking []Ranked, conclusive bool) {
	for id, o := range cands {
		bp, ok := Score(obs, o)
		if !ok {
			bp = 0
		}
		ranking = append(ranking, Ranked{CentreID: id, ScoreBP: bp})
	}
	sort.Slice(ranking, func(i, j int) bool {
		if ranking[i].ScoreBP != ranking[j].ScoreBP {
			return ranking[i].ScoreBP > ranking[j].ScoreBP
		}
		return ranking[i].CentreID < ranking[j].CentreID
	})
	if len(ranking) == 0 || ranking[0].ScoreBP < MinScoreBP {
		return ranking, false
	}
	if len(ranking) > 1 && ranking[0].ScoreBP-ranking[1].ScoreBP < MinMarginBP {
		return ranking, false
	}
	return ranking, true
}
