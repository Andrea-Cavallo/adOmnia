package maven

import (
	"errors"
	"testing"
)

func TestClassReaderBoundsAndSkipCov(t *testing.T) {
	r := &classReader{data: []byte{1, 2, 3, 4}}
	if v := r.u1(); v != 1 {
		t.Fatalf("u1 = %d", v)
	}
	if v := r.u2(); v != 0x0203 {
		t.Fatalf("u2 = %d", v)
	}
	if b := r.bytes(1); len(b) != 1 || b[0] != 0x04 {
		t.Fatalf("bytes = %v", b)
	}
	// Exhausted reader reports truncation for every reader.
	if r.u1() != 0 || r.err == nil {
		t.Fatal("truncated u1 must set err")
	}
	r = &classReader{data: []byte{1}}
	if r.u2() != 0 || r.err == nil {
		t.Fatal("truncated u2 must set err")
	}
	r = &classReader{data: []byte{1, 2, 3}}
	if r.u4() != 0 || r.err == nil {
		t.Fatal("truncated u4 must set err")
	}
	r = &classReader{data: []byte{1}}
	if r.bytes(2) != nil || r.err == nil {
		t.Fatal("truncated bytes must set err")
	}
	r = &classReader{data: []byte{1}}
	if r.bytes(-1) != nil || r.err == nil {
		t.Fatal("negative bytes length must set err")
	}
	// Reading after error keeps returning zero without panicking.
	if r.u1() != 0 || r.u2() != 0 || r.u4() != 0 || r.bytes(0) != nil {
		t.Fatal("reader after error should return zeros")
	}
}

func TestClassReaderSkipMemberCov(t *testing.T) {
	// access, name, descriptor, attributes=1, attr name, attr length=2, payload(2)
	data := []byte{
		0, 1, 0, 2, 0, 3,
		0, 1,
		0, 4, 0, 0, 0, 2, 9, 9,
	}
	reader := classReader{data: data}
	reader.skipMember()
	if reader.err != nil || reader.pos != len(data) {
		t.Fatalf("skipMember pos=%d err=%v", reader.pos, reader.err)
	}
	// Truncated member sets err.
	truncated := classReader{data: []byte{0, 1}}
	truncated.skipMember()
	if truncated.err == nil {
		t.Fatal("truncated skipMember must set err")
	}
}

