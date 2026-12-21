package userapi

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
)

const nativeOffsetLimit = 100

// collectOffsetPages returns a logical page backed by bounded native reads.
// For example, page 2 of size 101 starts one row into native page 2 and ends
// two rows into native page 3. Never preallocate a user-supplied limit.
func collectOffsetPages[T any](ctx context.Context, requested CommentPagination, fetch func(CommentPagination) ([]T, *OffsetMeta, error), id func(T) string) ([]T, *OffsetMeta, error) {
	page, limit, valid := requested.nativeRange()
	if !valid || page*limit > math.MaxInt32 {
		return nil, nil, ErrInvalidRequest
	}
	start, end := (page-1)*limit, page*limit
	items := []T{}
	seen := make(map[string]bool)
	total := int64(-1)
	for start < end {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		size := int64(nativeOffsetLimit)
		// Only the very last native page can overflow the server's int32 end.
		if (start/size+1)*size > math.MaxInt32 {
			size = 1
		}
		number := start/size + 1
		native := CommentPagination{Page: strconv.FormatInt(number, 10), Limit: strconv.FormatInt(size, 10)}
		rows, meta, err := fetch(native)
		if err != nil {
			return nil, nil, err
		}
		if rows == nil || !validCommentMeta(meta, native) || total >= 0 && total != int64(*meta.Total) {
			return nil, nil, ErrInvalidResponse
		}
		total = int64(*meta.Total)
		base := (number - 1) * size
		if int64(len(rows)) != min(size, max(total-base, 0)) {
			return nil, nil, ErrInvalidResponse
		}
		end = min(end, total)
		if start >= end {
			break
		}
		stop := min(base+size, end)
		for _, item := range rows[start-base : stop-base] {
			key := id(item)
			if key == "" || seen[key] {
				return nil, nil, ErrInvalidResponse
			}
			seen[key] = true
			items = append(items, item)
		}
		start = stop
	}
	current, count, last := int32(page), int32(total), int32((total+limit-1)/limit)
	meta := &OffsetMeta{CurrentPage: &current, Total: &count, LastPage: &last, NextPage: json.RawMessage("null"), PrevPage: json.RawMessage("null")}
	if current > 1 {
		meta.PrevPage = json.RawMessage(strconv.FormatInt(page-1, 10))
	}
	if current < last {
		meta.NextPage = json.RawMessage(strconv.FormatInt(page+1, 10))
	}
	return items, meta, nil
}
