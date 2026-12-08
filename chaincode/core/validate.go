package core

import (
	"encoding/hex"
	"regexp"
	"time"
)

var idRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,64}$`)

func validID(field, v string) error {
	if !idRe.MatchString(v) {
		return errf(CodeInvalid, "%s %q must match %s", field, v, idRe.String())
	}
	return nil
}

func validHash(field, v string) error {
	if len(v) != 64 || !isLowerHex(v) {
		return errf(CodeInvalid, "%s must be 64 lowercase hex chars", field)
	}
	return nil
}

func isLowerHex(v string) bool {
	for _, c := range v {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func validHex(field, v string, minLen, maxLen int) ([]byte, error) {
	if len(v) < minLen || len(v) > maxLen || len(v)%2 != 0 || !isLowerHex(v) {
		return nil, errf(CodeInvalid, "%s must be lowercase hex, %d..%d chars", field, minLen, maxLen)
	}
	b, _ := hex.DecodeString(v)
	return b, nil
}

func lenBetween(field, v string, min, max int) error {
	if len(v) < min || len(v) > max {
		return errf(CodeInvalid, "%s length must be %d..%d", field, min, max)
	}
	return nil
}

func fmtTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(field, v string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, errf(CodeInvalid, "%s must be RFC3339: %v", field, err)
	}
	return t.UTC(), nil
}
