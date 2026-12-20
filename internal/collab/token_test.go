package collab

import (
	"errors"
	"testing"
)

func TestRandomTokenRandFailure(t *testing.T) {
	previous := randRead
	randRead = func([]byte) (int, error) { return 0, errors.New("entropy exhausted") }
	t.Cleanup(func() { randRead = previous })

	if _, err := randomToken(8); err == nil {
		t.Fatal("randomToken succeeded with a failing reader")
	}
}

func TestCreateInviteRandFailure(t *testing.T) {
	host := NewManager(nil)
	if _, err := host.Host("127.0.0.1", 0, "Ada"); err != nil {
		t.Fatalf("Host() error = %v", err)
	}
	t.Cleanup(host.Stop)

	previous := randRead
	randRead = func([]byte) (int, error) { return 0, errors.New("entropy exhausted") }
	t.Cleanup(func() { randRead = previous })

	if _, err := host.CreateInvite(RoleViewer, DefaultInviteTTL); err == nil {
		t.Fatal("CreateInvite succeeded without invite entropy")
	}
}

func TestMustJSONUnserializableDoesNotPanic(t *testing.T) {
	got := mustJSON(make(chan int))
	if string(got) != `"payload non serializzabile"` {
		t.Fatalf("mustJSON fallback = %s", got)
	}
	if _, err := marshalJSON(make(chan int)); err == nil {
		t.Fatal("marshalJSON accepted an unserializable payload")
	}
}
