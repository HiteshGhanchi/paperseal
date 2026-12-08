package pcrypto

import (
	"crypto/rand"
	"errors"
	"io"
)

// Split divides secret into n shares, any k of which reconstruct it. Each share
// is y_0..y_{len-1} || x with x in 1..n. Each secret byte gets its own random
// polynomial of degree k-1 whose constant term is that byte.
func Split(secret []byte, n, k int) ([][]byte, error) {
	if k < 2 || k > n || n > 255 {
		return nil, errors.New("shamir: need 2 <= k <= n <= 255")
	}
	if len(secret) == 0 {
		return nil, errors.New("shamir: empty secret")
	}
	shares := make([][]byte, n)
	for i := range shares {
		shares[i] = make([]byte, len(secret)+1)
		shares[i][len(secret)] = byte(i + 1)
	}
	coeffs := make([]byte, k)
	for b, s := range secret {
		coeffs[0] = s
		if _, err := io.ReadFull(rand.Reader, coeffs[1:]); err != nil {
			return nil, err
		}
		for i := 0; i < n; i++ {
			shares[i][b] = evalPoly(coeffs, byte(i+1))
		}
	}
	Zero(coeffs)
	return shares, nil
}

// evalPoly evaluates the polynomial at x using Horner's method.
func evalPoly(coeffs []byte, x byte) byte {
	var y byte
	for i := len(coeffs) - 1; i >= 0; i-- {
		y = gfAdd(gfMul(y, x), coeffs[i])
	}
	return y
}

// Combine reconstructs the secret by Lagrange interpolation at x=0. With fewer
// than k shares it returns an unrelated value; callers verify with a commitment.
func Combine(shares [][]byte) ([]byte, error) {
	if len(shares) < 2 {
		return nil, errors.New("shamir: need at least 2 shares")
	}
	l := len(shares[0])
	if l < 2 {
		return nil, errors.New("shamir: share too short")
	}
	xs := make([]byte, len(shares))
	seen := map[byte]bool{}
	for i, s := range shares {
		if len(s) != l {
			return nil, errors.New("shamir: share length mismatch")
		}
		x := s[l-1]
		if x == 0 || seen[x] {
			return nil, errors.New("shamir: invalid or duplicate share x")
		}
		seen[x] = true
		xs[i] = x
	}
	secret := make([]byte, l-1)
	for b := range secret {
		var acc byte
		for i := range shares {
			// basis_i(0) = prod_{j!=i} x_j / (x_j - x_i); subtraction is XOR.
			num, den := byte(1), byte(1)
			for j := range shares {
				if i == j {
					continue
				}
				num = gfMul(num, xs[j])
				den = gfMul(den, gfAdd(xs[j], xs[i]))
			}
			acc = gfAdd(acc, gfMul(shares[i][b], gfDiv(num, den)))
		}
		secret[b] = acc
	}
	return secret, nil
}
