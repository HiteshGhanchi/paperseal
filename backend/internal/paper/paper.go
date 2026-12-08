// Package paper defines the question paper format.
package paper

import (
	"encoding/json"
	"fmt"
	"regexp"
)

var itemRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)

// Option is one answer choice.
type Option struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Question is one question with its options. Number is the printed position
// (1-based) in a rendered variant; 0 in the master.
type Question struct {
	ID      string   `json:"id"`
	Text    string   `json:"text"`
	Number  int      `json:"number,omitempty"`
	Options []Option `json:"options"`
}

// Paper is a whole question paper.
type Paper struct {
	Title     string     `json:"title"`
	Questions []Question `json:"questions"`
}

// SkelQ is a question without text: just ids, in master order.
type SkelQ struct {
	ID        string   `json:"id"`
	OptionIDs []string `json:"optionIds"`
}

// Skeleton is the text-free structure of a paper, enough to regenerate variants.
type Skeleton []SkelQ

// Validate checks structural rules.
func (p *Paper) Validate() error {
	if len(p.Title) == 0 || len(p.Title) > 200 {
		return fmt.Errorf("title must be 1..200 chars")
	}
	if len(p.Questions) < 2 || len(p.Questions) > 200 {
		return fmt.Errorf("paper must have 2..200 questions")
	}
	seen := map[string]bool{}
	for _, q := range p.Questions {
		if !itemRe.MatchString(q.ID) {
			return fmt.Errorf("invalid question id %q", q.ID)
		}
		if seen[q.ID] {
			return fmt.Errorf("duplicate question id %q", q.ID)
		}
		seen[q.ID] = true
		if q.Text == "" {
			return fmt.Errorf("question %s has no text", q.ID)
		}
		if len(q.Options) < 2 || len(q.Options) > 8 {
			return fmt.Errorf("question %s must have 2..8 options", q.ID)
		}
		so := map[string]bool{}
		for _, o := range q.Options {
			if !itemRe.MatchString(o.ID) || so[o.ID] {
				return fmt.Errorf("question %s: invalid or duplicate option id %q", q.ID, o.ID)
			}
			so[o.ID] = true
		}
	}
	return nil
}

// Skeleton extracts the ids in master order.
func (p *Paper) Skeleton() Skeleton {
	s := make(Skeleton, len(p.Questions))
	for i, q := range p.Questions {
		ids := make([]string, len(q.Options))
		for j, o := range q.Options {
			ids[j] = o.ID
		}
		s[i] = SkelQ{ID: q.ID, OptionIDs: ids}
	}
	return s
}

// Marshal returns canonical JSON.
func (p *Paper) Marshal() ([]byte, error) { return json.Marshal(p) }
