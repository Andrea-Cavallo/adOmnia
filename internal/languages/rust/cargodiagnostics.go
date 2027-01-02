package rust

import (
	"encoding/json/v2"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

// cargoDiagnostic è il messaggio JSON di cargo con `--message-format=json-diagnostic-rendered-ansi`:
// il campo `rendered` conserva il testo colorato per la console, i campi strutturati alimentano il
// diagnostico. Le altre ragioni (compiler-artifact, build-finished) non sono diagnostici.
type cargoDiagnostic struct {
	Reason  string `json:"reason"`
	Message struct {
		Code *struct {
			Code string `json:"code"`
		} `json:"code"`
		Level    string       `json:"level"`
		Message  string       `json:"message"`
		Spans    []cargoSpan  `json:"spans"`
		Children []cargoChild `json:"children"`
		Rendered string       `json:"rendered"`
	} `json:"message"`
}

type cargoSpan struct {
	FileName    string `json:"file_name"`
	LineStart   int    `json:"line_start"`
	ColumnStart int    `json:"column_start"`
	LineEnd     int    `json:"line_end"`
	ColumnEnd   int    `json:"column_end"`
	IsPrimary   bool   `json:"is_primary"`
	// Applicability dice se la sostituzione suggerita si può applicare da sola (MachineApplicable).
	Applicability string `json:"suggestion_applicability"`
}

type cargoChild struct {
	Level   string      `json:"level"`
	Message string      `json:"message"`
	Spans   []cargoSpan `json:"spans"`
}

// cargoDiagnosticFromLine interpreta una riga dell'output JSON di cargo e restituisce il
// diagnostico in forma neutra (RS-3.3). Le righe non-JSON o non `compiler-message` vengono
// ignorate, mai parsate dal colore.
func cargoDiagnosticFromLine(line string) (run.Diagnostic, bool) {
	var message cargoDiagnostic
	if err := json.Unmarshal([]byte(line), &message); err != nil {
		return run.Diagnostic{}, false
	}
	return message.diagnostic()
}

func (message cargoDiagnostic) diagnostic() (run.Diagnostic, bool) {
	severity := map[string]int{"error": 1, "warning": 2, "note": 3, "help": 4}[message.Message.Level]
	if message.Reason != "compiler-message" || severity == 0 {
		return run.Diagnostic{}, false
	}
	diagnostic := run.Diagnostic{Severity: severity, Message: message.Message.Message, Source: "cargo"}
	if message.Message.Code != nil {
		diagnostic.Code = message.Message.Code.Code
	}
	if span, located := message.primarySpan(); located {
		diagnostic.File, diagnostic.Line, diagnostic.Column = span.FileName, span.LineStart, span.ColumnStart
	}
	for _, child := range message.Message.Children {
		if child.Level == "help" && diagnostic.Help == "" {
			diagnostic.Help = child.Message
		}
	}
	return diagnostic, true
}

func (message cargoDiagnostic) primarySpan() (cargoSpan, bool) {
	for _, span := range message.Message.Spans {
		if span.IsPrimary {
			return span, true
		}
	}
	return cargoSpan{}, false
}

// cargoConsoleLine riscrive per la console i messaggi JSON di cargo: i diagnostici diventano il
// testo `rendered` (lo stesso che stampa cargo, con i colori ANSI), gli altri messaggi di cargo
// (artefatti, build script, fine build) spariscono; ogni altra riga — l'output del programma, anche
// se è JSON — passa intatta.
func cargoConsoleLine(line string) (string, bool) {
	if len(line) == 0 || line[0] != '{' {
		return "", false
	}
	var message cargoDiagnostic
	if err := json.Unmarshal([]byte(line), &message); err != nil {
		return "", false
	}
	switch message.Reason {
	case "compiler-message":
		if message.Message.Rendered != "" {
			return message.Message.Rendered, true
		}
		// `rendered` può essere vuoto: senza fallback la riga sparisce senza lasciare traccia.
		if message.Message.Message != "" {
			return message.Message.Message, true
		}
		return "", true
	case "compiler-artifact", "build-script-executed", "build-finished":
		return "", true
	}
	return "", false
}
