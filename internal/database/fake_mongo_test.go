package database

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// fakeMongo is a minimal mongod speaking the wire protocol (OP_MSG, plus OP_QUERY
// for a legacy handshake) on 127.0.0.1: enough for the driver to connect and run
// the commands the Database Explorer sends, without a real server.
type fakeMongo struct {
	ln    net.Listener
	mu    sync.Mutex
	calls []bson.D
	fails map[string]string // command name -> errmsg
	// replies overrides the reply of a command (name lowercase).
	replies map[string]bson.D
	wg      sync.WaitGroup
}

const (
	opReply = 1
	opQuery = 2004
	opMsg   = 2013
)

func startFakeMongo(t *testing.T) *fakeMongo {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeMongo{ln: ln, fails: map[string]string{}, replies: map[string]bson.D{}}
	f.wg.Add(1)
	go f.accept()
	t.Cleanup(func() {
		_ = f.ln.Close() // stops accept
		f.wg.Wait()
	})
	return f
}

func (f *fakeMongo) uri() string {
	return "mongodb://" + f.ln.Addr().String() + "/?directConnection=true&serverSelectionTimeoutMS=3000"
}

func (f *fakeMongo) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeMongo) fail(command, message string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fails[strings.ToLower(command)] = message
}

func (f *fakeMongo) reply(command string, doc bson.D) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[strings.ToLower(command)] = doc
}

// lastCall returns the last command whose name is command.
func (f *fakeMongo) lastCall(t *testing.T, command string) bson.D {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, v := range slices.Backward(f.calls) {
		if strings.EqualFold(v[0].Key, command) {
			return v
		}
	}
	t.Fatalf("command %s never received", command)
	return nil
}

func (f *fakeMongo) accept() {
	defer f.wg.Done()
	var conns sync.WaitGroup
	var open []net.Conn
	var openMu sync.Mutex
	defer func() {
		openMu.Lock()
		for _, c := range open {
			_ = c.Close() // shutting the fake down
		}
		openMu.Unlock()
		conns.Wait()
	}()
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		openMu.Lock()
		open = append(open, conn)
		openMu.Unlock()
		conns.Go(func() {
			f.serve(conn)
		})
	}
}

func (f *fakeMongo) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }() // the peer went away
	for {
		header := make([]byte, 16)
		if _, err := io.ReadFull(conn, header); err != nil {
			return
		}
		length := int(binary.LittleEndian.Uint32(header[0:4]))
		requestID := binary.LittleEndian.Uint32(header[4:8])
		opCode := binary.LittleEndian.Uint32(header[12:16])
		body := make([]byte, length-16)
		if _, err := io.ReadFull(conn, body); err != nil {
			return
		}
		var cmd bson.D
		var err error
		switch opCode {
		case opMsg:
			cmd, err = parseOpMsg(body)
		case opQuery:
			cmd, err = parseOpQuery(body)
		default:
			return
		}
		if err != nil || len(cmd) == 0 {
			return
		}
		reply, marshalErr := bson.Marshal(f.handle(cmd))
		if marshalErr != nil {
			return
		}
		var out []byte
		if opCode == opQuery {
			out = opReplyFrame(requestID, reply)
		} else {
			out = opMsgFrame(requestID, reply)
		}
		if _, err := conn.Write(out); err != nil {
			return
		}
	}
}

func parseOpMsg(body []byte) (bson.D, error) {
	r := bytes.NewReader(body[4:]) // skip flagBits
	var cmd bson.D
	for r.Len() > 0 {
		kind, _ := r.ReadByte()
		switch kind {
		case 0:
			doc, err := readDocument(r)
			if err != nil {
				return nil, err
			}
			if err := bson.Unmarshal(doc, &cmd); err != nil {
				return nil, err
			}
		case 1:
			var size int32
			if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
				return nil, err
			}
			section := make([]byte, size-4)
			if _, err := io.ReadFull(r, section); err != nil {
				return nil, err
			}
			id, rest, _ := bytes.Cut(section, []byte{0})
			var docs bson.A
			sr := bytes.NewReader(rest)
			for sr.Len() > 0 {
				doc, err := readDocument(sr)
				if err != nil {
					return nil, err
				}
				docs = append(docs, bson.Raw(doc))
			}
			cmd = append(cmd, bson.E{Key: string(id), Value: docs})
		default:
			return nil, errors.New("unknown OP_MSG section")
		}
	}
	return cmd, nil
}

func parseOpQuery(body []byte) (bson.D, error) {
	r := bytes.NewReader(body[4:]) // skip flags
	if _, err := readCString(r); err != nil {
		return nil, err
	}
	if _, err := r.Seek(8, io.SeekCurrent); err != nil { // numberToSkip, numberToReturn
		return nil, err
	}
	doc, err := readDocument(r)
	if err != nil {
		return nil, err
	}
	var cmd bson.D
	return cmd, bson.Unmarshal(doc, &cmd)
}

func readCString(r *bytes.Reader) (string, error) {
	var sb strings.Builder
	for {
		b, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		if b == 0 {
			return sb.String(), nil
		}
		sb.WriteByte(b)
	}
}

func readDocument(r *bytes.Reader) ([]byte, error) {
	var size int32
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		return nil, err
	}
	doc := make([]byte, size)
	binary.LittleEndian.PutUint32(doc, uint32(size))
	if _, err := io.ReadFull(r, doc[4:]); err != nil {
		return nil, err
	}
	return doc, nil
}

