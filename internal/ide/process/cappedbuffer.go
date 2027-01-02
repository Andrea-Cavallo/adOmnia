package process

import "bytes"

// CappedBuffer keeps the first bytes of an output and remembers that it dropped some: half a report must not
// be read as a whole one. The buffer is not embedded, or its ReadFrom would bypass the limit.
type CappedBuffer struct {
	content    bytes.Buffer
	limit      int
	overflowed bool
}

func NewCappedBuffer(limit int) *CappedBuffer { return &CappedBuffer{limit: limit} }

func (b *CappedBuffer) Write(data []byte) (int, error) {
	kept := data[:min(len(data), b.limit-b.content.Len())]
	b.overflowed = b.overflowed || len(kept) < len(data)
	b.content.Write(kept)
	return len(data), nil
}

func (b *CappedBuffer) Bytes() []byte { return b.content.Bytes() }

// Overflowed is true when the output was longer than the limit.
func (b *CappedBuffer) Overflowed() bool { return b.overflowed }
