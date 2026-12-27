package socketio

import (
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestParseNamespace(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		data     string
		wantNS   string
		wantRest string
	}{
		{"empty payload defaults to root", "", "/", ""},
		{"no namespace keeps the whole payload", `["event"]`, "/", `["event"]`},
		{"namespace with comma splits the rest", `/admin,["event"]`, "/admin", `["event"]`},
		{"namespace without comma consumes the payload", "/admin", "/admin", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ns, rest := ParseNamespace([]byte(tt.data))
			if ns != tt.wantNS || string(rest) != tt.wantRest {
				t.Fatalf("ParseNamespace(%q) = %q, %q; want %q, %q", tt.data, ns, rest, tt.wantNS, tt.wantRest)
			}
		})
	}
}

func TestParseEvent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		data     string
		wantName string
		wantArgs []string
	}{
		{"event with args", `["message","hello",42]`, "message", []string{`"hello"`, `42`}},
		{"ack id prefix is skipped", `7["message","hello"]`, "message", []string{`"hello"`}},
		{"event without args", `["ping"]`, "ping", []string{}},
		{"empty array returns the raw payload", `[]`, `[]`, nil},
		{"non array payload becomes the name", `"hello"`, `"hello"`, nil},
		{"non string first element stays raw", `[42,"x"]`, `42`, []string{`"x"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			name, args := ParseEvent([]byte(tt.data))
			if name != tt.wantName || !reflect.DeepEqual(args, tt.wantArgs) {
				t.Fatalf("ParseEvent(%q) = %q, %v; want %q, %v", tt.data, name, args, tt.wantName, tt.wantArgs)
			}
		})
	}
}

func TestParseAck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		data     string
		wantID   int
		wantArgs []string
	}{
		{"ack with args", `3["ok",1]`, 3, []string{`"ok"`, `1`}},
		{"ack without args", `12[]`, 12, []string{}},
		{"ack id with invalid json keeps the id", `5oops`, 5, nil},
		{"no ack id", `["ok"]`, 0, []string{`"ok"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			id, args := ParseAck([]byte(tt.data))
			if id != tt.wantID || !reflect.DeepEqual(args, tt.wantArgs) {
				t.Fatalf("ParseAck(%q) = %d, %v; want %d, %v", tt.data, id, args, tt.wantID, tt.wantArgs)
			}
		})
	}
}

func TestParseBinaryHeader(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		data         string
		wantOK       bool
		wantAck      bool
		wantNS       string
		wantExpected int
		wantRest     string
	}{
		{name: "binary event header", data: `52-["file"]`, wantOK: true, wantNS: "/", wantExpected: 2, wantRest: `["file"]`},
		{name: "binary ack header keeps the ack id in the rest", data: `61-7[{"_placeholder":true,"num":0}]`, wantOK: true, wantAck: true, wantNS: "/", wantExpected: 1, wantRest: `7[{"_placeholder":true,"num":0}]`},
		{name: "named namespace", data: `52-/admin,["file"]`, wantOK: true, wantNS: "/admin", wantExpected: 2, wantRest: `["file"]`},
		{name: "zero attachments", data: `50-["empty"]`, wantOK: true, wantNS: "/", wantExpected: 0, wantRest: `["empty"]`},
		{name: "too short", data: `5`, wantOK: false},
		{name: "dash before the count", data: `5-["file"]`, wantOK: false},
		{name: "missing dash", data: `52`, wantOK: false},
		{name: "non numeric count", data: `5x-["file"]`, wantOK: false},
		{name: "count over the cap", data: `5101-["file"]`, wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			packet, ok := ParseBinaryHeader([]byte(tt.data))
			if ok != tt.wantOK {
				t.Fatalf("ParseBinaryHeader(%q) ok = %v; want %v", tt.data, ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if packet.Ack != tt.wantAck || packet.Namespace != tt.wantNS || packet.Expected != tt.wantExpected || string(packet.Rest) != tt.wantRest {
				t.Fatalf("ParseBinaryHeader(%q) = %+v; want ack=%v ns=%q expected=%d rest=%q",
					tt.data, packet, tt.wantAck, tt.wantNS, tt.wantExpected, tt.wantRest)
			}
		})
	}
}

