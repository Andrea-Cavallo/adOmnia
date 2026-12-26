package client

// P5.5 measurements. Everything in §Appendix E of the work plan comes from this test; nothing is estimated.
// Run with: ADOMNIA_REMOTE_SSH_FIXTURE=1 go test -count=1 -run PerfP55 -v ./internal/remotessh/client/

import (
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// countedNetwork is a TCP relay in front of sshd: it counts the bytes of the connection in both directions and
// can add a one-way delay and a throughput cap, so the same operations can be measured on the loopback, at a
// chosen RTT and on a slow link. Both are applied per chunk before writing.
//
// Packet loss is deliberately absent: this is a TCP relay, so dropping bytes would corrupt the stream instead
// of making the kernel retransmit. Modelling loss needs the server side, e.g. on a Linux host with NET_ADMIN:
//
//	tc qdisc add dev eth0 root netem loss 1% delay 50ms
type countedNetwork struct {
	toServer  atomic.Int64
	toDesktop atomic.Int64
	accepted  atomic.Int64 // TCP connections, i.e. SSH handshakes: what a high-RTT connect really pays for
	oneWay    time.Duration
	perSecond int64 // bytes per second in each direction, 0 = no limit
}

// counters returns the bytes each way and the number of TCP connections opened so far.
func (n *countedNetwork) counters() (int64, int64, int64) {
	return n.toServer.Load(), n.toDesktop.Load(), n.accepted.Load()
}

func throughCountedNetwork(t *testing.T, tg target, rtt time.Duration, perSecond int64) (target, *countedNetwork) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	n := &countedNetwork{oneWay: rtt / 2, perSecond: perSecond}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(tg.profile.Port))
	relayed := tg
	relayed.profile.Port = listener.Addr().(*net.TCPAddr).Port
	forward := func(to, from net.Conn, counter *atomic.Int64) {
		buffer := make([]byte, 32<<10)
		for {
			count, err := from.Read(buffer)
			if count > 0 {
				if n.oneWay > 0 {
					time.Sleep(n.oneWay)
				}
				if n.perSecond > 0 {
					time.Sleep(time.Duration(count) * time.Second / time.Duration(n.perSecond))
				}
				counter.Add(int64(count))
				if _, err := to.Write(buffer[:count]); err != nil {
					return
				}
			}
			if err != nil {
				_ = to.Close()
				return
			}
		}
	}
	go func() {
		for {
			near, err := listener.Accept()
			if err != nil {
				return
			}
			n.accepted.Add(1)
			far, err := net.Dial("tcp", address)
			if err != nil {
				_ = near.Close()
				continue
			}
			t.Cleanup(func() { _ = near.Close(); _ = far.Close() })
			go forward(far, near, &n.toServer)
			go forward(near, far, &n.toDesktop)
		}
	}()
	return relayed, n
}

// sample collects durations and reports median and p95 the way §Appendix E needs them.
type sample struct {
	name      string
	durations []time.Duration
	bytesOut  int64
	bytesIn   int64
	requests  int
	tcp       int64 // TCP connections opened per run
}

func (s *sample) add(d time.Duration) { s.durations = append(s.durations, d) }

func (s *sample) report(t *testing.T, scenario string) string {
	t.Helper()
	if len(s.durations) == 0 {
		t.Fatalf("%s: no samples", s.name)
	}
	sorted := slices.Clone(s.durations)
	slices.Sort(sorted)
	median := sorted[len(sorted)/2]
	p95 := sorted[max(0, len(sorted)*95/100-1)]
	runs := len(sorted)
	line := fmt.Sprintf("%-14s | %-22s | %4d | %9v | %9v | %7d | %7d | %5d | %4d",
		scenario, s.name, runs, median.Round(100*time.Microsecond), p95.Round(100*time.Microsecond),
		s.bytesOut/int64(runs), s.bytesIn/int64(runs), s.requests, s.tcp/int64(runs))
	t.Log(line)
	return line
}

// helperIdle reports the CPU percentage the helper used over the window and its resident memory, read from
// /proc on the server: ps would report an average over the whole life of the process instead.
func helperIdle(t *testing.T, tg target, window time.Duration) (float64, int) {
	t.Helper()
	read := func() (int, int) {
		out := dockerExec(t, tg, `p=$(pgrep -f '[a]domnia-remote' | head -1); awk '{print $14+$15}' /proc/$p/stat; awk '/VmRSS/ {print $2}' /proc/$p/status`)
		fields := strings.Fields(out)
		if len(fields) < 2 {
			t.Fatalf("helper /proc = %q", out)
		}
		ticks, _ := strconv.Atoi(fields[0])
		rss, _ := strconv.Atoi(fields[1])
		return ticks, rss
	}
	before, _ := read()
	time.Sleep(window)
	after, rss := read()
	// Linux USER_HZ is 100 on the fixture image: ticks are centiseconds of CPU.
	return float64(after-before) * 10 / float64(window/time.Millisecond) * 100, rss
}

