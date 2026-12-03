package timeline

import "testing"

func p(n int64) *int64 { return &n }

func TestTrackerCheck(t *testing.T) {
	tests := []struct {
		name  string
		tr    Tracker
		epoch string
		seq   *int64
		want  Verdict
	}{
		{"no seq", Tracker{"e", 5}, "", nil, Apply},
		{"empty tracker", Tracker{}, "e", p(9), Apply},
		{"next", Tracker{"e", 5}, "e", p(6), Apply},
		{"duplicate", Tracker{"e", 5}, "e", p(5), Duplicate},
		{"old", Tracker{"e", 5}, "e", p(2), Duplicate},
		{"gap", Tracker{"e", 5}, "e", p(8), Gap},
		{"epoch change", Tracker{"e", 5}, "f", p(1), Reset},
		{"missing epoch on event", Tracker{"e", 5}, "", p(6), Apply},
	}
	for _, tt := range tests {
		if got := tt.tr.Check(tt.epoch, tt.seq); got != tt.want {
			t.Errorf("%s: got %v want %v", tt.name, got, tt.want)
		}
	}
}