// Adapted from the upstream TestSocketIOReceivesBinaryEvents, driven at the parsing level instead
// of through a live manager.
func TestBinaryPacketReassemblesEventAttachments(t *testing.T) {
	t.Parallel()
	packet, ok := ParseBinaryHeader([]byte(`52-["file",{"name":"a.bin","data":{"_placeholder":true,"num":0}},{"_placeholder":true,"num":1}]`))
	if !ok {
		t.Fatal("expected a valid binary header")
	}
	if packet.Ack || packet.Namespace != "/" || packet.Expected != 2 {
		t.Fatalf("unexpected header: %+v", packet)
	}
	if packet.Complete() {
		t.Fatal("no attachments yet, the packet must not be complete")
	}
	if err := packet.AddAttachment([]byte("\x01\x02\x03")); err != nil {
		t.Fatalf("add first attachment: %v", err)
	}
	if packet.Complete() {
		t.Fatal("one of two attachments, the packet must not be complete")
	}
	if err := packet.AddAttachment([]byte("hi")); err != nil {
		t.Fatalf("add second attachment: %v", err)
	}
	if !packet.Complete() {
		t.Fatal("both attachments arrived, the packet must be complete")
	}

	name, args := ParseEvent(packet.FillPlaceholders())
	if name != "file" || len(args) != 2 {
		t.Fatalf("expected the file event with two args, got %q %v", name, args)
	}
	if args[0] != `{"data":{"_binary":"AQID","size":3},"name":"a.bin"}` || args[1] != `{"_binary":"aGk=","size":2}` {
		t.Fatalf("unexpected args %v", args)
	}
}

func TestBinaryPacketWithoutAttachmentsCompletesImmediately(t *testing.T) {
	t.Parallel()
	packet, ok := ParseBinaryHeader([]byte(`50-["empty"]`))
	if !ok {
		t.Fatal("expected a valid binary header")
	}
	if !packet.Complete() {
		t.Fatal("a header declaring zero attachments is complete on arrival")
	}
	name, args := ParseEvent(packet.FillPlaceholders())
	if name != "empty" || len(args) != 0 {
		t.Fatalf("expected the empty event, got %q %v", name, args)
	}
}

// Adapted from the upstream TestSocketIOReceivesABinaryAck.
func TestBinaryPacketReassemblesAckAttachments(t *testing.T) {
	t.Parallel()
	packet, ok := ParseBinaryHeader([]byte(`61-7[{"_placeholder":true,"num":0}]`))
	if !ok {
		t.Fatal("expected a valid binary header")
	}
	if !packet.Ack || packet.Expected != 1 {
		t.Fatalf("unexpected header: %+v", packet)
	}
	if err := packet.AddAttachment([]byte("ok")); err != nil {
		t.Fatalf("add attachment: %v", err)
	}
	ackID, args := ParseAck(packet.FillPlaceholders())
	if ackID != 7 {
		t.Fatalf("expected ack id 7, got %d", ackID)
	}
	if len(args) != 1 || args[0] != `{"_binary":"b2s=","size":2}` {
		t.Fatalf("unexpected ack args %v", args)
	}
}

func TestBinaryPacketAttachmentSizeCap(t *testing.T) {
	t.Parallel()
	packet, ok := ParseBinaryHeader([]byte(`52-[{"_placeholder":true,"num":0},{"_placeholder":true,"num":1}]`))
	if !ok {
		t.Fatal("expected a valid binary header")
	}
	if err := packet.AddAttachment(make([]byte, MaxBinaryAttachmentBytes)); err != nil {
		t.Fatalf("an attachment exactly at the cap must be accepted: %v", err)
	}
	if err := packet.AddAttachment([]byte{1}); err == nil {
		t.Fatal("one byte over the cap must be rejected")
	}
}

func TestFillPlaceholdersLeavesInvalidJSONUntouched(t *testing.T) {
	t.Parallel()
	packet := &BinaryPacket{Rest: []byte(`7not-json`), attachments: [][]byte{[]byte("x")}}
	if got := packet.FillPlaceholders(); string(got) != string(packet.Rest) {
		t.Fatalf("expected the payload back unchanged, got %q", got)
	}
}

