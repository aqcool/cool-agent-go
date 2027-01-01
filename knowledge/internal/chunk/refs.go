package chunk

import (
	"context"
	"strconv"

	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Strings reads both native and JSON-decoded string arrays.
func Strings(v any) ([]string, bool) {
	switch list := v.(type) {
	case nil:
		return nil, true
	case []string:
		return list, true
	case []any:
		out := make([]string, len(list))
		for i, v := range list {
			var ok bool
			out[i], ok = v.(string)
			if !ok {
				return nil, false
			}
		}
		return out, true
	default:
		return nil, false
	}
}

// RefIDs decodes the decimal IDs of supporting source chunks.
func RefIDs(raw any) ([]int64, error) {
	values, ok := Strings(raw)
	if !ok || len(values) == 0 {
		return nil, store.ErrInvalid
	}
	ids := make([]int64, len(values))
	for i, v := range values {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return nil, store.ErrInvalid
		}
		ids[i] = id
	}
	return ids, nil
}

// VisibleIDs checks source references in bounded batches.
func VisibleIDs(ctx context.Context, db store.Chunks, s store.Scope, ids []int64) (map[int64]bool, error) {
	live := map[int64]bool{}
	for len(ids) > 0 {
		n := min(500, len(ids))
		rows, err := db.GetChunks(ctx, s, ids[:n])
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.Scope == s && r.Status != store.StatusDisabled {
				live[r.ID] = true
			}
		}
		ids = ids[n:]
	}
	return live, nil
}
