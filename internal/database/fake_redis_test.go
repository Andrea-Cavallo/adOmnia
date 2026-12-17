package database

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeRedis is a tiny in-process RESP2 server: enough of Redis for the Database
// Studio runner (data commands, SCAN pages, the key inspector) without a real server.
type fakeRedis struct {
	mu      sync.Mutex
	strings map[string]string
	lists   map[string][]string
	hashes  map[string][]string // flat field/value pairs, insertion order
	sets    map[string][]string
	zsets   map[string][]string // flat member/score pairs
	streams map[string][]string // flat field/value pairs of a single entry "1-0"
	ttl     map[string]int64
	addr    string
}

func startFakeRedis(t *testing.T) *fakeRedis {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRedis{
		strings: map[string]string{}, lists: map[string][]string{}, hashes: map[string][]string{},
		sets: map[string][]string{}, zsets: map[string][]string{}, streams: map[string][]string{},
		ttl: map[string]int64{}, addr: listener.Addr().String(),
	}
	var conns sync.WaitGroup
	t.Cleanup(func() {
		_ = listener.Close()
		conns.Wait()
	})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conns.Go(func() { f.serve(conn) })
		}
	}()
	return f
}

func (f *fakeRedis) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		args, err := readRESPCommand(reader)
		if err != nil {
			return
		}
		if _, err := io.WriteString(conn, f.handle(args)); err != nil {
			return
		}
	}
}

