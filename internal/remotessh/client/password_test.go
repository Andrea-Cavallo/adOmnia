package client

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPasswordIsSealedAndBoundToTheAccount(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	p, err := s.SaveProfile(Profile{Host: "a.example.com", User: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPassword(p, "s3cret!"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Password(p); err != nil || got != "s3cret!" {
		t.Fatalf("%q, %v", got, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, passwordsFile))
	if err != nil || strings.Contains(string(data), "s3cret") {
		t.Fatalf("stored in clear: %s, %v", data, err)
	}
	moved := p
	moved.Host = "b.example.com"
	if got, err := s.Password(moved); err != nil || got != "" {
		t.Errorf("sent to another server: %q, %v", got, err)
	}
	if err := s.DeleteProfile(p.ID); err != nil {
		t.Fatal(err)
	}
	if has, err := s.HasPassword(p); err != nil || has {
		t.Errorf("still there after removing the host: %v, %v", has, err)
	}
}
