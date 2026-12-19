package golang

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
)

// fakeSession risponde alle richieste DAP con valori preparati dal test.
type fakeSession struct {
	values       map[string]string
	failures     map[string]error
	threads      []DebugThread
	threadsErr   error
	frames       map[int][]DebugFrame
	framesErr    error
	instructions map[string][]dap.DebugInstruction
	calls        []string
}

func (s *fakeSession) Call(_ DebugSessionID, command string, arguments, _ any) error {
	s.calls = append(s.calls, fmt.Sprintf("%s %v", command, arguments))
	return nil
}

func (s *fakeSession) Evaluate(_ DebugSessionID, expression string, _ int, _ string) (dap.EvaluateResult, error) {
	if err := s.failures[expression]; err != nil {
		return dap.EvaluateResult{}, err
	}
	value, ok := s.values[expression]
	if !ok {
		return dap.EvaluateResult{}, fmt.Errorf("could not find symbol value for %s", expression)
	}
	return dap.EvaluateResult{Result: value}, nil
}

func (s *fakeSession) Threads(DebugSessionID) ([]DebugThread, error) { return s.threads, s.threadsErr }

func (s *fakeSession) StackTraceLimit(_ DebugSessionID, thread, _ int) ([]DebugFrame, error) {
	if s.framesErr != nil {
		return nil, s.framesErr
	}
	frames, ok := s.frames[thread]
	if !ok {
		return nil, errors.New("unknown thread")
	}
	return frames, nil
}

func (s *fakeSession) Disassemble(_ DebugSessionID, address string, _, _ int) ([]dap.DebugInstruction, error) {
	instructions, ok := s.instructions[address]
	if !ok {
		return nil, errors.New("no code at " + address)
	}
	return instructions, nil
}

// sourceFixture scrive un file Go e restituisce il percorso.
func sourceFixture(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "main.go")
	write(t, path, strings.Join(lines, "\n")+"\n")
	return path
}

func TestShowRegistersSendsTheDelveCommand(t *testing.T) {
	session := &fakeSession{}
	if err := (&DebugExtensions{Session: session}).ShowRegisters("s", true); err != nil {
		t.Fatal(err)
	}
	if len(session.calls) != 1 || !strings.Contains(session.calls[0], "dlv config showRegisters true") {
		t.Fatalf("calls = %v", session.calls)
	}
}

