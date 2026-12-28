package socketio

import "testing"

func TestTargetURLPattern(t *testing.T) {
	for _, ok := range []string{"ws://localhost:3000/socket.io/?EIO=4&transport=websocket", "https://api.example.com/socket.io/?EIO=4", "wss://h"} {
		if !targetURLPattern.MatchString(ok) {
			t.Errorf("%s rejected", ok)
		}
	}
	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", "ws://", "ws://host/a b", "ws://host/#frag", "gopher://host"} {
		if targetURLPattern.MatchString(bad) {
			t.Errorf("%s accepted", bad)
		}
	}
}
