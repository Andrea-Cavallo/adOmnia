package client

// Terminals, saves and large reads share one ssh connection: this test measures what that costs.
// Run with: ADOMNIA_REMOTE_SSH_FIXTURE=1 go test -count=1 -run PerfSharedConnection -v ./internal/remotessh/client/

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestFixturePerfSharedConnection opens three terminals on one connection, then types in one of them while a
// document of 8 MiB is read and saved over the same link.
func TestFixturePerfSharedConnection(t *testing.T) {
	key, helpers := fixture(t)
	const project = "/home/dev/perfshared"
	dockerExec(t, targetA, `rm -rf ~/perfshared && mkdir -p ~/perfshared && cd ~/perfshared && awk 'BEGIN { for (l = 0; l < 131072; l++) printf "%063d\n", l }' > big8m.txt && mkdir dir1000 && cd dir1000 && awk 'BEGIN { for (i = 0; i < 1000; i++) { f = sprintf("file%04d.go", i); print "package x" > f; close(f) } }'`)
	defer dockerExec(t, targetA, "rm -rf ~/perfshared")
	for _, rtt := range []time.Duration{20 * time.Millisecond, 100 * time.Millisecond} {
		t.Run(rtt.String(), func(t *testing.T) {
			relayed, counted := throughCountedNetwork(t, targetA, rtt, 0)
			m := trusted(t, key, helpers, relayed)
			t.Cleanup(func() { m.Disconnect(m.Statuses()[0].ConnectionID); waitNoHelper(t, targetA) })
			s := openShells(t, m, project)
			s.invoke("SetToolAuthorization", s.session, true)
			scenario := "+" + rtt.String()

			listing := &sample{name: "list 1,000 entries", requests: 1}
			for range 30 {
				begin := time.Now()
				s.invoke("ListDirectory", s.session, "dir1000", false)
				listing.add(time.Since(begin))
			}
			listing.report(t, scenario)

			_, _, before := counted.counters()
			opening := &sample{name: "terminal ready", requests: 1}
			var terminals []string
			echo := func(id string, run int) time.Duration {
				mark := fmt.Sprintf("mark%d_%d", run, time.Now().UnixNano())
				begin := time.Now()
				s.invoke("WriteTerminal", id, "echo "+mark[:4]+"''"+mark[4:]+"\n") // the echoed input never contains mark
				for !strings.Contains(s.text(id), mark) {
					if time.Since(begin) > 30*time.Second {
						t.Fatalf("no answer from the terminal: %q", s.text(id))
					}
					time.Sleep(time.Millisecond)
				}
				return time.Since(begin)
			}
			for run := range 3 {
				begin := time.Now()
				id := s.open("")
				echo(id, run)
				opening.add(time.Since(begin))
				terminals = append(terminals, id)
			}
			opening.report(t, scenario)
			if _, _, after := counted.counters(); after != before {
				t.Fatalf("three terminals opened %d more ssh connections, want 0", after-before)
			}
			s.invoke("CloseTerminal", terminals[0])

			idle := &sample{name: "terminal echo, idle", requests: 1}
			for run := range 30 {
				idle.add(echo(terminals[1], run))
			}
			idle.report(t, scenario)

			opened := s.invoke("OpenDocument", s.session, "big8m.txt").(map[string]any)
			docID, token, content := opened["document"].(map[string]any)["id"], opened["diskToken"], opened["content"].(string)
			save, busy := &sample{name: "save 8 MiB", requests: 1}, &sample{name: "terminal echo, saving", requests: 1}
			for run := range 5 {
				out, in, _ := counted.counters()
				finished := make(chan struct{})
				begin := time.Now()
				go func() {
					defer close(finished)
					saved, err := m.Invoke(t.Context(), "SaveDocument", []any{s.session, docID, content + fmt.Sprint(run), token, false})
					if err != nil {
						t.Error(err)
						return
					}
					token = saved.(map[string]any)["diskToken"]
					if got := saved.(map[string]any)["content"]; got != content+fmt.Sprint(run) {
						t.Errorf("the save answered with %d bytes of content, want the saved text", len(got.(string)))
					}
				}()
				for waiting := true; waiting; {
					select {
					case <-finished:
						waiting = false
					default:
						busy.add(echo(terminals[1], run))
					}
				}
				save.add(time.Since(begin))
				o, i, _ := counted.counters()
				save.bytesOut, save.bytesIn = save.bytesOut+o-out, save.bytesIn+i-in
			}
			save.report(t, scenario)
			busy.report(t, scenario)
		})
	}
}