func TestGoroutinesSummarizesStateCauseAndOrigin(t *testing.T) {
	source := sourceFixture(t,
		"package main",
		"func worker(s *server) {",
		"	order := <-s.orders",
		"	s.mu.Lock()",
		"	s.wg.Wait()",
		"	s.out <- order",
		"}",
	)
	project := func(line int) DebugFrame {
		return DebugFrame{Name: "main.worker", Path: source, RelativePath: "main.go", Line: line}
	}
	session := &fakeSession{
		threads: []DebugThread{
			{ID: 1, Name: "* [Go 7] main.worker"},
			{ID: 2, Name: "[Go 8] main.worker"},
			{ID: 3, Name: "[Go 9] main.worker"},
			{ID: 4, Name: "[Go 10] main.worker"},
			{ID: 5, Name: "runtime goroutine"},
			{ID: 6, Name: "[Go 12] broken"},
		},
		frames: map[int][]DebugFrame{
			1: {{Name: "runtime.gopark"}, {Name: "runtime.chanrecv1"}, project(3), {Name: "main.main", Path: source, RelativePath: "main.go", Line: 1}},
			2: {{Name: "runtime.gopark"}, {Name: "sync.(*Mutex).lockSlow"}, project(4)},
			3: {{Name: "sync.(*WaitGroup).Wait"}, project(5)},
			4: {{Name: "runtime.chansend1"}, project(6)},
			5: {{Name: "runtime.gopark"}, {Name: "runtime.goparkunlock"}},
		},
	}
	overview, err := (&DebugExtensions{Session: session}).Goroutines("s")
	if err != nil {
		t.Fatal(err)
	}
	if overview.Truncated || len(overview.Goroutines) != 6 {
		t.Fatalf("overview = %+v", overview)
	}
	type view struct {
		id        int
		current   bool
		state     string
		blockedOn string
	}
	var got []view
	for _, goroutine := range overview.Goroutines {
		got = append(got, view{goroutine.ID, goroutine.Current, goroutine.State, goroutine.BlockedOn})
	}
	want := []view{
		{7, true, GoroutineChanRecv, "s.orders"},
		{8, false, GoroutineMutex, "s.mu"},
		{9, false, GoroutineWaitGroup, "s.wg"},
		{10, false, GoroutineChanSend, "s.out"},
		{5, false, GoroutineWaiting, ""},
		{12, false, GoroutineRunning, ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("goroutines = %+v\nwant %+v", got, want)
	}
	first := overview.Goroutines[0]
	if first.SourceLine != "order := <-s.orders" || first.Origin == nil || first.Origin.Name != "main.main" {
		t.Fatalf("first = %+v", first)
	}
	if frames := overview.Goroutines[5].Frames; frames == nil || len(frames) != 0 {
		t.Fatalf("an unreadable stack must be an empty list, got %#v", frames)
	}

	session.threadsErr = errors.New("not paused")
	if _, err := (&DebugExtensions{Session: session}).Goroutines("s"); err == nil {
		t.Fatal("threads error must surface")
	}
}

func TestGoroutinesTruncatesLargePrograms(t *testing.T) {
	threads := make([]DebugThread, maxGoroutineOverview+5)
	for index := range threads {
		threads[index] = DebugThread{ID: index + 1}
	}
	overview, err := (&DebugExtensions{Session: &fakeSession{threads: threads, framesErr: errors.New("x")}}).Goroutines("s")
	if err != nil || !overview.Truncated || len(overview.Goroutines) != maxGoroutineOverview {
		t.Fatalf("truncated = %v len = %d err = %v", overview.Truncated, len(overview.Goroutines), err)
	}
}

func TestGoroutineStateAndBlockedOn(t *testing.T) {
	cases := []struct {
		frames []DebugFrame
		want   string
	}{
		{nil, GoroutineRunning},
		{[]DebugFrame{{Name: "runtime.selectgo"}}, GoroutineSelect},
		{[]DebugFrame{{Name: "time.Sleep"}}, GoroutineSleep},
		{[]DebugFrame{{Name: "internal/poll.runtime_pollWait"}}, GoroutineIO},
		{[]DebugFrame{{Name: "syscall.Syscall"}}, GoroutineSyscall},
		{[]DebugFrame{{Name: "sync.(*Cond).Wait"}}, GoroutineCond},
		// Un marker sotto il primo frame di progetto non conta.
		{[]DebugFrame{{Name: "main.f", RelativePath: "main.go"}, {Name: "time.Sleep"}}, GoroutineRunning},
	}
	for _, tc := range cases {
		if got := GoroutineState(tc.frames); got != tc.want {
			t.Errorf("state(%v) = %q, want %q", tc.frames, got, tc.want)
		}
	}
	for _, tc := range []struct{ state, source, want string }{
		{GoroutineSelect, "case v := <-done:", "done"},
		{GoroutineCond, "c.Wait()", "c"},
		{GoroutineMutex, "x := 1", ""},
		{GoroutineSleep, "time.Sleep(1)", ""},
	} {
		if got := BlockedOn(tc.state, tc.source); got != tc.want {
			t.Errorf("blockedOn(%q, %q) = %q, want %q", tc.state, tc.source, got, tc.want)
		}
	}
}

func TestSourceLineCacheBounds(t *testing.T) {
	long := strings.Repeat("x", maxSourceLineChars+50)
	path := sourceFixture(t, "first", long)
	cache := NewSourceLineCache()
	if got := cache.line(path, 1); got != "first" {
		t.Fatalf("line 1 = %q", got)
	}
	if got := cache.line(path, 2); len(got) != maxSourceLineChars {
		t.Fatalf("a long line must be cut, got %d chars", len(got))
	}
	for _, tc := range []struct {
		path string
		line int
	}{{"", 1}, {path, 0}, {path, 99}, {filepath.Join(t.TempDir(), "missing.go"), 1}} {
		if got := cache.line(tc.path, tc.line); got != "" {
			t.Errorf("line(%q, %d) = %q", tc.path, tc.line, got)
		}
	}
}

func TestReadMemoryReadsChunksAndExplainsFailures(t *testing.T) {
	bytes64 := "[64]uint8 [" + strings.TrimSuffix(strings.Repeat("1,", 64), ",") + "]"
	session := &fakeSession{values: map[string]string{
		"uintptr(unsafe.Pointer(&buf[0]))": "824634330880 = 0xc000010000",
		"uintptr(unsafe.Pointer(noaddr))":  "42",
		"*(*[64]uint8)(0xc000010000)":      bytes64,
		"*(*[6]uint8)(0xc000010040)":       "[6]uint8 [1,2,3,4,5,255]",
		"*(*[4]uint8)(0x10)":               "[4]uint8 [9,8,7,6]",
	}}
	extensions := &DebugExtensions{Session: session}

	memory, err := extensions.ReadMemory("s", " &buf[0] ", 70, 1)
	if err != nil || memory.Address != "0xc000010000" || len(memory.Bytes) != 70 || memory.Bytes[69] != 255 || memory.Error != "" {
		t.Fatalf("memory = %+v err = %v", memory, err)
	}
	if memory, err := extensions.ReadMemory("s", "0x10", 4, 1); err != nil || !reflect.DeepEqual(memory.Bytes, []int{9, 8, 7, 6}) {
		t.Fatalf("hex address = %+v err = %v", memory, err)
	}
	// La seconda parte non si legge: i primi 64 byte restano, con l'errore.
	partial, err := extensions.ReadMemory("s", "0xc000010000", 100, 1)
	if err != nil || len(partial.Bytes) != 64 || partial.Error == "" {
		t.Fatalf("partial = %+v err = %v", partial, err)
	}
	for _, tc := range []struct{ location, want string }{
		{"", "indirizzo"},
		{"missing", "could not find symbol"},
		{"noaddr", "no readable address"},
		{"0x20", "could not find symbol"},
	} {
		if _, err := extensions.ReadMemory("s", tc.location, 4, 1); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("ReadMemory(%q) err = %v, want %q", tc.location, err, tc.want)
		}
	}
}

