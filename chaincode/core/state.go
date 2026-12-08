package core

import (
	"encoding/json"
	"sort"
)

func getJSON(s Stub, k string, v any) (bool, error) {
	b, err := s.GetState(k)
	if err != nil {
		return false, errf(CodeInternal, "get state: %v", err)
	}
	if b == nil {
		return false, nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return false, errf(CodeInternal, "decode state: %v", err)
	}
	return true, nil
}

func putJSON(s Stub, k string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return errf(CodeInternal, "encode state: %v", err)
	}
	if err := s.PutState(k, b); err != nil {
		return errf(CodeInternal, "put state: %v", err)
	}
	return nil
}

// listJSON decodes every value under a partial composite key into a slice.
func listJSON[T any](s Stub, obj string, attrs ...string) ([]T, error) {
	kvs, err := s.GetByPartialCompositeKey(obj, attrs)
	if err != nil {
		return nil, errf(CodeInternal, "range query: %v", err)
	}
	out := make([]T, 0, len(kvs))
	for _, kv := range kvs {
		var v T
		if err := json.Unmarshal(kv.Value, &v); err != nil {
			return nil, errf(CodeInternal, "decode %s: %v", obj, err)
		}
		out = append(out, v)
	}
	return out, nil
}

// DecodeInput strictly decodes a JSON argument.
func DecodeInput(arg string, v any) error {
	dec := json.NewDecoder(stringsReader(arg))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errf(CodeInvalid, "bad input JSON: %v", err)
	}
	return nil
}

func sortByTime[T any](xs []T, ts func(T) (string, string)) {
	sort.SliceStable(xs, func(i, j int) bool {
		ai, bi := ts(xs[i])
		aj, bj := ts(xs[j])
		if ai != aj {
			return ai < aj
		}
		return bi < bj
	})
}