func TestParseOpenPacket(t *testing.T) {
	t.Parallel()
	openJSON := `{"sid":"poll-sid","pingInterval":25000,"pingTimeout":5000}`
	openPacket := "0" + openJSON
	tests := []struct {
		name string
		body string
		want string
	}{
		{"single open packet", fmt.Sprintf("%d:%s", len(openPacket), openPacket), openJSON},
		{"open packet after a message packet", "2:40" + fmt.Sprintf("%d:%s", len(openPacket), openPacket), openJSON},
		{"no length prefix", openPacket, ""},
		{"non numeric length", "x:" + openPacket, ""},
		{"length beyond the body", fmt.Sprintf("%d:%s", len(openPacket)+10, openPacket), ""},
		{"no open packet", "2:40", ""},
		{"empty body", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ParseOpenPacket(tt.body); got != tt.want {
				t.Fatalf("ParseOpenPacket(%q) = %q; want %q", tt.body, got, tt.want)
			}
		})
	}
}

func TestParseOpenData(t *testing.T) {
	t.Parallel()
	open, err := ParseOpenData([]byte(`{"sid":"abc","pingInterval":25000,"pingTimeout":5000}`))
	if err != nil {
		t.Fatalf("parse open data: %v", err)
	}
	if open.SID != "abc" || open.PingInterval != 25000 || open.PingTimeout != 5000 {
		t.Fatalf("unexpected open data: %+v", open)
	}
	if _, err := ParseOpenData([]byte(`nope`)); err == nil {
		t.Fatal("expected an error for invalid JSON")
	}
}

func TestParseConnectError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data string
		want string
	}{
		{"message object", `{"message":"not authorized"}`, "not authorized"},
		{"plain string", `"not authorized"`, "not authorized"},
		{"raw payload", `oops`, "oops"},
		{"empty payload", "", "unknown error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ParseConnectError([]byte(tt.data)); got != tt.want {
				t.Fatalf("ParseConnectError(%q) = %q; want %q", tt.data, got, tt.want)
			}
		})
	}
}

func TestBuildConnectPacket(t *testing.T) {
	t.Parallel()
	tests := []struct {
		namespace string
		want      string
	}{
		{"/", "40"},
		{"/admin", "40/admin,"},
	}
	for _, tt := range tests {
		if got := BuildConnectPacket(tt.namespace); got != tt.want {
			t.Fatalf("BuildConnectPacket(%q) = %q; want %q", tt.namespace, got, tt.want)
		}
	}
}

