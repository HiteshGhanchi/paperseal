package pcrypto

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func init() { KDFParams = Argon2Params{Time: 1, Memory: 8 * 1024, Threads: 1} }

func TestAEADRoundTripAndTamper(t *testing.T) {
	k, _ := NewKey()
	aad := AAD("E1", "master")
	blob, err := Seal(k, []byte("secret paper"), aad)
	if err != nil {
		t.Fatal(err)
	}
	pt, err := Open(k, blob, aad)
	if err != nil || string(pt) != "secret paper" {
		t.Fatalf("%q %v", pt, err)
	}
	bad := append([]byte{}, blob...)
	bad[len(bad)-1] ^= 1
	if _, err := Open(k, bad, aad); err == nil {
		t.Fatal("tampered blob opened")
	}
	if _, err := Open(k, blob, AAD("E1", "variant:c1")); err == nil {
		t.Fatal("wrong AAD opened")
	}
	k2, _ := NewKey()
	if _, err := Open(k2, blob, aad); err == nil {
		t.Fatal("wrong key opened")
	}
}

func TestGFInverse(t *testing.T) {
	for a := 1; a < 256; a++ {
		if gfMul(byte(a), gfInv(byte(a))) != 1 {
			t.Fatalf("inverse failed for %d", a)
		}
		if gfMul(byte(a), 7) != gfMulSlow(byte(a), 7) {
			t.Fatalf("table mul mismatch for %d", a)
		}
	}
}

func subsets(n, k int) [][]int {
	var out [][]int
	var rec func(start int, cur []int)
	rec = func(start int, cur []int) {
		if len(cur) == k {
			out = append(out, append([]int{}, cur...))
			return
		}
		for i := start; i < n; i++ {
			rec(i+1, append(cur, i))
		}
	}
	rec(0, nil)
	return out
}

func TestShamirAllSubsets(t *testing.T) {
	secret, _ := NewKey()
	for _, nk := range [][2]int{{3, 2}, {5, 3}, {4, 4}} {
		n, k := nk[0], nk[1]
		shares, err := Split(secret, n, k)
		if err != nil {
			t.Fatal(err)
		}
		for _, sub := range subsets(n, k) {
			var pick [][]byte
			for _, i := range sub {
				pick = append(pick, shares[i])
			}
			got, err := Combine(pick)
			if err != nil || !bytes.Equal(got, secret) {
				t.Fatalf("n=%d k=%d subset %v failed", n, k, sub)
			}
		}
		if k > 2 {
			got, _ := Combine(shares[:k-1])
			if bytes.Equal(got, secret) {
				t.Fatal("k-1 shares recovered the secret")
			}
		}
	}
}

func TestShamirErrors(t *testing.T) {
	s, _ := NewKey()
	if _, err := Split(s, 3, 1); err == nil {
		t.Fatal("k=1 accepted")
	}
	if _, err := Split(s, 2, 3); err == nil {
		t.Fatal("k>n accepted")
	}
	sh, _ := Split(s, 3, 2)
	if _, err := Combine([][]byte{sh[0], sh[0]}); err == nil {
		t.Fatal("duplicate x accepted")
	}
	if _, err := Combine([][]byte{sh[0], sh[1][:5]}); err == nil {
		t.Fatal("length mismatch accepted")
	}
}

func TestSealedBoxAndWrap(t *testing.T) {
	kp, _ := NewBoxKeyPair()
	sealed, _ := SealTo(kp.Public, []byte("share"))
	pt, err := OpenSealed(kp, sealed)
	if err != nil || string(pt) != "share" {
		t.Fatal(err)
	}
	other, _ := NewBoxKeyPair()
	if _, err := OpenSealed(other, sealed); err == nil {
		t.Fatal("wrong key opened box")
	}
	w, salt, _ := WrapPrivateKey(kp.Private, "pw")
	priv, err := UnwrapPrivateKey(w, salt, "pw")
	if err != nil || *priv != *kp.Private {
		t.Fatal("unwrap failed")
	}
	if _, err := UnwrapPrivateKey(w, salt, "nope"); err == nil {
		t.Fatal("wrong password unwrapped")
	}
}

func TestKeyCommitmentVector(t *testing.T) {
	k := make([]byte, 32)
	got := KeyCommitment(k)
	if len(got) != 64 {
		t.Fatal(got)
	}
	if _, err := hex.DecodeString(got); err != nil {
		t.Fatal(err)
	}
	if KeyCommitment(k) != got || KeyCommitment(append([]byte{1}, k[1:]...)) == got {
		t.Fatal("commitment not deterministic/binding")
	}
}