func TestParseByteArrayRejectsBadAnswers(t *testing.T) {
	for _, tc := range []struct {
		result string
		size   int
	}{
		{"error reading memory", 2},
		{"[2]uint8 [1]", 2},
		{"[2]uint8 [1,300]", 2},
		{"[2]uint8 [1,x]", 2},
	} {
		if _, err := ParseByteArray(tc.result, tc.size); err == nil {
			t.Errorf("ParseByteArray(%q) must fail", tc.result)
		}
	}
}

func TestGoroutineCreationResolvesTheGoStatement(t *testing.T) {
	source := sourceFixture(t, "package main", "func main() {", "	go worker()", "}")
	session := &fakeSession{
		frames: map[int][]DebugFrame{1: {{ID: 11}}, 2: {}},
		values: map[string]string{"runtime.curg.gopc": "4198405", "runtime.curg.parentGoid": "1"},
		instructions: map[string][]dap.DebugInstruction{
			"0x401005": {
				{Address: "0x401000", Symbol: "main.main", Path: source, RelativePath: "main.go", Line: 3},
				{Address: "0x401002", Line: 0},
				{Address: "0x401005", Line: 4},
			},
		},
	}
	extensions := &DebugExtensions{Session: session}
	creation, err := extensions.GoroutineCreation("s", 1)
	if err != nil {
		t.Fatal(err)
	}
	if creation.ParentID != 1 || creation.Location == nil || creation.Location.Line != 3 || creation.SourceLine != "go worker()" {
		t.Fatalf("creation = %+v location = %+v", creation, creation.Location)
	}

	if _, err := extensions.GoroutineCreation("s", 2); err == nil || !strings.Contains(err.Error(), "no frame") {
		t.Fatalf("no frames: %v", err)
	}
	if _, err := extensions.GoroutineCreation("s", 3); err == nil {
		t.Fatal("stack error must surface")
	}
	session.values["runtime.curg.gopc"] = "0"
	if creation, err := extensions.GoroutineCreation("s", 1); err != nil || creation.Location != nil {
		t.Fatalf("a runtime goroutine has no go statement: %+v %v", creation, err)
	}
	session.values["runtime.curg.gopc"] = "4096"
	if _, err := extensions.GoroutineCreation("s", 1); err == nil {
		t.Fatal("an address without code must fail")
	}
	session.values["runtime.curg.gopc"] = ""
	if _, err := extensions.GoroutineCreation("s", 1); err == nil || !strings.Contains(err.Error(), "creation site unreadable") {
		t.Fatalf("empty gopc: %v", err)
	}
}

func TestPendingDefersFollowsTheRuntimeChain(t *testing.T) {
	source := sourceFixture(t, "package main", "func f() {", "	defer cleanup()", "	defer close(ch)", "}")
	const chain = "runtime.curg._defer"
	session := &fakeSession{
		frames: map[int][]DebugFrame{1: {{ID: 5}}, 2: {}},
		values: map[string]string{
			chain + " == nil":           "false",
			chain + ".fn":               "main.f.deferwrap2",
			chain + ".pc":               "0x500a",
			chain + ".link == nil":      "false",
			chain + ".link.fn":          "main.cleanup",
			chain + ".link.pc":          "0",
			chain + ".link.link == nil": "true",
		},
		instructions: map[string][]dap.DebugInstruction{
			"0x500a": {{Address: "0x5000", Path: source, RelativePath: "main.go", Line: 4}},
		},
	}
	extensions := &DebugExtensions{Session: session}
	defers, err := extensions.PendingDefers("s", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(defers) != 2 || defers[0].Order != 1 || defers[1].Wrapper != "main.cleanup" || defers[1].Location != nil {
		t.Fatalf("defers = %+v", defers)
	}
	if defers[0].Location == nil || defers[0].Location.Name != "main.f" || defers[0].SourceLine != "defer close(ch)" {
		t.Fatalf("first defer = %+v location = %+v", defers[0], defers[0].Location)
	}
	if _, err := extensions.PendingDefers("s", 2); err == nil {
		t.Fatal("no frame must fail")
	}
	if _, err := extensions.PendingDefers("s", 9); err == nil {
		t.Fatal("stack error must surface")
	}
	session.failures = map[string]error{chain + " == nil": errors.New("optimized away")}
	if _, err := extensions.PendingDefers("s", 1); err == nil || !strings.Contains(err.Error(), "defer chain unreadable") {
		t.Fatalf("unreadable chain: %v", err)
	}
}
