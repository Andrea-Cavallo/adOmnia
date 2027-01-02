package sshstudio

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/terminal"
)

// folderCommand lists the shells of this connection: processes with a terminal and the same parent as this
// command. Fields after the name in /proc/<pid>/stat: 2 parent, 5 terminal, 20 start time. "exec" keeps the
// parent, whatever the login shell is.
const folderCommand = `exec sh -c 'for d in /proc/[0-9]*; do read -r l 2>/dev/null <$d/stat || continue; set -- ${l##*) }; ` +
	`if [ "$2" = "$PPID" ] && [ "$5" != 0 ]; then echo "${20} ${d#/proc/} $(readlink $d/cwd)"; fi; done 2>/dev/null; echo @@'`

// TerminalFolder is the folder where the shell of a terminal is now.
// ponytail: the shell, not a program started inside it (sudo -i, tmux); those need support on the server.
func (m *Manager) TerminalFolder(id, terminalID string) (string, error) {
	l, err := m.full(id)
	if err != nil {
		return "", err
	}
	l.shellM.Lock() // no shell starts between the two lists
	defer l.shellM.Unlock()
	i := slices.IndexFunc(l.shells, func(s *remoteShell) bool { return s.id == terminal.TerminalID(terminalID) })
	if i < 0 {
		return "", errors.New("this terminal is closed")
	}
	text, err := m.output(id, folderCommand)
	if err != nil {
		return "", err
	}
	folders := parseFolders(text)
	if len(folders) != len(l.shells) || folders[i] == "" {
		return "", errors.New("the folder of the terminal is known only on Linux servers with OpenSSH")
	}
	return folders[i], nil
}

// parseFolders returns the folders from the oldest shell to the newest.
func parseFolders(text string) []string {
	type shell struct {
		start, pid int
		folder     string
	}
	var shells []shell
	for line := range strings.Lines(text) {
		parts := strings.SplitN(strings.TrimRight(line, "\r\n"), " ", 3)
		if len(parts) != 3 {
			continue
		}
		start, startErr := strconv.Atoi(parts[0])
		pid, pidErr := strconv.Atoi(parts[1])
		if startErr == nil && pidErr == nil {
			shells = append(shells, shell{start, pid, strings.TrimSuffix(parts[2], " (deleted)")})
		}
	}
	slices.SortFunc(shells, func(a, b shell) int { return cmp.Or(a.start-b.start, a.pid-b.pid) })
	folders := make([]string, len(shells))
	for i, s := range shells {
		folders[i] = s.folder
	}
	return folders
}
