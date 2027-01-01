// Command adomnia-remote serves Code Studio over an SSH stdio channel.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// Version is injected by the release build.
var Version = "dev"

func main() {
	if filepath.Base(os.Args[0]) == commandName {
		os.Exit(command(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	showVersion := flag.Bool("version", false, "print helper and protocol versions")
	flag.Parse()
	if *showVersion {
		fmt.Printf("adomnia-remote %s protocol %d\n", Version, protocol.Version)
		return
	}
	log.SetOutput(os.Stderr)
	// A dropped connection must reach Serve as a write error, so it stops its processes, instead of
	// killing the helper with SIGPIPE. Notify, not Ignore: children would inherit an ignored signal.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	toolchains := ""
	if home, err := os.UserHomeDir(); err == nil {
		toolchains = filepath.Join(home, ".adomnia-server", "toolchains")
		if err := linkCommand(filepath.Join(home, ".adomnia-server")); err != nil {
			log.Printf("the adomnia command of this server was not updated: %v", err)
		}
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
	if err := remotessh.Serve(endOnSignal(os.Stdin, stop), closable(os.Stdout), Version, toolchains); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

// closable lets Serve give up a write that the dead connection never takes: closing stdout does not unblock it.
func closable(output io.Writer) io.WriteCloser {
	reader, writer := io.Pipe()
	go func() {
		_, err := io.Copy(output, reader)
		_ = reader.CloseWithError(err) // the next write of Serve fails with it; never fails
	}()
	return writer
}

// endOnSignal makes a signal look like the end of the connection, so Serve stops the runs and terminals it
// started instead of leaving them on the server. The pipe is needed because closing stdin does not unblock a read.
func endOnSignal(input io.Reader, stop <-chan os.Signal) io.ReadCloser {
	reader, writer := io.Pipe()
	go func() {
		_, err := io.Copy(writer, input)
		_ = writer.CloseWithError(err) // nil becomes EOF; never fails
	}()
	go func() {
		<-stop
		_ = writer.Close() // never fails
	}()
	return reader
}
