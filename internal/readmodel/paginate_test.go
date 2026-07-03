package readmodel

import (
	"testing"

	"github.com/contract-to-cash/console/port"
)

func TestPaginate(t *testing.T) {
	items := []string{"a", "b", "c", "d", "e"}
	ident := func(s string) string { return s }

	t.Run("first page with next cursor", func(t *testing.T) {
		page := paginate(items, ident, port.PageRequest{Limit: 2})
		if len(page.Items) != 2 || page.Items[0] != "a" || page.Items[1] != "b" {
			t.Fatalf("unexpected items: %v", page.Items)
		}
		if page.NextCursor != "b" {
			t.Errorf("NextCursor = %q, want %q", page.NextCursor, "b")
		}
	})

	t.Run("middle page resumes after cursor", func(t *testing.T) {
		page := paginate(items, ident, port.PageRequest{Cursor: "b", Limit: 2})
		if len(page.Items) != 2 || page.Items[0] != "c" || page.Items[1] != "d" {
			t.Fatalf("unexpected items: %v", page.Items)
		}
		if page.NextCursor != "d" {
			t.Errorf("NextCursor = %q, want %q", page.NextCursor, "d")
		}
	})

	t.Run("last page has empty next cursor", func(t *testing.T) {
		page := paginate(items, ident, port.PageRequest{Cursor: "d", Limit: 2})
		if len(page.Items) != 1 || page.Items[0] != "e" {
			t.Fatalf("unexpected items: %v", page.Items)
		}
		if page.NextCursor != "" {
			t.Errorf("NextCursor = %q, want empty", page.NextCursor)
		}
	})

	t.Run("exact boundary has empty next cursor", func(t *testing.T) {
		page := paginate(items, ident, port.PageRequest{Cursor: "c", Limit: 2})
		if len(page.Items) != 2 {
			t.Fatalf("unexpected items: %v", page.Items)
		}
		if page.NextCursor != "" {
			t.Errorf("NextCursor = %q, want empty (no items remain)", page.NextCursor)
		}
	})

	t.Run("unknown cursor yields empty page", func(t *testing.T) {
		page := paginate(items, ident, port.PageRequest{Cursor: "zzz", Limit: 2})
		if len(page.Items) != 0 || page.NextCursor != "" {
			t.Fatalf("expected empty page, got %+v", page)
		}
	})

	t.Run("empty input", func(t *testing.T) {
		page := paginate(nil, ident, port.PageRequest{Limit: 2})
		if len(page.Items) != 0 || page.NextCursor != "" {
			t.Fatalf("expected empty page, got %+v", page)
		}
	})

	t.Run("zero limit uses default", func(t *testing.T) {
		page := paginate(items, ident, port.PageRequest{})
		if len(page.Items) != len(items) {
			t.Fatalf("expected all %d items under default limit, got %d", len(items), len(page.Items))
		}
	})
}
