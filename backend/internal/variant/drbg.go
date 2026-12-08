// Package variant generates per-centre paper variants from secret seeds,
// fingerprints them, and matches leaked copies back to a centre.
package variant

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"math"
)

// DRBG is a deterministic byte stream: block_i = HMAC-SHA256(seed, label||0x00||uint64be(i)).
type DRBG struct {
	seed  []byte
	label string
	ctr   uint64
	buf   []byte
}

// NewDRBG creates a stream for one label.
func NewDRBG(seed []byte, label string) *DRBG { return &DRBG{seed: seed, label: label} }

func (d *DRBG) read(n int) []byte {
	for len(d.buf) < n {
		m := hmac.New(sha256.New, d.seed)
		m.Write([]byte(d.label))
		m.Write([]byte{0})
		var c [8]byte
		binary.BigEndian.PutUint64(c[:], d.ctr)
		m.Write(c[:])
		d.ctr++
		d.buf = append(d.buf, m.Sum(nil)...)
	}
	out := d.buf[:n]
	d.buf = d.buf[n:]
	return out
}

// Uniform returns an unbiased integer in [0, n) by rejection sampling.
func (d *DRBG) Uniform(n int) int {
	if n <= 1 {
		return 0
	}
	un := uint64(n)
	limit := math.MaxUint64 - math.MaxUint64%un
	for {
		v := binary.BigEndian.Uint64(d.read(8))
		if v < limit {
			return int(v % un)
		}
	}
}
