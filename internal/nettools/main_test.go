package nettools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeToolEnv makes the test binary act as keytool or openssl (chosen by its file
// name), so the keystore split handler can run end to end without a JDK or OpenSSL.
const (
	fakeToolEnv     = "NETTOOLS_FAKE_TOOL"
	fakeToolFailEnv = "NETTOOLS_FAKE_TOOL_FAIL"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeToolEnv) == "1" {
		os.Exit(runFakeTool(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func runFakeTool(args []string) int {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	fail := os.Getenv(fakeToolFailEnv)
	argValue := func(flag string) string {
		for i, arg := range args {
			if arg == flag && i+1 < len(args) {
				return args[i+1]
			}
		}
		return ""
	}
	switch name {
	case "keytool":
		password, _ := os.ReadFile(argValue("-srcstorepass:file"))
		if fail == "keytool" {
			fmt.Printf("keystore password was incorrect: %s\n", password)
			return 1
		}
		alias := argValue("-srcalias")
		return writeFakeOutput(argValue("-destkeystore"), "P12 alias="+alias)
	case "openssl":
		if strings.Contains(strings.Join(args, " "), "-nokeys") {
			if fail == "openssl-cert" {
				fmt.Println("mac verify failure")
				return 1
			}
			return writeFakeOutput(argValue("-out"), "-----BEGIN CERTIFICATE-----\nFAKE\n-----END CERTIFICATE-----\n")
		}
		if fail == "openssl-key" {
			fmt.Println("no keys")
			return 1
		}
		return writeFakeOutput(argValue("-out"), "-----BEGIN PRIVATE KEY-----\nFAKE\n-----END PRIVATE KEY-----\n")
	}
	fmt.Fprintf(os.Stderr, "unknown fake tool %q\n", name)
	return 2
}

func writeFakeOutput(path, content string) int {
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		fmt.Println(err)
		return 1
	}
	return 0
}
