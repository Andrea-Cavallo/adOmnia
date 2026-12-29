package largefile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t testing.TB, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "big.log")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// readAll follows the index as the view does and joins the rows back into lines.
func readAll(t testing.TB, path string) ([]string, int) {
	t.Helper()
	blocks := []Position{{Line: 1}}
	last := 0
	for {
		index, err := Scan(path, blocks[len(blocks)-1])
		if err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, index.Blocks...)
		if index.Done {
			last = index.Rows
			break
		}
	}
	var lines []string
	for number, from := range blocks {
		block, err := Read(path, from)
		if err != nil {
			t.Fatal(err)
		}
		if number == len(blocks)-1 && len(block.Rows) != last {
			t.Fatalf("last block: %d rows, the index says %d", len(block.Rows), last)
		}
		if first := int64(len(lines)); !from.Continued && from.Line != first+1 || from.Continued && from.Line != first {
			t.Fatalf("block %d: line %d after %d lines", number, from.Line, first)
		}
		for _, row := range block.Rows {
			if len(row.Text) > MaxRowBytes+2 {
				t.Fatalf("row of %d bytes", len(row.Text))
			}
			if row.Continued {
				lines[len(lines)-1] += row.Text
			} else {
				lines = append(lines, row.Text)
			}
		}
	}
	return lines, len(blocks)
}

func TestBlocksGiveBackEveryLine(t *testing.T) {
	var lines []string
	for i := range 3000 {
		lines = append(lines, strings.Repeat("àb€😀", i%40)+"x")
	}
	// Lines whose cut falls on every byte of a character, and around the line ending.
	for extra := range 8 {
		lines = append(lines, strings.Repeat("a", MaxRowBytes-4+extra), strings.Repeat("a", extra)+strings.Repeat("😀", 5000), "")
	}
	for name, ending := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
		for tail, end := range map[string]string{"open": "", "closed": ending} {
			t.Run(name+" "+tail, func(t *testing.T) {
				want := append(append([]string{}, lines...), "last")
				got, blocks := readAll(t, write(t, strings.Join(want, ending)+end))
				if len(got) != len(want) || blocks < 3 {
					t.Fatalf("%d lines in %d blocks, want %d", len(got), blocks, len(want))
				}
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("line %d differs: %d bytes, want %d", i+1, len(got[i]), len(want[i]))
					}
				}
			})
		}
	}
}

func TestScanStopsAndGoesOn(t *testing.T) {
	path := write(t, strings.Repeat(strings.Repeat("z", 99)+"\n", 700_000)) // 70 MB
	index, err := Scan(path, Position{Line: 1})
	if err != nil || index.Done || len(index.Blocks) == 0 {
		t.Fatalf("one scan should not read it all: done %v, %d blocks, %v", index.Done, len(index.Blocks), err)
	}
	from, rows := Position{Line: 1}, 0
	for calls := 0; !index.Done; calls++ {
		if calls > 5 {
			t.Fatal("the scan does not advance")
		}
		if index, err = Scan(path, from); err != nil {
			t.Fatal(err)
		}
		rows += len(index.Blocks) * BlockRows
		if len(index.Blocks) > 0 {
			from = index.Blocks[len(index.Blocks)-1]
		}
	}
	if rows += index.Rows; rows != 700_000 {
		t.Fatalf("%d rows", rows)
	}
}

func TestOneHugeLineStaysBounded(t *testing.T) {
	lines, blocks := readAll(t, write(t, strings.Repeat("0123456789", 500_000)))
	if len(lines) != 1 || len(lines[0]) != 5_000_000 || blocks < 4 {
		t.Fatalf("%d lines, %d blocks", len(lines), blocks)
	}
}

func TestTokenChangesWhenTheFileGrows(t *testing.T) {
	path := write(t, "a\n")
	before, err := Read(path, Position{Line: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("a\nb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if after, err := Read(path, Position{Line: 1}); err != nil || after.Token == before.Token {
		t.Fatalf("same token after a change (%v)", err)
	}
}

func TestRefusesBinaryAndBadPositions(t *testing.T) {
	if err := CheckText(write(t, "PK\x03\x04\x00\x00")); !errors.Is(err, ErrNotText) {
		t.Fatalf("binary: %v", err)
	}
	if err := CheckText(write(t, strings.Repeat("a", sniffBytes-1)+"€uro")); err != nil {
		t.Fatalf("a character across the sniffed part: %v", err)
	}
	path := write(t, "a")
	for _, from := range []Position{{Offset: -1, Line: 1}, {Offset: 0}} {
		if _, err := Read(path, from); err == nil {
			t.Fatalf("position accepted: %+v", from)
		}
	}
}

func BenchmarkScan100MB(b *testing.B) {
	path := write(b, strings.Repeat(strings.Repeat("log line ", 10)+"\n", 1_100_000))
	b.ReportAllocs()
	for b.Loop() {
		readIndex(b, path)
	}
}

func readIndex(b *testing.B, path string) {
	b.Helper()
	for from := (Position{Line: 1}); ; {
		index, err := Scan(path, from)
		if err != nil {
			b.Fatal(err)
		}
		if index.Done {
			return
		}
		from = index.Blocks[len(index.Blocks)-1]
	}
}

func BenchmarkReadBlock(b *testing.B) {
	path := write(b, strings.Repeat(strings.Repeat("log line ", 10)+"\n", 200_000))
	for b.Loop() {
		if _, err := Read(path, Position{Offset: 91 * 100_000, Line: 100_001}); err != nil {
			b.Fatal(err)
		}
	}
}
