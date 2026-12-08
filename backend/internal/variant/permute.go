package variant

import "github.com/paperseal/backend/internal/paper"

// OrderedQ is one question in variant order with its option order.
type OrderedQ struct {
	ID        string   `json:"id"`
	OptionIDs []string `json:"optionIds"`
}

// Ordering is a full variant layout.
type Ordering []OrderedQ

const labelQuestions = "paperseal/v1/questions"

func labelOptions(qid string) string { return "paperseal/v1/options/" + qid }

// shuffle is Fisher-Yates driven by the DRBG.
func shuffle[T any](xs []T, d *DRBG) {
	for i := len(xs) - 1; i > 0; i-- {
		j := d.Uniform(i + 1)
		xs[i], xs[j] = xs[j], xs[i]
	}
}

// Generate deterministically derives a variant ordering from a seed.
func Generate(skel paper.Skeleton, seed []byte) Ordering {
	qs := make([]paper.SkelQ, len(skel))
	copy(qs, skel)
	shuffle(qs, NewDRBG(seed, labelQuestions))
	out := make(Ordering, len(qs))
	for i, q := range qs {
		opts := append([]string{}, q.OptionIDs...)
		shuffle(opts, NewDRBG(seed, labelOptions(q.ID)))
		out[i] = OrderedQ{ID: q.ID, OptionIDs: opts}
	}
	return out
}

// Apply renders a full paper in the given variant order with 1-based numbers.
func Apply(p paper.Paper, o Ordering) paper.Paper {
	byID := map[string]paper.Question{}
	for _, q := range p.Questions {
		byID[q.ID] = q
	}
	out := paper.Paper{Title: p.Title, Questions: make([]paper.Question, len(o))}
	for i, oq := range o {
		src := byID[oq.ID]
		optByID := map[string]paper.Option{}
		for _, op := range src.Options {
			optByID[op.ID] = op
		}
		q := paper.Question{ID: src.ID, Text: src.Text, Number: i + 1, Options: make([]paper.Option, len(oq.OptionIDs))}
		for j, id := range oq.OptionIDs {
			q.Options[j] = optByID[id]
		}
		out.Questions[i] = q
	}
	return out
}
