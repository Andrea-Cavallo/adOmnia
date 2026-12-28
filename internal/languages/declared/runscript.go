package declared

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// writeRunScript writes a script that runs the commands in order and stops at the first failure, so
// building and running stay one process in the Run console and its exit code is the program's.
// The shell is the system's own (cmd.exe or sh): nothing to install.
func writeRunScript(directory string, commands [][]string) (executable string, arguments []string, err error) {
	name, content := "run.sh", shellScript(commands)
	if runtime.GOOS == "windows" {
		if content, err = batchScript(commands); err != nil {
			return "", nil, err
		}
		name = "run.cmd"
	}
	script := filepath.Join(directory, name)
	if err := os.WriteFile(script, []byte(content), 0o600); err != nil {
		return "", nil, fmt.Errorf("could not write the build script: %w", err)
	}
	if runtime.GOOS == "windows" {
		return script, nil, nil
	}
	return "/bin/sh", []string{script}, nil
}

func shellScript(commands [][]string) string {
	lines := []string{"set -e"}
	for index, command := range commands {
		quoted := make([]string, len(command))
		for i, word := range command {
			quoted[i] = "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
		}
		line := strings.Join(quoted, " ")
		if index == len(commands)-1 {
			line = "exec " + line
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n") + "\n"
}

// unsafeBatchCharacters cannot be quoted safely for cmd.exe: a double quote
// ends the quoted word, and a line break ends the command.
const unsafeBatchCharacters = "\"\r\n"

// batchWordEscaper doubles % (no variable expansion) and drops any double
// quote left: batchScript refuses them first, this only backs that check up.
var batchWordEscaper = strings.NewReplacer("%", "%%", `"`, "")

func batchScript(commands [][]string) (string, error) {
	lines := []string{"@echo off"}
	body := make([]string, 0, len(commands))
	for _, command := range commands {
		quoted := make([]string, len(command))
		for i, word := range command {
			if strings.ContainsAny(word, unsafeBatchCharacters) {
				return "", fmt.Errorf("a command argument contains a double quote or a line break, which Windows cannot run safely: %q", word)
			}
			quoted[i] = `"` + batchWordEscaper.Replace(word) + `"`
		}
		line := strings.Join(quoted, " ")
		if extension := strings.ToLower(filepath.Ext(command[0])); extension == ".cmd" || extension == ".bat" {
			line = "call " + line // without call, a nested batch file never comes back
		}
		// On its own line: %errorlevel% is expanded when the line is read.
		body = append(body, line, `if not "%errorlevel%"=="0" exit /b %errorlevel%`)
	}
	if strings.ContainsFunc(strings.Join(body, ""), func(r rune) bool { return r > 127 }) {
		lines = append(lines, "chcp 65001 >nul") // the paths below are UTF-8
	}
	return strings.Join(append(lines, body...), "\r\n") + "\r\n", nil
}
