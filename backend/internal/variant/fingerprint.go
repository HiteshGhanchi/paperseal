package variant

import (
	"strings"

	"github.com/paperseal/backend/internal/pcrypto"
)

// Canonical returns the canonical fingerprint string of an ordering:
// "PSFP1\n" then "qid:opt,opt,...\n" per question in variant order.
func Canonical(o Ordering) string {
	var b strings.Builder
	b.WriteString("PSFP1\n")
	for _, q := range o {
		b.WriteString(q.ID)
		b.WriteByte(':')
		b.WriteString(strings.Join(q.OptionIDs, ","))
		b.WriteByte('\n')
	}
	return b.String()
}

// FingerprintHash is hex(sha256(Canonical(o))). It is unsalted on purpose so
// anyone with a complete leaked copy can check it against the chain; the secret
// seeds make it infeasible to enumerate before the exam.
func FingerprintHash(o Ordering) string { return pcrypto.SHA256Hex([]byte(Canonical(o))) }
