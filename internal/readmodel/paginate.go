// Package readmodel provides the default port.*Reader implementations,
// backed directly by the core repository interfaces the host already has
// ("strategy A" in the design plan). Lists are materialized in memory and
// cursor-sliced, which is appropriate for small/medium datasets; larger
// installations should use SQL-backed readers over projection tables.
package readmodel

import (
	"errors"
	"fmt"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/shared"
)

// paginate slices a pre-sorted item list according to req. The cursor is the
// id of the last item of the previous page. An unknown cursor (e.g. the item
// was deleted between requests) yields an empty page rather than restarting
// from the top, so clients never see duplicates.
func paginate[T any](items []T, id func(T) string, req port.PageRequest) port.Page[T] {
	req = req.Normalize()
	start := 0
	if req.Cursor != "" {
		start = -1
		for i, it := range items {
			if id(it) == req.Cursor {
				start = i + 1
				break
			}
		}
		if start == -1 {
			return port.Page[T]{}
		}
	}
	if start >= len(items) {
		return port.Page[T]{}
	}
	end := min(start+req.Limit, len(items))
	page := port.Page[T]{Items: items[start:end]}
	if end < len(items) {
		page.NextCursor = id(items[end-1])
	}
	return page
}

// notFound normalizes core's not-found domain errors to port.ErrNotFound so
// the API layer has a single error to map to 404.
func notFound(err error) error {
	var domainErr *shared.DomainError
	if errors.As(err, &domainErr) && domainErr.Code == shared.ErrCodeNotFound {
		return fmt.Errorf("%w: %s", port.ErrNotFound, domainErr.Message)
	}
	return err
}