func opMsgFrame(responseTo uint32, doc []byte) []byte {
	out := make([]byte, 16+4+1, 16+4+1+len(doc))
	out[20] = 0 // section kind 0
	out = append(out, doc...)
	putHeader(out, responseTo, opMsg)
	return out
}

func opReplyFrame(responseTo uint32, doc []byte) []byte {
	out := make([]byte, 16+20, 16+20+len(doc))
	binary.LittleEndian.PutUint32(out[32:36], 1) // numberReturned
	out = append(out, doc...)
	putHeader(out, responseTo, opReply)
	return out
}

func putHeader(out []byte, responseTo uint32, opCode uint32) {
	binary.LittleEndian.PutUint32(out[0:4], uint32(len(out)))
	binary.LittleEndian.PutUint32(out[4:8], responseTo+1000)
	binary.LittleEndian.PutUint32(out[8:12], responseTo)
	binary.LittleEndian.PutUint32(out[12:16], opCode)
}

func (f *fakeMongo) handle(cmd bson.D) bson.D {
	name := strings.ToLower(cmd[0].Key)
	f.mu.Lock()
	f.calls = append(f.calls, cmd)
	failure, failed := f.fails[name]
	override, overridden := f.replies[name]
	f.mu.Unlock()
	if failed {
		return bson.D{{Key: "ok", Value: 0.0}, {Key: "errmsg", Value: failure}, {Key: "code", Value: int32(2)}, {Key: "codeName", Value: "BadValue"}}
	}
	if overridden {
		return append(override, bson.E{Key: "ok", Value: 1.0})
	}
	ns := func() string {
		db, _ := lookup(cmd, "$db").(string)
		coll, _ := cmd[0].Value.(string)
		return db + "." + coll
	}
	switch name {
	case "hello", "ismaster":
		return bson.D{
			{Key: "ismaster", Value: true}, {Key: "isWritablePrimary", Value: true}, {Key: "helloOk", Value: true},
			{Key: "maxBsonObjectSize", Value: int32(16 * 1024 * 1024)}, {Key: "maxMessageSizeBytes", Value: int32(48000000)},
			{Key: "maxWriteBatchSize", Value: int32(100000)}, {Key: "localTime", Value: time.Now()},
			{Key: "minWireVersion", Value: int32(0)}, {Key: "maxWireVersion", Value: int32(21)},
			{Key: "connectionId", Value: int32(1)}, {Key: "ok", Value: 1.0},
		}
	case "find":
		return cursorReply(ns(), bson.A{
			bson.D{{Key: "_id", Value: int32(1)}, {Key: "name", Value: "Ada"}, {Key: "joined", Value: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)}},
			bson.D{{Key: "_id", Value: int32(2)}, {Key: "name", Value: "Linus"}, {Key: "tags", Value: bson.A{"a", "b"}}},
		})
	case "aggregate":
		if strings.Contains(stringOf(lookup(cmd, "pipeline")), "$group") {
			return cursorReply(ns(), bson.A{bson.D{{Key: "_id", Value: int32(1)}, {Key: "n", Value: int32(3)}}})
		}
		return cursorReply(ns(), bson.A{bson.D{{Key: "_id", Value: "it"}, {Key: "total", Value: int32(7)}}})
	case "count":
		return bson.D{{Key: "n", Value: int32(5)}, {Key: "ok", Value: 1.0}}
	case "insert":
		docs, _ := lookup(cmd, "documents").(bson.A)
		return bson.D{{Key: "n", Value: int32(len(docs))}, {Key: "ok", Value: 1.0}}
	case "update":
		return bson.D{{Key: "n", Value: int32(1)}, {Key: "nModified", Value: int32(1)}, {Key: "ok", Value: 1.0}}
	case "delete":
		return bson.D{{Key: "n", Value: int32(2)}, {Key: "ok", Value: 1.0}}
	case "listcollections":
		return cursorReply(ns(), bson.A{
			bson.D{{Key: "name", Value: "orders"}, {Key: "type", Value: "collection"}, {Key: "options", Value: bson.D{{Key: "capped", Value: true}}}},
			bson.D{{Key: "name", Value: "recent"}, {Key: "type", Value: "view"}, {Key: "options", Value: bson.D{}}},
		})
	case "listdatabases":
		return bson.D{{Key: "databases", Value: bson.A{bson.D{{Key: "name", Value: "admin"}}, bson.D{{Key: "name", Value: "shop"}}}}, {Key: "ok", Value: 1.0}}
	case "buildinfo":
		return bson.D{{Key: "version", Value: "7.0.0"}, {Key: "ok", Value: 1.0}}
	}
	return bson.D{{Key: "ok", Value: 1.0}}
}

func cursorReply(ns string, batch bson.A) bson.D {
	return bson.D{
		{Key: "cursor", Value: bson.D{{Key: "id", Value: int64(0)}, {Key: "ns", Value: ns}, {Key: "firstBatch", Value: batch}}},
		{Key: "ok", Value: 1.0},
	}
}

func lookup(doc bson.D, key string) any {
	for _, e := range doc {
		if e.Key == key {
			return e.Value
		}
	}
	return nil
}

func stringOf(v any) string {
	out, err := bson.MarshalExtJSON(bson.D{{Key: "v", Value: v}}, false, false)
	if err != nil {
		return ""
	}
	return string(out)
}