func TestNormalizeClassNameCov(t *testing.T) {
	cases := map[string]string{
		"[Lorg/foo/Bar;":       "org/foo/Bar",
		"[[Ljava/lang/String;": "java/lang/String",
		"Lorg/foo/Bar;":        "org/foo/Bar",
		"org/foo/Bar":          "org/foo/Bar",
		"[I":                   "",
		"I":                    "",
		"":                     "",
		"Bad;Name":             "",
		"Bad[Name":             "",
	}
	for input, want := range cases {
		if got := normalizeClassName(input); got != want {
			t.Errorf("normalizeClassName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestInstructionSizeAndSwitchHelpersCov(t *testing.T) {
	// Representative opcode sizes.
	sizes := map[byte]int{
		0x00: 1, 0x10: 2, 0x11: 3, 0x12: 2, 0x13: 3, 0x84: 3,
		0x99: 3, 0xa8: 3, 0xb2: 3, 0xb6: 3, 0xb9: 5, 0xba: 5,
		0xc4: 0, 0xc5: 4, 0xc8: 5, 0xca: 1, 0xff: 0,
	}
	for opcode, want := range sizes {
		if got := instructionSize(opcode); got != want {
			t.Errorf("instructionSize(%#x) = %d, want %d", opcode, got, want)
		}
	}

	// tableswitch at pc=0: opcode at 0, padding 1..3, low at 8..11, high at 12..15, one case 16..19.
	table := make([]byte, 20)
	table[8], table[9], table[10], table[11] = 0, 0, 0, 0   // low=0
	table[12], table[13], table[14], table[15] = 0, 0, 0, 0 // high=0
	if next, ok := skipTableSwitch(table, 0); !ok || next != 20 {
		t.Fatalf("tableswitch next=%d ok=%v", next, ok)
	}
	if _, ok := skipTableSwitch(table[:8], 0); ok {
		t.Fatal("short tableswitch must fail")
	}
	invalidRange := append([]byte(nil), table...)
	invalidRange[8], invalidRange[9], invalidRange[10], invalidRange[11] = 0, 0, 0, 1 // low=1
	if _, ok := skipTableSwitch(invalidRange, 0); ok {
		t.Fatal("high<low must fail")
	}
	badHigh := append([]byte(nil), table...)
	badHigh[12], badHigh[13], badHigh[14], badHigh[15] = 0xff, 0xff, 0xff, 0xff
	if _, ok := skipTableSwitch(badHigh, 0); ok {
		t.Fatal("huge range must fail")
	}
	// Out of bounds next.
	highTooFar := append([]byte(nil), table...)
	highTooFar[15] = 10
	if _, ok := skipTableSwitch(highTooFar, 0); ok {
		t.Fatal("out-of-bounds case table must fail")
	}

	// lookupswitch at pc=0: opcode at 0, padding 1..3, pairs count at 8..11, one pair 12..19.
	lookup := make([]byte, 20)
	lookup[11] = 1
	if next, ok := skipLookupSwitch(lookup, 0); !ok || next != 20 {
		t.Fatalf("lookupswitch next=%d ok=%v", next, ok)
	}
	if _, ok := skipLookupSwitch(lookup[:4], 0); ok {
		t.Fatal("short lookupswitch must fail")
	}
	negativePairs := make([]byte, 20)
	negativePairs[8], negativePairs[9], negativePairs[10], negativePairs[11] = 0xff, 0xff, 0xff, 0xff
	if _, ok := skipLookupSwitch(negativePairs, 0); ok {
		t.Fatal("negative pairs must fail")
	}
	tooMany := make([]byte, 20)
	tooMany[9], tooMany[10], tooMany[11] = 1, 0, 0
	if _, ok := skipLookupSwitch(tooMany, 0); ok {
		t.Fatal("out-of-bounds lookupswitch must fail")
	}

	// wide iinc is 6 bytes; other wide is 4 bytes.
	if next, ok := skipWide([]byte{0xc4, 0x84, 0, 1, 0, 2}, 0); !ok || next != 6 {
		t.Fatalf("wide iinc next=%d ok=%v", next, ok)
	}
	if next, ok := skipWide([]byte{0xc4, 0x15, 0, 1}, 0); !ok || next != 4 {
		t.Fatalf("wide load next=%d ok=%v", next, ok)
	}
	if _, ok := skipWide([]byte{0xc4}, 0); ok {
		t.Fatal("short wide must fail")
	}
	if _, ok := skipWide([]byte{0xc4, 0x84, 0}, 0); ok {
		t.Fatal("short wide iinc must fail")
	}
	if _, ok := skipWide([]byte{0xc4, 0x15, 0}, 0); ok {
		t.Fatal("short wide load must fail")
	}
}

func TestRecordInvokesEdgeCasesCov(t *testing.T) {
	summary := classFileSummary{invoked: map[string]bool{}, invokedynamicSites: map[uint16]bool{}}
	// Short attribute is ignored.
	summary.recordInvokes([]byte{1, 2}, nil, func(uint16) string { return "" })
	// Zero code length is ignored.
	attr := []byte{0, 0, 0, 0, 0, 0, 0, 0}
	summary.recordInvokes(attr, nil, func(uint16) string { return "" })
	// Code length larger than buffer ignored.
	attr = []byte{0, 0, 0, 0, 0, 0, 0, 5, 0xb1}
	summary.recordInvokes(attr, nil, func(uint16) string { return "" })
	// Truncated invokevirtual operand stops.
	attr = make([]byte, 8+2)
	attr[7] = 2
	attr[8] = 0xb6
	summary.recordInvokes(attr, nil, func(uint16) string { return "" })
	// invokevirtual valid target recorded.
	attr = make([]byte, 8+3)
	attr[7] = 3
	attr[8] = 0xb6
	attr[9], attr[10] = 0, 5
	summary.recordInvokes(attr, nil, func(index uint16) string {
		if index == 5 {
			return "com/x/A.run"
		}
		return ""
	})
	if !summary.invoked["com/x/A.run"] {
		t.Fatalf("invoked = %v", summary.invoked)
	}
	// Truncated invokeinterface / invokedynamic stop without panicking.
	for _, op := range []byte{0xb9, 0xba} {
		code := make([]byte, 8+3)
		code[7] = 3
		code[8] = op
		summary.recordInvokes(code, nil, func(uint16) string { return "" })
	}
	// Unknown opcode stops.
	code := make([]byte, 8+1)
	code[7] = 1
	code[8] = 0xff
	summary.recordInvokes(code, nil, func(uint16) string { return "" })
	// Truncated instruction at end stops.
	code = make([]byte, 8+2)
	code[7] = 2
	code[8], code[9] = 0x10, 0x01
	summary.recordInvokes(code, nil, func(uint16) string { return "" })
}

func TestAppendDistinctStringAndResolverCov(t *testing.T) {
	values := appendDistinctString(nil, "")
	if len(values) != 0 {
		t.Fatalf("empty value added: %v", values)
	}
	values = appendDistinctString(values, "a")
	values = appendDistinctString(values, "a")
	values = appendDistinctString(values, "b")
	if len(values) != 2 || values[0] != "a" || values[1] != "b" {
		t.Fatalf("values = %v", values)
	}

	resolver := classResolver{pool: []cpEntry{{}, {tag: 0}}, utf8s: []string{"", "text"}, references: map[string]bool{}}
	if resolver.utf8At(1) != "text" || resolver.utf8At(99) != "" {
		t.Fatal("utf8At mismatch")
	}
	if resolver.className(0) != "" || resolver.className(99) != "" {
		t.Fatal("className must reject non-class and out-of-range")
	}
	if resolver.memberOf(0) != "" || resolver.memberOf(99) != "" {
		t.Fatal("memberOf must reject out-of-range/non-member")
	}
	// memberOf with NameAndType resolves and records the class reference.
	// pool[1] = Class -> utf8[2]="org/x/A"; pool[2] = NameAndType -> name utf8[3]="run", desc utf8[4]="()V";
	// pool[3] = Methodref -> class 1, nameAndType 2.
	resolver = classResolver{
		pool: []cpEntry{
			{},
			{tag: tagClass, first: 2},
			{tag: tagNameAndType, first: 3, second: 4},
			{tag: tagMethodref, first: 1, second: 2},
		},
		utf8s:      []string{"", "", "org/x/A", "run", "()V"},
		references: map[string]bool{},
	}
	if got := resolver.memberOf(3); got != "org/x/A.run" {
		t.Fatalf("memberOf = %q", got)
	}
	if !resolver.references["org/x/A"] {
		t.Fatalf("references = %v", resolver.references)
	}
	if got := resolver.memberOf(2); got != "" {
		t.Fatalf("memberOf on NameAndType = %q", got)
	}
	// Class entry pointing at invalid utf8 yields empty class name.
	broken := classResolver{pool: []cpEntry{{}, {tag: tagClass, first: 99}}, utf8s: []string{""}}
	if broken.memberOf(99) != "" || broken.className(0) != "" {
		t.Fatal("broken resolver must not resolve")
	}
	_ = errors.New
}
