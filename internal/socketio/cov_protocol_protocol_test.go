package socketio

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestCovProtocolParseOpenPacketMalformedFrames(t *testing.T) {
	openPacket := `0{"sid":"ok"}`
	validFrame := fmt.Sprintf("%d:%s", len(openPacket), openPacket)
	tests := []struct {
		name string
		body string
		want string
	}{
		{name: "no colon", body: "0", want: ""},
		{name: "empty length", body: ":0", want: ""},
		{name: "negative length", body: "-1:0", want: ""},
		{name: "length exceeds whole body", body: "999:0{}", want: ""},
		{name: "length exceeds remaining packet", body: "5:0{}", want: ""},
		{name: "empty frame does not prevent a later open", body: "0:" + validFrame, want: `{"sid":"ok"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseOpenPacket(tt.body); got != tt.want {
				t.Fatalf("ParseOpenPacket(%q) = %q; want %q", tt.body, got, tt.want)
			}
		})
	}
}

func TestCovProtocolBinaryAttachmentLimitClamp(t *testing.T) {
	tests := []struct {
		name    string
		limit   int
		size    int
		dataLen int
		wantErr bool
	}{
		{name: "zero limit clamps and accepts", limit: 0, dataLen: 1},
		{name: "negative limit clamps and accepts", limit: -1, dataLen: 1},
		{name: "above maximum clamps and accepts", limit: MaxBinaryAttachmentBytes + 1, dataLen: 1},
		{name: "zero limit clamps and rejects at default cap", limit: 0, size: MaxBinaryAttachmentBytes, dataLen: 1, wantErr: true},
		{name: "above maximum clamps and rejects at default cap", limit: MaxBinaryAttachmentBytes + 1, size: MaxBinaryAttachmentBytes, dataLen: 1, wantErr: true},
		{name: "small limit accepts exact fit", limit: 4, size: 3, dataLen: 1},
		{name: "small limit rejects cumulative overflow", limit: 4, size: 3, dataLen: 2, wantErr: true},
		{name: "already over limit rejects empty attachment", limit: 4, size: 5, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			packet := &BinaryPacket{size: tt.size}
			err := packet.addAttachment(make([]byte, tt.dataLen), tt.limit)
			if (err != nil) != tt.wantErr {
				t.Fatalf("addAttachment error = %v; wantErr %v", err, tt.wantErr)
			}
			wantSize := tt.size
			if !tt.wantErr {
				wantSize += tt.dataLen
			}
			if packet.size != wantSize {
				t.Fatalf("attachment size = %d; want %d", packet.size, wantSize)
			}
		})
	}

	packet := &BinaryPacket{}
	original := []byte{1, 2, 3}
	if err := packet.addAttachment(original, len(original)); err != nil {
		t.Fatalf("add attachment: %v", err)
	}
	original[0] = 9
	if packet.attachments[0][0] != 1 {
		t.Fatal("attachment aliases the caller's buffer")
	}
}

func TestCovProtocolFillPlaceholdersRecursesAndPreservesInvalidMarkers(t *testing.T) {
	packet := &BinaryPacket{
		Rest:        []byte(`12["event",{"nested":[{"_placeholder":true,"num":0},{"_placeholder":true,"num":8},{"_placeholder":true,"num":-1},{"_placeholder":false,"num":0}]}]`),
		attachments: [][]byte{[]byte("abc")},
	}
	want := `12["event",{"nested":[{"_binary":"YWJj","size":3},{"_placeholder":true,"num":8},{"_placeholder":true,"num":-1},{"_placeholder":false,"num":0}]}]`
	if got := string(packet.FillPlaceholders()); got != want {
		t.Fatalf("FillPlaceholders() = %s; want %s", got, want)
	}
}

func TestCovProtocolEventPayloadEdges(t *testing.T) {
	name, args := ParseEvent([]byte(`19["event",null,true,{"x":1}]`))
	if name != "event" || len(args) != 3 || args[0] != "null" || args[1] != "true" || args[2] != `{"x":1}` {
		t.Fatalf("ParseEvent() = %q, %v", name, args)
	}
	for _, raw := range []string{"", "12", "12not-json"} {
		name, args = ParseEvent([]byte(raw))
		wantName := strings.TrimLeft(raw, "0123456789")
		if name != wantName || args != nil {
			t.Fatalf("ParseEvent(%q) = %q, %v; want %q, nil", raw, name, args, wantName)
		}
	}

	packet, err := BuildEventPacket(EmitMessage{Args: []string{"null", "true", "{bad"}}, 7)
	if err != nil {
		t.Fatalf("BuildEventPacket: %v", err)
	}
	if want := `42["message",null,true,"{bad"]`; packet != want {
		t.Fatalf("BuildEventPacket() = %q; want %q", packet, want)
	}
}

func TestCovProtocolBuildBaseURLEdgeCases(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr string
	}{
		{name: "trims whitespace", raw: "  ws://localhost:3001/base  ", want: "http://localhost:3001/base"},
		{name: "https remains https", raw: "https://example.com/base", want: "https://example.com/base"},
		{name: "numeric host with port", raw: "http://3001:80", wantErr: "enter a host"},
		{name: "numeric bare host with path", raw: "3001/socket.io?x=1", wantErr: "enter a host"},
		{name: "malformed URL", raw: "http://[::1", wantErr: "invalid URL"},
		{name: "missing host with query", raw: "http://?x=1", wantErr: "missing host"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := BuildBaseURL(tt.raw)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("BuildBaseURL(%q) error = %v; want text %q", tt.raw, err, tt.wantErr)
				}
				return
			}
			if err != nil || got.String() != tt.want {
				t.Fatalf("BuildBaseURL(%q) = %v, %v; want %q", tt.raw, got, err, tt.want)
			}
		})
	}
}

func TestCovProtocolURLClassificationHelpers(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{raw: "", want: false},
		{raw: "{{HOST}}", want: false},
		{raw: "//localhost:3001", want: false},
		{raw: "http://3001", want: false},
		{raw: "3001/path", want: true},
		{raw: "3001?transport=polling", want: true},
		{raw: "3001#fragment", want: true},
		{raw: "/path", want: false},
		{raw: "localhost", want: false},
		{raw: "123abc", want: false},
	}
	for _, tt := range tests {
		if got := isBarePortLikeURL(tt.raw); got != tt.want {
			t.Errorf("isBarePortLikeURL(%q) = %v; want %v", tt.raw, got, tt.want)
		}
	}
	for host, want := range map[string]bool{"": false, "123": true, "12a": false} {
		if got := isNumericHostname(host); got != want {
			t.Errorf("isNumericHostname(%q) = %v; want %v", host, got, want)
		}
	}
}

func TestCovProtocolBuildPollingAndWebSocketURLsPreserveBase(t *testing.T) {
	base, err := url.Parse("wss://example.com/root///?keep=one")
	if err != nil {
		t.Fatal(err)
	}
	original := base.String()
	polling := BuildPollingURL(base, "/socket.io/")
	if polling.Scheme != "https" || polling.Path != "/root/socket.io/" || polling.RawQuery != "keep=one" {
		t.Fatalf("BuildPollingURL() = %s", polling.String())
	}
	websocketURL := BuildWebSocketURL(base, WebSocketURLParams{Path: "/socket.io/", EIOVersion: "3", SID: "a b"})
	if websocketURL.Scheme != "wss" || websocketURL.Path != "/root/socket.io/" || websocketURL.RawQuery != "EIO=3&sid=a+b&transport=websocket" {
		t.Fatalf("BuildWebSocketURL() = %s", websocketURL.String())
	}
	if base.String() != original {
		t.Fatalf("base URL mutated: got %s; want %s", base.String(), original)
	}
}

func TestCovProtocolDisplayURLQueryEdges(t *testing.T) {
	for _, tt := range []struct {
		raw  string
		want string
	}{
		{raw: "", want: ""},
		{raw: "a=hello+world&b=%2F&flag", want: "a=hello world&b=/&flag"},
		{raw: "bad%ZZ=value&key=bad%ZZ", want: "bad%ZZ=value&key=bad%ZZ"},
		{raw: "a=b=c", want: "a=b=c"},
	} {
		if got := decodeQueryForDisplay(tt.raw); got != tt.want {
			t.Errorf("decodeQueryForDisplay(%q) = %q; want %q", tt.raw, got, tt.want)
		}
	}

	u := &url.URL{Scheme: "wss", Host: "example.com", Path: "/socket.io/", RawQuery: "q=hello+world&flag&bad%ZZ=value"}
	originalQuery := u.RawQuery
	if got, want := DisplayURL(u), "https://example.com/socket.io/?q=hello world&flag&bad%ZZ=value"; got != want {
		t.Fatalf("DisplayURL() = %q; want %q", got, want)
	}
	if u.RawQuery != originalQuery {
		t.Fatal("DisplayURL mutated the source query")
	}
	if got := DisplayURL(&url.URL{Scheme: "ws", Host: "example.com", Path: "/socket.io/"}); got != "http://example.com/socket.io/" {
		t.Fatalf("DisplayURL without query = %q", got)
	}
}
