package worklog

import (
	"slices"
	"testing"
	"time"
)

// clk is minute m of an arbitrary day, UTC.
func clk(m int) time.Time {
	return time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).Add(time.Duration(m) * time.Minute)
}

func ats(ms ...int) []time.Time {
	var out []time.Time
	for _, m := range ms {
		out = append(out, clk(m))
	}
	return out
}

func TestCut(t *testing.T) {
	const gap = 15 * time.Minute
	for _, tc := range []struct {
		name            string
		open, close     int
		human, activity []int
		want            []Span
	}{
		{"single message with a reply", 0, 120, []int{10}, []int{11, 12}, []Span{{clk(10), clk(12)}}},
		{"reply running past the gap", 0, 120, []int{10}, []int{20, 30, 40, 50}, []Span{{clk(10), clk(50)}}},
		{"gap exactly at the boundary extends", 0, 120, []int{10}, []int{25}, []Span{{clk(10), clk(25)}}},
		{"gap one minute past the boundary cuts", 0, 120, []int{10}, []int{26}, []Span{{clk(10), clk(10)}}},
		{"message with no reply", 0, 120, []int{10}, nil, []Span{{clk(10), clk(10)}}},
		{"silence splits two spans", 0, 240, []int{10, 100}, []int{12, 101}, []Span{{clk(10), clk(12)}, {clk(100), clk(101)}}},
		{"a new message inside the gap keeps one span", 0, 240, []int{10, 24, 38}, nil, []Span{{clk(10), clk(38)}}},
		{"activity alone opens nothing", 0, 120, nil, []int{10, 11}, nil},
		{"clamped by open", 20, 120, []int{10}, []int{25, 30}, []Span{{clk(20), clk(30)}}},
		{"clamped by close", 0, 20, []int{10}, []int{15, 30}, []Span{{clk(10), clk(20)}}},
		{"a message outside the session is dropped", 20, 40, []int{5, 90}, nil, nil},
		{"unsorted input", 0, 120, []int{30, 10}, []int{35, 12}, []Span{{clk(10), clk(12)}, {clk(30), clk(35)}}},
		{"empty human list", 0, 120, nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Cut(clk(tc.open), clk(tc.close), ats(tc.human...), ats(tc.activity...), gap)
			if !slices.Equal(got, tc.want) {
				t.Errorf("Cut = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSpanJSONIsUTCPairs(t *testing.T) {
	got := SpansJSON([]Span{{clk(10), clk(12)}})
	if want := `[["2026-12-09T09:10:00Z","2026-12-09T09:12:00Z"]]`; got != want {
		t.Errorf("SpansJSON = %s, want %s", got, want)
	}
	if got := TimesJSON(ats(10, 11)); got != `["2026-12-09T09:10:00Z","2026-12-09T09:11:00Z"]` {
		t.Errorf("TimesJSON = %s", got)
	}
	if SpansJSON(nil) != "[]" || TimesJSON(nil) != "[]" {
		t.Error("empty lists encode as []")
	}
}
