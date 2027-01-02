package client

import (
	"bufio"
	"cmp"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

const (
	maxImportFile = 8 << 20
	puttySessions = `\software\simontatham\putty\sessions\`
)

// FindImports lists the SSH sessions of PuTTY and MobaXterm that are not saved yet: the ones of this computer, or
// the ones of an exported file (.reg, .ini, .mxtsessions). Passwords and keys are never read: PuTTY keys have a
// format of their own.
func (s *Store) FindImports(file string) ([]Profile, error) {
	var found []Profile
	if file != "" {
		sessions, err := importFile(file)
		if err != nil {
			return nil, err
		}
		if len(sessions) == 0 {
			return nil, errors.New("no SSH sessions of PuTTY or MobaXterm in this file")
		}
		found = sessions
	} else {
		found = installedPuTTY()
		for _, path := range mobaFiles() {
			sessions, err := importFile(path)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
			found = append(found, sessions...)
		}
	}
	known, err := s.Profiles()
	if err != nil {
		return nil, err
	}
	fresh := []Profile{}
	for _, p := range found {
		same := func(o Profile) bool { return p.sameTarget(o) }
		if p.Validate() == nil && !slices.ContainsFunc(known, same) && !slices.ContainsFunc(fresh, same) {
			fresh = append(fresh, p)
		}
	}
	return fresh, nil
}

func mobaFiles() []string {
	var files []string
	if config, err := os.UserConfigDir(); err == nil {
		files = append(files, filepath.Join(config, "MobaXterm", "MobaXterm.ini"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		files = append(files, filepath.Join(home, "Documents", "MobaXterm", "MobaXterm.ini"))
	}
	return files
}

func importFile(path string) ([]Profile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxImportFile {
		return nil, errors.New("this is not a file of PuTTY or MobaXterm sessions")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseSessions(decodeText(data)), nil
}

// decodeText reads what Windows programs write: UTF-16 with a mark, UTF-8, or Windows-1252.
func decodeText(data []byte) string {
	if len(data) >= 2 && (data[0] == 0xff && data[1] == 0xfe || data[0] == 0xfe && data[1] == 0xff) {
		if text, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(data); err == nil {
			return string(text)
		}
	}
	if utf8.Valid(data) {
		return strings.TrimPrefix(string(data), "\ufeff")
	}
	text, _ := charmap.Windows1252.NewDecoder().Bytes(data) // every byte has a meaning
	return string(text)
}

// parseSessions reads the sections of a registry export of PuTTY and the bookmarks of MobaXterm.
func parseSessions(text string) []Profile {
	var found []Profile
	putty, name, group, bookmarks := map[string]string{}, "", "", false
	flush := func() {
		if p, ok := puttyProfile(name, putty); ok {
			found = append(found, p)
		}
		putty, name = map[string]string{}, ""
	}
	lines := bufio.NewScanner(strings.NewReader(text))
	lines.Buffer(nil, maxImportFile)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if section, ok := strings.CutPrefix(line, "["); ok {
			flush()
			section = strings.TrimSuffix(section, "]")
			if i := strings.Index(strings.ToLower(section), puttySessions); i >= 0 {
				name = section[i+len(puttySessions):]
			}
			group, bookmarks = "", section == "Bookmarks" || strings.HasPrefix(section, "Bookmarks_")
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		switch {
		case !ok:
		case name != "":
			putty[strings.Trim(key, `"`)] = registryValue(value)
		case bookmarks && key == "SubRep":
			group = strings.ReplaceAll(value, `\`, "/")
		case bookmarks:
			if p, ok := mobaProfile(key, value); ok {
				p.Group = group
				found = append(found, p)
			}
		}
	}
	flush()
	return found
}

func registryValue(value string) string {
	if number, ok := strings.CutPrefix(value, "dword:"); ok {
		n, _ := strconv.ParseUint(number, 16, 32) // 0 is no port
		return strconv.FormatUint(n, 10)
	}
	return strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(strings.TrimSuffix(strings.TrimPrefix(value, `"`), `"`))
}

// puttyProfile reads the settings of a session; name is percent-encoded.
func puttyProfile(name string, settings map[string]string) (Profile, bool) {
	host := strings.TrimSpace(settings["HostName"])
	if name == "" || host == "" || settings["Protocol"] != "ssh" {
		return Profile{}, false
	}
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decodeText([]byte(decoded))
	}
	user := settings["UserName"]
	if i := strings.LastIndex(host, "@"); i >= 0 {
		user, host = host[:i], host[i+1:]
	}
	return Profile{Name: name, Host: host, User: user, Port: importedPort(settings["PortNumber"])}, true
}

// mobaProfile reads name=#icon#type%host%port%user%…; type 0 is SSH.
func mobaProfile(name, value string) (Profile, bool) {
	fields := strings.Split(value, "%")
	kind := strings.Split(fields[0], "#")
	if len(kind) < 3 || kind[2] != "0" || len(fields) < 4 || fields[1] == "" {
		return Profile{}, false
	}
	user := fields[3]
	if strings.ContainsAny(user, "<[") { // the default user, or a saved credential
		user = ""
	}
	return Profile{Name: strings.TrimSpace(name), Host: fields[1], User: user, Port: importedPort(fields[2])}, true
}

// importedPort leaves the usual port to the configuration of ssh.
func importedPort(text string) int {
	port, err := strconv.Atoi(cmp.Or(text, "22"))
	if err != nil || port == 22 {
		return 0
	}
	return port
}
