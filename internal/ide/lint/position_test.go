package lint

import "testing"

func TestSourcePositions(t *testing.T) {
	source := NewSource([]byte("\ufeffé😀x = 1\r\nlast"))
	for _, test := range []struct{ line, column, want int }{
		{1, 1, 1}, {1, 2, 2}, {1, 3, 4}, {1, 99, 9}, {2, 3, 3}, {7, 5, 5}, {1, 0, 1},
	} {
		if got := source.UTF16Column(test.line, test.column); got != test.want {
			t.Errorf("column(%d, %d) = %d, want %d", test.line, test.column, got, test.want)
		}
	}
	// The mark takes 3 bytes, é 2 and the emoji 4: x starts at byte 9.
	if line, column, ok := source.PositionAt(9); !ok || line != 1 || column != 4 {
		t.Errorf("position = %d:%d %v", line, column, ok)
	}
	if line, column, ok := source.PositionAt(16); !ok || line != 2 || column != 1 {
		t.Errorf("position = %d:%d %v", line, column, ok)
	}
	if _, _, ok := source.PositionAt(1000); ok {
		t.Error("a position after the end")
	}
}
