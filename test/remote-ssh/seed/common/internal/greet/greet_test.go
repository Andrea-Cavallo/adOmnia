package greet

import "testing"

func TestHello(t *testing.T) {
	if got := Hello("dev"); got != "hello dev from "+Target {
		t.Fatalf("Hello = %q", got)
	}
}