func readRESPCommand(reader *bufio.Reader) ([]string, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("unexpected %q", line)
	}
	count, err := strconv.Atoi(strings.TrimSpace(line[1:]))
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, count)
	for range count {
		header, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		size, err := strconv.Atoi(strings.TrimSpace(header[1:]))
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(reader, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func respBulk(s string) string { return fmt.Sprintf("$%d\r\n%s\r\n", len(s), s) }

func respArray(items ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(items))
	for _, item := range items {
		b.WriteString(item)
	}
	return b.String()
}

func respBulks(values []string) string {
	items := make([]string, 0, len(values))
	for _, v := range values {
		items = append(items, respBulk(v))
	}
	return respArray(items...)
}

func (f *fakeRedis) kind(key string) string {
	switch {
	case f.has(f.strings, key):
		return "string"
	case f.hasSlice(f.lists, key):
		return "list"
	case f.hasSlice(f.hashes, key):
		return "hash"
	case f.hasSlice(f.sets, key):
		return "set"
	case f.hasSlice(f.zsets, key):
		return "zset"
	case f.hasSlice(f.streams, key):
		return "stream"
	}
	return "none"
}

func (f *fakeRedis) has(m map[string]string, key string) bool { _, ok := m[key]; return ok }
func (f *fakeRedis) hasSlice(m map[string][]string, key string) bool {
	_, ok := m[key]
	return ok
}

func (f *fakeRedis) keys() []string {
	var all []string
	for k := range f.strings {
		all = append(all, k)
	}
	for _, m := range []map[string][]string{f.lists, f.hashes, f.sets, f.zsets, f.streams} {
		for k := range m {
			all = append(all, k)
		}
	}
	slices.Sort(all)
	return all
}

func (f *fakeRedis) handle(args []string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(args) == 0 {
		return "-ERR empty command\r\n"
	}
	cmd, rest := strings.ToUpper(args[0]), args[1:]
	switch cmd {
	case "HELLO":
		return "-ERR unknown command 'HELLO'\r\n"
	case "CLIENT", "AUTH", "SELECT":
		return "+OK\r\n"
	case "PING":
		return "+PONG\r\n"
	case "SET":
		f.strings[rest[0]] = rest[1]
		return "+OK\r\n"
	case "GET":
		if v, ok := f.strings[rest[0]]; ok {
			return respBulk(v)
		}
		return "$-1\r\n"
	case "MGET":
		items := make([]string, 0, len(rest))
		for _, k := range rest {
			if v, ok := f.strings[k]; ok {
				items = append(items, respBulk(v))
			} else {
				items = append(items, "$-1\r\n")
			}
		}
		return respArray(items...)
	case "DEL":
		removed := 0
		for _, k := range rest {
			if f.kind(k) != "none" {
				removed++
			}
			delete(f.strings, k)
			for _, m := range []map[string][]string{f.lists, f.hashes, f.sets, f.zsets, f.streams} {
				delete(m, k)
			}
		}
		return fmt.Sprintf(":%d\r\n", removed)
	case "RPUSH":
		f.lists[rest[0]] = append(f.lists[rest[0]], rest[1:]...)
		return fmt.Sprintf(":%d\r\n", len(f.lists[rest[0]]))
	case "HSET":
		f.hashes[rest[0]] = append(f.hashes[rest[0]], rest[1:]...)
		return fmt.Sprintf(":%d\r\n", (len(rest)-1)/2)
	case "SADD":
		f.sets[rest[0]] = append(f.sets[rest[0]], rest[1:]...)
		return fmt.Sprintf(":%d\r\n", len(rest)-1)
	case "ZADD":
		f.zsets[rest[0]] = append(f.zsets[rest[0]], rest[2], rest[1])
		return ":1\r\n"
	case "XADD":
		f.streams[rest[0]] = rest[2:]
		return respBulk("1-0")
	case "EXPIRE":
		f.ttl[rest[0]] = 5000
		return ":1\r\n"
	case "TYPE":
		return "+" + f.kind(rest[0]) + "\r\n"
	case "PTTL":
		if f.kind(rest[0]) == "none" {
			return ":-2\r\n"
		}
		if ttl, ok := f.ttl[rest[0]]; ok {
			return fmt.Sprintf(":%d\r\n", ttl)
		}
		return ":-1\r\n"
	case "LRANGE":
		return respBulks(rangeOf(f.lists[rest[0]], rest[1], rest[2], 1))
	case "ZRANGE":
		return respBulks(rangeOf(f.zsets[rest[0]], rest[1], rest[2], 2))
	case "HSCAN":
		return respArray(respBulk("0"), respBulks(f.hashes[rest[0]]))
	case "SSCAN":
		return respArray(respBulk("0"), respBulks(f.sets[rest[0]]))
	case "XRANGE":
		fields, ok := f.streams[rest[0]]
		if !ok {
			return respArray()
		}
		return respArray(respArray(respBulk("1-0"), respBulks(fields)))
	case "SCAN":
		return f.scan(rest)
	case "DBSIZE":
		return fmt.Sprintf(":%d\r\n", len(f.keys()))
	}
	return fmt.Sprintf("-ERR unknown command '%s'\r\n", args[0])
}

// scan returns one matching key per page so callers exercise cursor paging.
func (f *fakeRedis) scan(args []string) string {
	cursor, _ := strconv.Atoi(args[0])
	pattern := "*"
	for i := 1; i+1 < len(args); i += 2 {
		if strings.EqualFold(args[i], "MATCH") {
			pattern = args[i+1]
		}
	}
	var matching []string
	for _, k := range f.keys() {
		if ok, _ := path.Match(pattern, k); ok {
			matching = append(matching, k)
		}
	}
	if cursor >= len(matching) {
		return respArray(respBulk("0"), respArray())
	}
	next := cursor + 1
	if next >= len(matching) {
		next = 0
	}
	return respArray(respBulk(strconv.Itoa(next)), respBulks(matching[cursor:cursor+1]))
}

// rangeOf applies an inclusive Redis range to entries of the given width.
func rangeOf(flat []string, startArg, stopArg string, width int) []string {
	count := len(flat) / width
	start, _ := strconv.Atoi(startArg)
	stop, _ := strconv.Atoi(stopArg)
	if stop < 0 || stop >= count {
		stop = count - 1
	}
	if start > stop {
		return nil
	}
	return flat[start*width : (stop+1)*width]
}
