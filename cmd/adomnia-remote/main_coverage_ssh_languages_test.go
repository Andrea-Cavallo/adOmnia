package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

type sshLanguagesWriterFunc func([]byte) (int, error)

func (f sshLanguagesWriterFunc) Write(p []byte) (int, error) { return f(p) }

func TestSSHLanguagesClosablePassesFramesThrough(t *testing.T) {
	writes := make(chan string, 4)
	output := sshLanguagesWriterFunc(func(p []byte) (int, error) {
		writes <- string(append([]byte(nil), p...))
		return len(p), nil
	})
	writer := closable(output)
	if _, err := writer.Write([]byte("frames")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-writes:
		if got != "frames" {
			t.Fatalf("output = %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("output did not receive the frame")
	}
}

func TestSSHLanguagesClosablePropagatesOutputFailure(t *testing.T) {
	sentinel := errors.New("connection closed")
	writer := closable(sshLanguagesWriterFunc(func([]byte) (int, error) { return 0, sentinel }))
	done := make(chan error, 1)
	go func() {
		if _, err := writer.Write([]byte("first")); err != nil {
			done <- err
			return
		}
		_, err := writer.Write([]byte("second"))
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, sentinel) {
			t.Fatalf("write error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("write stayed blocked after the output failed")
	}
	_ = writer.Close()
}

func TestSSHLanguagesHelperVersionContract(t *testing.T) {
	oldArgs, oldFlags, oldStdout, oldVersion := os.Args, flag.CommandLine, os.Stdout, Version
	t.Cleanup(func() {
		os.Args, flag.CommandLine, os.Stdout, Version = oldArgs, oldFlags, oldStdout, oldVersion
	})
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	os.Args = []string{"adomnia-remote", "--version"}
	flag.CommandLine = flag.NewFlagSet("adomnia-remote", flag.ContinueOnError)
	os.Stdout = writer
	Version = "test-build"

	main()

	os.Stdout = oldStdout
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("adomnia-remote test-build protocol %d\n", protocol.Version)
	if string(output) != want {
		t.Fatalf("version output = %q, want %q", output, want)
	}
}
