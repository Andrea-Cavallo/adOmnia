package client

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/unicode"
)

func importText(t *testing.T, s *Store, name string, data []byte) []Profile {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	found, err := s.FindImports(path)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestImportPuTTYExport(t *testing.T) {
	text := "Windows Registry Editor Version 5.00\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\Default%20Settings]\r\n\"HostName\"=\"\"\r\n\"Protocol\"=\"ssh\"\r\n" +
		"[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\My%20web]\r\n\"HostName\"=\"dev@10.0.0.5\"\r\n\"Protocol\"=\"ssh\"\r\n\"PortNumber\"=dword:000008ae\r\n\"PublicKeyFile\"=\"C:\\\\k.ppk\"\r\n" +
		"[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\serial]\r\n\"HostName\"=\"x\"\r\n\"Protocol\"=\"serial\"\r\n" +
		"[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\evil]\r\n\"HostName\"=\"-oProxyCommand=calc\"\r\n\"Protocol\"=\"ssh\"\r\n"
	data, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	s := NewStore(t.TempDir())
	found := importText(t, s, "putty.reg", data)
	if len(found) != 1 {
		t.Fatalf("%+v", found)
	}
	if p := found[0]; p.Name != "My web" || p.Host != "10.0.0.5" || p.User != "dev" || p.Port != 2222 || p.IdentityFile != "" {
		t.Errorf("%+v", p)
	}
	if _, err := s.SaveProfile(found[0]); err != nil {
		t.Fatal(err)
	}
	if again := importText(t, s, "putty.reg", data); len(again) != 0 {
		t.Errorf("already saved, offered again: %+v", again)
	}
}

func TestImportMobaXterm(t *testing.T) {
	text := "[Misc]\r\na=#109#0%no%22%no%\r\n[Bookmarks]\r\nSubRep=\r\nImgNum=42\r\nbastion=#109#0%gw.example.com%22%<default>%%-1\r\n" +
		"[Bookmarks_1]\r\nSubRep=Clienti\\Citt\xe0\r\nImgNum=41\r\ndb = #109#0%10.1.1.1%2200%root%%-1%-1\r\ndesktop=#91#4%10.1.1.2%3389%admin%0\r\n"
	found := importText(t, NewStore(t.TempDir()), "x.mxtsessions", []byte(text))
	if len(found) != 2 {
		t.Fatalf("%+v", found)
	}
	if p := found[0]; p.Name != "bastion" || p.Host != "gw.example.com" || p.User != "" || p.Port != 0 || p.Group != "" {
		t.Errorf("%+v", p)
	}
	if p := found[1]; p.Name != "db" || p.User != "root" || p.Port != 2200 || p.Group != "Clienti/Città" {
		t.Errorf("%+v", p)
	}
}
