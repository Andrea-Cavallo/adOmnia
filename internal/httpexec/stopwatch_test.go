package httpexec

import (
	"testing"
	"time"
)

func TestStopwatchMeasuresSubMillisecond(t *testing.T) {
	var seen bool
	for range 50 {
		s := startStopwatch()
		for end := time.Now().Add(150 * time.Microsecond); time.Now().Before(end); {
		}
		if d := s.elapsed(); d > 0 && d < 500*time.Microsecond && d%(500*time.Microsecond) != 0 {
			seen = true
			break
		}
	}
	if !seen {
		t.Fatal("stopwatch never reported a sub-0.5ms duration: still quantized to the timer tick")
	}
}
