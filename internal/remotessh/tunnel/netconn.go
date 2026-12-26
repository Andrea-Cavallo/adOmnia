package tunnel

import (
	"net"
	"time"
)

var _ net.Conn = (*Stream)(nil)

// address is the target as it was asked: the server does not report the one it resolved.
type address string

func (address) Network() string  { return "tcp" }
func (a address) String() string { return string(a) }

func (s *Stream) LocalAddr() net.Addr  { return address("ssh") }
func (s *Stream) RemoteAddr() net.Addr { return s.remote }

// limit is a deadline; its fields are guarded by Stream.mu.
type limit struct {
	timer  *time.Timer
	passed bool
}

func (s *Stream) SetDeadline(t time.Time) error {
	s.setLimit(&s.readLimit, t)
	s.setLimit(&s.writeLimit, t)
	return nil
}

func (s *Stream) SetReadDeadline(t time.Time) error {
	s.setLimit(&s.readLimit, t)
	return nil
}

func (s *Stream) SetWriteDeadline(t time.Time) error {
	s.setLimit(&s.writeLimit, t)
	return nil
}

func (s *Stream) setLimit(l *limit, t time.Time) {
	s.mu.Lock()
	defer s.cond.Broadcast()
	defer s.mu.Unlock()
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	wait := time.Until(t)
	l.passed = !t.IsZero() && wait <= 0
	if t.IsZero() || l.passed || s.err != nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(wait, func() {
		s.mu.Lock()
		if l.timer == timer { // else replaced while it was firing
			l.passed = true
		}
		s.mu.Unlock()
		s.cond.Broadcast()
	})
	l.timer = timer
}
