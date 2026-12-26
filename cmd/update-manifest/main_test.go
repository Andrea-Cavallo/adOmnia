package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeygen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")
	if err := run([]string{"-keygen", dir}, ""); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "update-signing-key.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if key, err := base64.StdEncoding.DecodeString(string(raw)); err != nil || len(key) != ed25519.PrivateKeySize {
		t.Fatalf("bad private key: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "update-public-key.txt")); err != nil {
		t.Fatal(err)
	}
	// Never overwrites an existing key.
	if err := run([]string{"-keygen", dir}, ""); err == nil {
		t.Fatal("second keygen overwrote the key")
	}
}

func TestSignErrors(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(private)
	write := func(dir string, names ...string) {
		for _, name := range names {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	all := []string{"adomnia-1.0.0-windows-amd64-update.zip", "adomnia-1.0.0-linux-amd64-update.zip", "adomnia-1.0.0-macos-universal-update.zip"}

	cases := []struct {
		name  string
		args  []string
		key   string
		files []string
		want  string
	}{
		{"unknown flag", []string{"-nope"}, key, nil, "flag provided but not defined"},
		{"missing key", nil, "", nil, "must be an Ed25519 private key"},
		{"short key", nil, base64.StdEncoding.EncodeToString([]byte("short")), nil, "must be an Ed25519 private key"},
		{"unknown platform", nil, key, []string{"adomnia-1.0.0-freebsd-amd64-update.zip"}, "unknown update platform"},
		{"missing platform", nil, key, all[:2], "need all three platform update packages"},
		// The GTK4 package does not stand in for the GTK3 one older clients read.
		{"gtk4 is not linux", nil, key, []string{all[0], all[2], "adomnia-1.0.0-linux-amd64-gtk4-update.zip"}, "need all three platform update packages"},
		{"gtk4 is extra", nil, key, append(append([]string{}, all...), "adomnia-1.0.0-linux-amd64-gtk4-update.zip"), "does not match the app publisher identity"},
		// A random key is not the publisher key the app trusts: the manifest is built, then refused.
		{"foreign key", nil, key, all, "does not match the app publisher identity"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write(dir, tc.files...)
			err := run(append([]string{"-dir", dir, "-version", "v1.0.0"}, tc.args...), tc.key)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err %v, want %q", err, tc.want)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "update-manifest.json")); statErr == nil {
				t.Fatal("manifest written despite the error")
			}
		})
	}
}