func TestBuildEventPacket(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		msg   EmitMessage
		ackID int
		want  string
	}{
		{"defaults", EmitMessage{}, 0, `42["message"]`},
		{"event with json args", EmitMessage{EventName: "chat", Args: []string{`"hello"`, `{"a":1}`}}, 0, `42["chat","hello",{"a":1}]`},
		{"non json arg travels as a string", EmitMessage{EventName: "chat", Args: []string{`hello`}}, 0, `42["chat","hello"]`},
		{"named namespace", EmitMessage{Namespace: "/admin", EventName: "chat"}, 0, `42/admin,["chat"]`},
		{"with ack id", EmitMessage{EventName: "greet", Ack: true}, 3, `423["greet"]`},
		{"named namespace with ack id", EmitMessage{Namespace: "/admin", EventName: "greet", Ack: true}, 3, `42/admin,3["greet"]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := BuildEventPacket(tt.msg, tt.ackID)
			if err != nil {
				t.Fatalf("BuildEventPacket: %v", err)
			}
			if got != tt.want {
				t.Fatalf("BuildEventPacket(%+v, %d) = %q; want %q", tt.msg, tt.ackID, got, tt.want)
			}
		})
	}
}

func TestBuildBaseURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr string
	}{
		{"ws scheme becomes http", "ws://localhost:3001/socket.io", "http://localhost:3001/socket.io", ""},
		{"wss scheme becomes https", "wss://example.com/socket.io", "https://example.com/socket.io", ""},
		{"missing scheme defaults to http", "localhost:3001", "http://localhost:3001", ""},
		{"other scheme is replaced with http", "ftp://example.com/x", "http://example.com/x", ""},
		{"empty url", "", "", "empty URL"},
		{"bare port", "3001", "", "invalid URL"},
		{"numeric host", "http://3001", "", "invalid URL"},
		{"missing host", "http://", "", "invalid URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, err := BuildBaseURL(tt.raw)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("BuildBaseURL(%q) error = %v; want one containing %q", tt.raw, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("BuildBaseURL(%q): %v", tt.raw, err)
			}
			if u.String() != tt.want {
				t.Fatalf("BuildBaseURL(%q) = %q; want %q", tt.raw, u.String(), tt.want)
			}
		})
	}
}

func TestBuildWebSocketURL(t *testing.T) {
	t.Parallel()
	base, err := url.Parse("http://example.com:3000/base")
	if err != nil {
		t.Fatal(err)
	}
	u := BuildWebSocketURL(base, WebSocketURLParams{Path: "/socket.io", EIOVersion: "4"})
	if want := "ws://example.com:3000/base/socket.io/?EIO=4&transport=websocket"; u.String() != want {
		t.Fatalf("BuildWebSocketURL = %q; want %q", u.String(), want)
	}
	withSID := BuildWebSocketURL(base, WebSocketURLParams{Path: "/socket.io", EIOVersion: "3", SID: "abc"})
	if want := "ws://example.com:3000/base/socket.io/?EIO=3&sid=abc&transport=websocket"; withSID.String() != want {
		t.Fatalf("BuildWebSocketURL with sid = %q; want %q", withSID.String(), want)
	}
	secure, err := url.Parse("https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got := BuildWebSocketURL(secure, WebSocketURLParams{Path: "/socket.io", EIOVersion: "4"}); got.Scheme != "wss" {
		t.Fatalf("expected the https base to map to wss, got %q", got.Scheme)
	}
}

func TestBuildPollingURL(t *testing.T) {
	t.Parallel()
	base, err := url.Parse("http://example.com:3000/base")
	if err != nil {
		t.Fatal(err)
	}
	if got := BuildPollingURL(base, "/socket.io"); got.String() != "http://example.com:3000/base/socket.io/" {
		t.Fatalf("BuildPollingURL = %q", got.String())
	}
	wsBase, err := url.Parse("ws://example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got := BuildPollingURL(wsBase, "/socket.io"); got.Scheme != "http" {
		t.Fatalf("expected the ws base to map to http, got %q", got.Scheme)
	}
}

// Adapted from the upstream TestSocketIODisplayURLHumanizesSchemeAndQuery.
func TestDisplayURLHumanizesSchemeAndQuery(t *testing.T) {
	t.Parallel()
	u, err := url.Parse("ws://localhost:3001/socket.io/?EIO=4&transport=websocket&%D0%B0=")
	if err != nil {
		t.Fatal(err)
	}
	got := DisplayURL(u)
	want := "http://localhost:3001/socket.io/?EIO=4&transport=websocket&а="
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
	if got := DisplayURL(nil); got != "" {
		t.Fatalf("expected an empty display URL for nil, got %q", got)
	}
}

func TestCookieURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"ws becomes http", "ws://example.com/socket.io/?EIO=4", "http://example.com/socket.io/?EIO=4"},
		{"wss becomes https", "wss://example.com/", "https://example.com/"},
		{"http stays", "http://example.com/", "http://example.com/"},
		{"https stays", "https://example.com/", "https://example.com/"},
		{"other scheme returns nil", "ftp://example.com/", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, err := url.Parse(tt.raw)
			if err != nil {
				t.Fatal(err)
			}
			got := CookieURL(u)
			if tt.want == "" {
				if got != nil {
					t.Fatalf("expected nil, got %q", got.String())
				}
				return
			}
			if got == nil || got.String() != tt.want {
				t.Fatalf("CookieURL(%q) = %v; want %q", tt.raw, got, tt.want)
			}
		})
	}
	if got := CookieURL(nil); got != nil {
		t.Fatalf("expected nil for a nil URL, got %q", got.String())
	}
}

func TestHeadersToList(t *testing.T) {
	t.Parallel()
	h := http.Header{}
	h.Add("X-Multi", "a")
	h.Add("X-Multi", "b")
	h.Set("X-Single", "c")

	got := HeadersToList(h)
	if len(got) != 3 {
		t.Fatalf("expected 3 entries, got %d (%v)", len(got), got)
	}
	seen := make(map[string]int)
	for _, entry := range got {
		seen[entry["key"]+"="+entry["value"]]++
	}
	for _, want := range []string{"X-Multi=a", "X-Multi=b", "X-Single=c"} {
		if seen[want] != 1 {
			t.Fatalf("expected one %q entry, got %v", want, got)
		}
	}
}