// A connection that dies in the middle of an upload leaves the file as it was, and no temporary file; the same
// text is saved after a new connection.
func TestFixtureInterruptedSaveKeepsTheFile(t *testing.T) {
	key, helpers := fixture(t)
	dockerExec(t, targetA, `rm -rf ~/cutsave && mkdir ~/cutsave && cd ~/cutsave && awk 'BEGIN { for (l = 0; l < 131072; l++) printf "%063d\n", l }' > big.txt`)
	defer dockerExec(t, targetA, "rm -rf ~/cutsave")
	before := dockerExec(t, targetA, "sha256sum ~/cutsave/big.txt")
	relayed, counted := throughCountedNetwork(t, targetA, 100*time.Millisecond, 0)
	m := trusted(t, key, helpers, relayed)
	id := m.Statuses()[0].ConnectionID
	s := openShells(t, m, "/home/dev/cutsave")
	opened := s.invoke("OpenDocument", s.session, "big.txt").(map[string]any)
	docID, token := opened["document"].(map[string]any)["id"], opened["diskToken"]
	content := randomLines(6 << 20)
	start, _, _ := counted.counters()
	failed := make(chan error, 1)
	go func() {
		_, err := m.Invoke(t.Context(), "SaveDocument", []any{s.session, docID, content, token, false})
		failed <- err
	}()
	for sent := start; sent-start < 1<<20; sent, _, _ = counted.counters() {
		time.Sleep(5 * time.Millisecond)
	}
	dockerExec(t, targetA, "pkill -9 -f '[a]domnia-remote'")
	if err := <-failed; err == nil {
		t.Fatal("the interrupted save reported success")
	}
	if after := dockerExec(t, targetA, "sha256sum ~/cutsave/big.txt"); after != before {
		t.Fatalf("the file changed: %s, was %s", after, before)
	}
	if files := dockerExec(t, targetA, "ls -A ~/cutsave"); files != "big.txt" {
		t.Fatalf("left behind: %q", files)
	}
	if _, err := m.Reconnect(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Invoke(t.Context(), "SaveDocument", []any{s.session, docID, content, token, false}); err != nil {
		t.Fatal(err)
	}
	if size := dockerExec(t, targetA, "stat -c %s ~/cutsave/big.txt"); size != fmt.Sprint(len(content)) {
		t.Fatalf("saved %s bytes, want %d", size, len(content))
	}
	m.Disconnect(id)
	waitNoHelper(t, targetA)
}

// randomLines is text that ssh cannot compress much, so that its size on the wire is known.
func randomLines(size int) string {
	var text strings.Builder
	for text.Len() < size {
		text.WriteString(rand.Text() + "\n")
	}
	return text.String()
}

// A log over the editor limit is read on the server in blocks: only the rows on screen travel.
func TestFixtureLargeFileInBlocks(t *testing.T) {
	key, helpers := fixture(t)
	dockerExec(t, targetA, `rm -rf ~/large && mkdir ~/large && cd ~/large && awk 'BEGIN { for (l = 0; l < 1000000; l++) printf "%099d\n", l }' > big.log`)
	defer dockerExec(t, targetA, "rm -rf ~/large")
	relayed, counted := throughCountedNetwork(t, targetA, 20*time.Millisecond, 0)
	m := trusted(t, key, helpers, relayed)
	s := openShells(t, m, "/home/dev/large")
	opened := s.invoke("OpenDocument", s.session, "big.log").(map[string]any)["document"].(map[string]any)
	if opened["language"] != "large-text" || opened["readOnly"] != true {
		t.Fatalf("opened as %v", opened)
	}
	_, inBefore, _ := counted.counters()
	began := time.Now()
	from := map[string]any{"offset": 0, "line": 1, "continued": false}
	s.invoke("ReadLargeFile", s.session, "big.log", from)
	first := time.Since(began)
	for done := false; !done; {
		index := s.invoke("ScanLargeFile", s.session, "big.log", from).(map[string]any)
		if blocks := index["blocks"].([]any); len(blocks) > 0 {
			from = blocks[len(blocks)-1].(map[string]any)
		}
		done = index["done"].(bool)
	}
	indexed := time.Since(began)
	rows := s.invoke("ReadLargeFile", s.session, "big.log", from).(map[string]any)["rows"].([]any)
	last := rows[len(rows)-1].(map[string]any)["text"].(string)
	if !strings.HasSuffix(last, "0999999") {
		t.Fatalf("last row %q", last)
	}
	_, inAfter, _ := counted.counters()
	t.Logf("100 MB at 20 ms: first block %v, index %v, %d bytes received", first, indexed, inAfter-inBefore)
	if inAfter-inBefore > 4<<20 {
		t.Fatalf("%d bytes received for two blocks and the index", inAfter-inBefore)
	}
}
