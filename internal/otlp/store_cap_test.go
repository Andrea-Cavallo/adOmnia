package otlp

import (
	"fmt"
	"testing"
)

// A single trace ID must not bypass the span cap: its spans are truncated to the
// newest ones instead of growing the store without bound (security audit F-765782aeee).
func TestStoreTruncatesASingleOversizedTrace(t *testing.T) {
	s := NewStore(100)
	spans := make([]Span, 0, 500)
	for i := 0; i < 500; i++ {
		spans = append(spans, Span{TraceID: "one-trace", SpanID: fmt.Sprintf("span-%d", i)})
	}
	s.Add(spans)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.total > 100 {
		t.Fatalf("store total grew past the cap: %d", s.total)
	}
	if len(s.traces["one-trace"]) != 100 {
		t.Fatalf("expected the newest 100 spans kept, got %d", len(s.traces["one-trace"]))
	}
	if s.traces["one-trace"][0].SpanID != "span-400" {
		t.Fatalf("expected the oldest spans dropped, first kept is %q", s.traces["one-trace"][0].SpanID)
	}
}

// Several traces still evict the oldest first, as before.
func TestStoreEvictsOldestTraceFirst(t *testing.T) {
	s := NewStore(10)
	for i := 0; i < 6; i++ {
		s.Add([]Span{{TraceID: fmt.Sprintf("trace-%d", i), SpanID: "s"}})
		s.Add([]Span{{TraceID: fmt.Sprintf("trace-%d", i), SpanID: "s2"}})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.total > 10 {
		t.Fatalf("store total grew past the cap: %d", s.total)
	}
	if _, ok := s.traces["trace-0"]; ok {
		t.Fatal("oldest trace was not evicted")
	}
}
