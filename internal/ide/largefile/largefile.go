// Package largefile reads text files that are too large for the editor, one block of rows at a time.
//
// Nothing is kept between calls: a position names a place in the file, so the caller owns the index and stops
// whenever it wants. A line longer than MaxRowBytes becomes several rows, so every answer has a bounded size.
package largefile

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

const (
	// BlockRows is the number of rows between two positions of the index, and the most Read returns.
	BlockRows = 512
	// MaxRowBytes is the longest row; the rest of the line continues on the next ones.
	MaxRowBytes = 2048
	// scanBytes is about how much of the file one Scan reads.
	scanBytes  = 32 << 20
	sniffBytes = 64 << 10
)

// Language is the document language of a file shown by the large-file view: no editor or language server claims it.
const Language = "large-text"

// ErrNotText is returned for a file that is not UTF-8 text.
var ErrNotText = errors.New("the file is not a UTF-8 text document")

// Position is the start of a row.
type Position struct {
	Offset int64 `json:"offset"`
	// Line is the 1-based line the row belongs to.
	Line int64 `json:"line"`
	// Continued is true when the row does not start its line.
	Continued bool `json:"continued"`
}

// Index is the part of the row index found by one Scan.
type Index struct {
	// Blocks are the starts of the blocks after the one the scan began from.
	Blocks []Position `json:"blocks"`
	// Rows is the number of rows in the last block, once Done.
	Rows int  `json:"rows"`
	Done bool `json:"done"`
	// Size and Token tell the version of the file: positions are valid only while Token stays the same.
	Size  int64  `json:"size"`
	Token string `json:"token"`
}

// Row is one row of text without its line ending.
type Row struct {
	Text      string `json:"text"`
	Continued bool   `json:"continued"`
}

// Block is up to BlockRows rows.
type Block struct {
	Rows  []Row  `json:"rows"`
	Token string `json:"token"`
}

// Token identifies a version of a file without reading it.
func Token(info os.FileInfo) string {
	return fmt.Sprintf("%d-%d", info.ModTime().UnixNano(), info.Size())
}

// CheckText looks at the start of the file and refuses binary content.
func CheckText(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("could not read the document: %w", err)
	}
	defer file.Close()
	head, err := io.ReadAll(io.LimitReader(file, sniffBytes))
	if err != nil {
		return fmt.Errorf("could not read the document: %w", err)
	}
	if bytes.IndexByte(head, 0) >= 0 || !utf8.Valid(head[:runeCut(head, len(head))]) {
		return ErrNotText
	}
	return nil
}

// Scan extends the index from a block start. A long file takes several calls: go on from the last block.
func Scan(path string, from Position) (Index, error) {
	reader, info, closeFile, err := open(path, from)
	if err != nil {
		return Index{}, err
	}
	defer closeFile()
	index := Index{Blocks: []Position{}, Size: info.Size(), Token: Token(info)}
	at, rows := from, 0
	for {
		row, err := next(reader)
		if errors.Is(err, io.EOF) {
			index.Rows, index.Done = rows, true
			return index, nil
		}
		if err != nil {
			return Index{}, fmt.Errorf("could not read the document: %w", err)
		}
		if rows == BlockRows {
			index.Blocks = append(index.Blocks, at)
			rows = 0
			if at.Offset-from.Offset >= scanBytes {
				return index, nil
			}
		}
		rows++
		at.Offset += int64(row.size)
		at.Continued = !row.ended
		if row.ended {
			at.Line++
		}
	}
}

// Read returns the rows of the block that starts at from.
func Read(path string, from Position) (Block, error) {
	reader, info, closeFile, err := open(path, from)
	if err != nil {
		return Block{}, err
	}
	defer closeFile()
	block := Block{Rows: make([]Row, 0, BlockRows), Token: Token(info)}
	continued := from.Continued
	for len(block.Rows) < BlockRows {
		row, err := next(reader)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Block{}, fmt.Errorf("could not read the document: %w", err)
		}
		block.Rows = append(block.Rows, Row{Text: strings.ToValidUTF8(string(row.text), "\uFFFD"), Continued: continued})
		continued = !row.ended
	}
	return block, nil
}

func open(path string, from Position) (*bufio.Reader, os.FileInfo, func(), error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("could not read the document: %w", err)
	}
	closeFile := func() { _ = file.Close() } // read-only handle
	info, err := file.Stat()
	if err == nil && (info.IsDir() || from.Offset < 0 || from.Line < 1) {
		err = errors.New("invalid position")
	}
	if err == nil {
		_, err = file.Seek(from.Offset, io.SeekStart)
	}
	if err != nil {
		closeFile()
		return nil, nil, nil, fmt.Errorf("could not read the document: %w", err)
	}
	return bufio.NewReaderSize(file, 256<<10), info, closeFile, nil
}

type rawRow struct {
	text  []byte // valid until the next read
	size  int    // bytes in the file, line ending included
	ended bool   // the line ends here
}

func next(reader *bufio.Reader) (rawRow, error) {
	// Two more bytes, so that the \r\n after a row of exactly MaxRowBytes stays with it.
	window, err := reader.Peek(MaxRowBytes + 2)
	if err != nil && !errors.Is(err, io.EOF) {
		return rawRow{}, err
	}
	if len(window) == 0 {
		return rawRow{}, io.EOF
	}
	row := rawRow{text: window, size: len(window), ended: true}
	if end := bytes.IndexByte(window, '\n'); end >= 0 {
		row.text, row.size = bytes.TrimSuffix(window[:end], []byte{'\r'}), end+1
	} else if len(window) > MaxRowBytes {
		cut := runeCut(window, MaxRowBytes)
		row = rawRow{text: window[:cut], size: cut}
	}
	_, err = reader.Discard(row.size)
	return row, err
}

// runeCut moves a cut back to the start of the UTF-8 character it would split.
func runeCut(data []byte, cut int) int {
	for back := 1; back < utf8.UTFMax && back <= cut; back++ {
		if start := cut - back; utf8.RuneStart(data[start]) {
			if !utf8.FullRune(data[start:cut]) {
				return start
			}
			break
		}
	}
	return cut
}
