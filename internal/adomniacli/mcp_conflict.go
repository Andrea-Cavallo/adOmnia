package adomniacli

import (
	"fmt"
	"strings"
)

const conflictPreviewLines = 60

func (s *mcpServer) rememberFile(path string, data []byte) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	s.setSeen(path, data)
}

// setSeen records what this agent knows of a file; the caller holds filesMu.
func (s *mcpServer) setSeen(path string, data []byte) {
	if s.readFiles == nil {
		s.readFiles = map[string]string{}
	}
	s.readFiles[path] = sha256Bytes(data)
}

// fileConflict refuses to overwrite a file changed since this agent read it, and shows where the two differ.
func fileConflict(name string, current, proposed []byte) error {
	return fmt.Errorf("%s changed after you read it, probably by another agent or the user; nothing was written. "+
		"Read it again with workspace_read_file, redo your change on the current text and write once more.\n%s",
		name, differingBlock(string(current), string(proposed)))
}

// differingBlock is the span between the common first and last lines of the two texts: one block, not a
// minimal diff, which is enough to see what would be lost.
func differingBlock(current, proposed string) string {
	a, b := strings.Split(current, "\n"), strings.Split(proposed, "\n")
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	end := 0
	for end < len(a)-start && end < len(b)-start && a[len(a)-1-end] == b[len(b)-1-end] {
		end++
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- on disk\n+++ your version\n@@ line %d @@\n", start+1)
	writeBlock(&out, "-", a[start:len(a)-end])
	writeBlock(&out, "+", b[start:len(b)-end])
	return out.String()
}

func writeBlock(out *strings.Builder, prefix string, lines []string) {
	for index, line := range lines {
		if index == conflictPreviewLines {
			fmt.Fprintf(out, "%s … %d more lines\n", prefix, len(lines)-index)
			return
		}
		out.WriteString(prefix + strings.TrimSuffix(line, "\r") + "\n")
	}
}
