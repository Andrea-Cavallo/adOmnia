package broker

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeMQTT è un broker MQTT 3.1.1 minimo: CONNACK, PUBACK per QoS 1, SUBACK seguito da
// un messaggio sul topic sottoscritto, PINGRESP. Basta per esercitare i due handler.
type fakeMQTT struct {
	listener  net.Listener
	mu        sync.Mutex
	published []string // "topic=payload"
	wg        sync.WaitGroup
}

func startFakeMQTT(t *testing.T) *fakeMQTT {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	broker := &fakeMQTT{listener: listener}
	broker.wg.Add(1)
	go broker.accept()
	t.Cleanup(func() {
		_ = listener.Close() // chiude il loop di accept
		broker.wg.Wait()
	})
	return broker
}

func (b *fakeMQTT) url() string { return "tcp://" + b.listener.Addr().String() }

func (b *fakeMQTT) accept() {
	defer b.wg.Done()
	for {
		conn, err := b.listener.Accept()
		if err != nil {
			return
		}
		b.wg.Go(func() {
			defer func() { _ = conn.Close() }() // fine sessione
			b.serve(conn)
		})
	}
}

func readPacket(r *bufio.Reader) (byte, []byte, error) {
	header, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	length, multiplier := 0, 1
	for {
		digit, err := r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		length += int(digit&0x7f) * multiplier
		if digit&0x80 == 0 {
			break
		}
		multiplier *= 128
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, err
	}
	return header, body, nil
}

func publishPacket(topic, payload string) []byte {
	body := binary.BigEndian.AppendUint16(nil, uint16(len(topic)))
	body = append(body, topic...)
	body = append(body, payload...)
	return append([]byte{0x31, byte(len(body))}, body...) // PUBLISH QoS 0, retained
}

func (b *fakeMQTT) serve(conn net.Conn) {
	reader := bufio.NewReader(conn)
	for {
		header, body, err := readPacket(reader)
		if err != nil {
			return
		}
		var reply []byte
		switch header >> 4 {
		case 1: // CONNECT
			reply = []byte{0x20, 0x02, 0x00, 0x00}
		case 3: // PUBLISH
			topicLen := int(binary.BigEndian.Uint16(body))
			rest := body[2+topicLen:]
			if qos := (header >> 1) & 0x03; qos > 0 {
				reply = []byte{0x40, 0x02, rest[0], rest[1]}
				rest = rest[2:]
			}
			b.mu.Lock()
			b.published = append(b.published, string(body[2:2+topicLen])+"="+string(rest))
			b.mu.Unlock()
		case 8: // SUBSCRIBE: id, poi (topic, qos)
			topicLen := int(binary.BigEndian.Uint16(body[2:]))
			topic := string(body[4 : 4+topicLen])
			reply = append([]byte{0x90, 0x03, body[0], body[1], 0x00}, publishPacket(topic, "from-broker")...)
		case 12: // PINGREQ
			reply = []byte{0xD0, 0x00}
		case 14: // DISCONNECT
			return
		}
		if reply != nil {
			if _, err := conn.Write(reply); err != nil {
				return
			}
		}
	}
}

// waitMessages waits for count messages: a QoS 0 publish has no acknowledgement, so
// the handler can answer before the broker has read the packet.
func (b *fakeMQTT) waitMessages(count int) []string {
	deadline := time.Now().Add(5 * time.Second)
	for {
		b.mu.Lock()
		got := append([]string(nil), b.published...)
		b.mu.Unlock()
		if len(got) >= count || time.Now().After(deadline) {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestMQTTPublish(t *testing.T) {
	broker := startFakeMQTT(t)
	for _, qos := range []byte{0, 1} {
		body := mustJSON(t, MQTTPublishRequest{Config: MQTTConfig{Broker: broker.url(), ClientID: "test", Username: "u", Password: "p"}, Topic: "sensors/t", Payload: "21.5", QoS: qos})
		code, out := call(t, mqttPublishHandler, http.MethodPost, "/", body)
		if code != http.StatusOK || out["topic"] != "sensors/t" || out["qos"] != float64(qos) {
			t.Fatalf("qos %d: publish = %d %v", qos, code, out)
		}
	}
	got := broker.waitMessages(2)
	if len(got) != 2 || got[0] != "sensors/t=21.5" {
		t.Fatalf("broker received %v", got)
	}
}

func TestMQTTSubscribeCollectsMessages(t *testing.T) {
	broker := startFakeMQTT(t)
	body := mustJSON(t, MQTTSubscribeRequest{Config: MQTTConfig{Broker: broker.url()}, Topic: "sensors/#", MaxWait: 10, MaxMsgs: 1})
	code, out := call(t, mqttSubscribeHandler, http.MethodPost, "/", body)
	msgs := messages(t, out)
	if code != http.StatusOK || len(msgs) != 1 || msgs[0]["content"] != "from-broker" || msgs[0]["topic"] != "sensors/#" {
		t.Fatalf("subscribe = %d %v", code, out)
	}
	metadata, _ := msgs[0]["metadata"].(map[string]any)
	if metadata["retained"] != "true" {
		t.Fatalf("metadata = %v", metadata)
	}
}

func TestReadPacketTruncated(t *testing.T) {
	_, _, err := readPacket(bufio.NewReader(strings.NewReader("\x10\x05ab")))
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %v", err)
	}
}