// TestFixturePerfMeasurementsP55 measures the operations of §Appendix E on a 10,000-file project, first over the
// loopback and then with 100 ms of added round trip, counting the bytes of the connection for each operation.
func TestFixturePerfMeasurementsP55(t *testing.T) {
	key, helpers := fixture(t)
	const project = "/home/dev/perf10k"
	dockerExec(t, targetA, `rm -rf ~/perf10k && mkdir -p ~/perf10k && cd ~/perf10k && echo 'module perf' > go.mod &&
awk 'BEGIN { for (i = 0; i < 10000; i++) { d = sprintf("d%02d", i % 100); if (i < 100) system("mkdir -p " d); f = sprintf("%s/f%05d.txt", d, i); for (l = 0; l < 60; l++) print "line " l " of some ordinary project text in file " i > f; if (i % 100 == 0) print "rare-needle" > f; close(f) } }' &&
awk 'BEGIN { for (l = 0; l < 1600; l++) printf "%064d\n", l }' > big100k.txt`)
	defer dockerExec(t, targetA, "rm -rf ~/perf10k")
	if size := dockerExec(t, targetA, "stat -c %s ~/perf10k/big100k.txt"); size != "104000" {
		t.Fatalf("the 100 KiB file is %s bytes", size)
	}

	// Cold connect: the helper is not installed yet, so the desktop transfers it. Few runs on purpose, each
	// one writes the whole binary on the server.
	cold := &sample{name: "first connect + install", requests: 0}
	for range 3 {
		dockerExec(t, targetA, "rm -rf ~/.adomnia-server/*-* || true")
		m := NewManager(nil, helpers, nil)
		m.KnownHostsFile = filepath.Join(t.TempDir(), "known_hosts")
		begin := time.Now()
		first, err := m.Connect(t.Context(), targetA.with(key))
		if err != nil || first.HostKeyPrompt == nil {
			t.Fatalf("cold connect: %+v %v", first, err)
		}
		ready, err := m.AcceptHostKey(t.Context(), first.PromptToken)
		if err != nil {
			t.Fatal(err)
		}
		cold.add(time.Since(begin))
		m.Disconnect(ready.Status.ConnectionID)
		waitNoHelper(t, targetA)
	}

	var lines []string
	t.Log("scenario       | operation              | runs |    median |       p95 | out/op  |  in/op  | calls |  tcp")
	lines = append(lines, cold.report(t, "loopback"))
	for _, scenario := range []struct {
		name      string
		rtt       time.Duration
		perSecond int64
	}{
		{"loopback", 0, 0},
		{"+100 ms RTT", 100 * time.Millisecond, 0},
		// An ordinary remote-work link: 20 Mbit/s each way with the same 100 ms of round trip.
		{"20 Mbit/100 ms", 100 * time.Millisecond, 20_000_000 / 8},
	} {
		relayed, counted := throughCountedNetwork(t, targetA, scenario.rtt, scenario.perSecond)
		ctx := t.Context()
		// The event sink is given to the Manager before it connects: assigning m.emit later would race with
		// the read loop. Sends never block, so events outside the measured search are simply dropped.
		events := make(chan map[string]any, 4096)
		m := NewManager(nil, helpers, func(name string, payload any) {
			if event, ok := payload.(map[string]any); ok && name == "code-studio:event" {
				select {
				case events <- event:
				default:
				}
			}
		})
		m.KnownHostsFile = filepath.Join(t.TempDir(), "known_hosts")
		first, err := m.Connect(ctx, relayed.with(key))
		if err != nil || first.HostKeyPrompt == nil {
			t.Fatalf("connect through the relay: %+v %v", first, err)
		}
		if _, err := m.AcceptHostKey(ctx, first.PromptToken); err != nil {
			t.Fatal(err)
		}
		id := m.Statuses()[0].ConnectionID
		drain := func() {
			for {
				select {
				case <-events:
				default:
					return
				}
			}
		}

		// prepare runs outside the stopwatch (a disconnect, a close) so only the operation is timed.
		measureWith := func(s *sample, runs int, prepare, step func(run int)) {
			outBefore, inBefore, tcpBefore := counted.counters()
			for run := range runs {
				if prepare != nil {
					prepare(run)
				}
				begin := time.Now()
				step(run)
				s.add(time.Since(begin))
			}
			out, in, tcp := counted.counters()
			s.bytesOut, s.bytesIn, s.tcp = out-outBefore, in-inBefore, tcp-tcpBefore
			lines = append(lines, s.report(t, scenario.name))
		}
		measure := func(s *sample, runs int, step func(run int)) { measureWith(s, runs, nil, step) }

		// Warm connect: the helper is installed; this is an ssh connection, the helper process and the handshake.
		warm := &sample{name: "warm connect", requests: 0}
		measureWith(warm, 20, func(int) { m.Disconnect(id) }, func(int) {
			if _, err := m.Connect(ctx, relayed.with(key)); err != nil {
				t.Fatal(err)
			}
		})

		// A warm connect is worth exactly two SSH handshakes: the sign-in that also reports the
		// platform and the installed helper, and the helper stream itself. The host key is not probed
		// again (cached for the session) and the helper version does not cost a round trip of its own.
		// At 100 ms RTT each handshake is most of a second, so this is the number that matters.
		if perRun := warm.tcp / int64(len(warm.durations)); perRun > 2 {
			t.Fatalf("a warm connect opened %d TCP connections, want at most 2", perRun)
		}

		// First listing of the project root, right after the folder is opened.
		open := &sample{name: "open folder (10k files)", requests: 0}
		listing := &sample{name: "first listing of root", requests: 1}
		var sid string
		measure(open, 20, func(int) {
			session, err := m.OpenFolder(ctx, id, project)
			if err != nil {
				t.Fatal(err)
			}
			sid = session["id"].(string)
			if _, err := m.Invoke(ctx, "CloseSession", []any{sid}); err != nil {
				t.Fatal(err)
			}
		})
		session, err := m.OpenFolder(ctx, id, project)
		if err != nil {
			t.Fatal(err)
		}
		sid = session["id"].(string)
		measure(listing, 20, func(int) {
			if _, err := m.Invoke(ctx, "ListDirectory", []any{sid, "", false}); err != nil {
				t.Fatal(err)
			}
		})

		// 100 KiB document: opened and closed again, so every run reads it from the server.
		read := &sample{name: "open 100 KiB document", requests: 1}
		var docID, token string
		closeDoc := func(int) {
			if docID == "" {
				return
			}
			if _, err := m.Invoke(ctx, "CloseDocument", []any{sid, docID}); err != nil {
				t.Fatal(err)
			}
		}
		measureWith(read, 20, closeDoc, func(int) {
			opened, err := m.Invoke(ctx, "OpenDocument", []any{sid, "big100k.txt"})
			if err != nil {
				t.Fatal(err)
			}
			o := opened.(map[string]any)
			docID, token = o["document"].(map[string]any)["id"].(string), o["diskToken"].(string)
		})
		closeDoc(0)
		opened, err := m.Invoke(ctx, "OpenDocument", []any{sid, "big100k.txt"})
		if err != nil {
			t.Fatal(err)
		}
		o := opened.(map[string]any)
		docID, token = o["document"].(map[string]any)["id"].(string), o["diskToken"].(string)
		content := o["content"].(string)

		// Save of the same 100 KiB buffer, with the revision check of every save.
		write := &sample{name: "save 100 KiB document", requests: 1}
		measure(write, 20, func(run int) {
			saved, err := m.Invoke(ctx, "SaveDocument", []any{sid, docID, content + "// run " + strconv.Itoa(run) + "\n", token, false})
			if err != nil {
				t.Fatal(err)
			}
			token = saved.(map[string]any)["diskToken"].(string)
		})

		// First result of Find in Files over the 10,000 files; the search is cancelled right after it.
		search := &sample{name: "first search result", requests: 2}
		measureWith(search, 20, func(int) { drain() }, func(int) {
			job, err := m.Invoke(ctx, "StartProjectSearch", []any{map[string]any{"sessionId": sid, "pattern": "rare-needle", "regex": true, "include": []any{}, "exclude": []any{}}})
			if err != nil {
				t.Fatal(err)
			}
			jobID := job.(map[string]any)["id"].(string)
			waitEvent(t, events, func(e map[string]any) bool {
				return e["resourceId"] == jobID && e["sessionId"] == sid && e["type"] == "search.matches"
			})
			if _, err := m.Invoke(ctx, "CancelProjectSearch", []any{sid, jobID}); err != nil {
				t.Fatal(err)
			}
		})

		// Idle: no call for 10 s, with the folder open and the watcher running.
		outBefore, inBefore, _ := counted.counters()
		cpu, rss := helperIdle(t, targetA, 10*time.Second)
		out, in, _ := counted.counters()
		idle := fmt.Sprintf("%-14s | %-22s | idle 10 s: helper CPU %.2f%%, RSS %d KiB, %d bytes out, %d bytes in (keepalive only)",
			scenario.name, "idle", cpu, rss, out-outBefore, in-inBefore)
		t.Log(idle)
		lines = append(lines, idle)

		m.Disconnect(id)
		waitNoHelper(t, targetA)
	}
	t.Log("\n" + strings.Join(lines, "\n"))
}
