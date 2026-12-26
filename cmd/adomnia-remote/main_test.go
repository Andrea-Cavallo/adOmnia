package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestSignalEndsTheInput(t *testing.T) {
	blocked, writer := io.Pipe() // like stdin of an open connection: no data and no EOF
	defer func() { _ = writer.Close() }()
	stop := make(chan os.Signal, 1)
	input := endOnSignal(blocked, stop)
	stop <- syscall.SIGTERM
	if _, err := input.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("read after the signal = %v, want EOF", err)
	}
}

func TestInputPassesThrough(t *testing.T) {
	got, err := io.ReadAll(endOnSignal(strings.NewReader("frames"), make(chan os.Signal)))
	if err != nil || string(got) != "frames" {
		t.Fatalf("got %q, %v", got, err)
	}
}
