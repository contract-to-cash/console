package port

import "testing"

func TestPageRequestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   PageRequest
		want int
	}{
		{"zero limit gets default", PageRequest{}, DefaultPageLimit},
		{"negative limit gets default", PageRequest{Limit: -5}, DefaultPageLimit},
		{"in-range limit kept", PageRequest{Limit: 10}, 10},
		{"over max clamped", PageRequest{Limit: 10_000}, MaxPageLimit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.in.Normalize()
			if got.Limit != tt.want {
				t.Errorf("Normalize().Limit = %d, want %d", got.Limit, tt.want)
			}
		})
	}
}

func TestPageRequestNormalizeKeepsCursor(t *testing.T) {
	got := PageRequest{Cursor: "abc", Limit: 0}.Normalize()
	if got.Cursor != "abc" {
		t.Errorf("Normalize() dropped cursor: got %q", got.Cursor)
	}
}
