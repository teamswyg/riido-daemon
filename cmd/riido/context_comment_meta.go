package main

import "encoding/json"

// Compute display pagination after --comments-limit. Do not infer a count from
// the visible prefix or add it to sections which were not selected.
func addContextCommentMeta(page map[string]any) {
	total, ok := commentPageNumber(page["total"])
	if !ok {
		return
	}
	current, ok := commentPageNumber(page["page"])
	if !ok || current < 1 {
		return
	}
	meta := map[string]any{"total": total, "currentPage": current, "nextPage": page["nextPage"], "prevPage": nil}
	if current > 1 {
		meta["prevPage"] = current - 1
	}
	if limit, ok := commentPageNumber(page["limit"]); ok && limit > 0 {
		last := 0
		if total > 0 {
			last = 1 + (total-1)/limit
		}
		meta["lastPage"] = last
	}
	page["meta"] = meta
}

func commentPageNumber(value any) (int, bool) {
	switch v := value.(type) {
	case json.Number:
		n, e := v.Int64()
		return int(n), e == nil && n >= 0
	case int:
		return v, v >= 0
	}
	return 0, false
}
