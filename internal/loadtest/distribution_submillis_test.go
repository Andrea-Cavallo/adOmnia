package loadtest

import "testing"

func TestDistributionSplitsSubMillisecondLatencies(t *testing.T) {
	h := newHist()
	for _, us := range []int64{40, 60, 90, 120, 180, 250} {
		_ = h.RecordValue(us)
	}
	bins := distribution(h, 0.25)
	if len(bins) < 5 {
		t.Fatalf("got %d bins for 40–250 µs, want the sub-millisecond range split", len(bins))
	}
	if bins[0].ToMs >= 1 {
		t.Fatalf("first bin ends at %v ms, want below 1 ms", bins[0].ToMs)
	}
}
