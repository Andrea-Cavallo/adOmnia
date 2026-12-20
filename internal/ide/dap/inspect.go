package dap

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// call esegue una richiesta DAP su una sessione ancora aperta. Con una sessione figlia attiva
// (startDebugging) la richiesta va alla connessione che controlla il programma: il target reale non
// è quello della connessione principale.
func (m *DebugManager) call(id DebugSessionID, command string, arguments, result any) error {
	session, err := m.get(id)
	if err != nil {
		return err
	}
	client := session.activeClient()
	if client == nil {
		return fmt.Errorf("the debugger is still starting")
	}
	ctx, cancel := context.WithTimeout(context.Background(), debugRequestTimeout)
	defer cancel()
	return client.Call(ctx, command, arguments, result)
}

// activeClient è la connessione che controlla il programma: la figlia attiva, altrimenti quella
// principale dell'adapter.
func (session *debugger) activeClient() *Client {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.active != nil && session.active.client != nil {
		return session.active.client
	}
	return session.client
}

// connections elenca le connessioni vive, la figlia attiva per prima: i breakpoint vanno inviate a
// tutte, perché il target può vivere in una figlia e l'adapter principale risponde "provvisorio".
func (session *debugger) connections() []*Client {
	session.mu.Lock()
	defer session.mu.Unlock()
	clients := make([]*Client, 0, 1+len(session.children))
	if session.active != nil && session.active.client != nil {
		clients = append(clients, session.active.client)
	}
	for _, child := range session.children {
		if child.client != nil && child != session.active {
			clients = append(clients, child.client)
		}
	}
	if session.client != nil {
		clients = append(clients, session.client)
	}
	return clients
}

// Step esegue continue, pause, next, stepIn o stepOut sul thread indicato.
func (m *DebugManager) Step(id DebugSessionID, action string, threadID int) error {
	commands := map[string]string{"continue": "continue", "pause": "pause", "next": "next", "stepIn": "stepIn", "stepOut": "stepOut"}
	command, ok := commands[action]
	if !ok {
		return fmt.Errorf("unsupported debug action")
	}
	if action == "pause" {
		return m.call(id, command, map[string]any{"threadId": threadID}, nil)
	}
	session, err := m.get(id)
	if err != nil {
		return err
	}
	// Running va impostato prima della richiesta: l'evento "stopped" può arrivare prima della risposta e
	// deve vincere lui, altrimenti un programma già fermo resterebbe "running".
	session.mu.Lock()
	previousState, previousReason := session.info.State, session.info.StopReason
	session.info.State, session.info.StopReason = DebugRunning, ""
	session.mu.Unlock()
	m.publishState(session)
	if err := m.call(id, command, map[string]any{"threadId": threadID}, nil); err != nil {
		session.mu.Lock()
		if session.info.State == DebugRunning {
			session.info.State, session.info.StopReason = previousState, previousReason
		}
		session.mu.Unlock()
		m.publishState(session)
		return err
	}
	return nil
}

// Threads restituisce le goroutine del programma fermo.
func (m *DebugManager) Threads(id DebugSessionID) ([]DebugThread, error) {
	var response struct {
		Threads []DebugThread `json:"threads"`
	}
	if err := m.call(id, "threads", nil, &response); err != nil {
		return nil, err
	}
	return response.Threads, nil
}

// StackTrace restituisce i frame della goroutine, con i percorsi relativi al progetto quando possibile.
func (m *DebugManager) StackTrace(id DebugSessionID, threadID int) ([]DebugFrame, error) {
	return m.stackTrace(id, threadID, maxDebugFrames)
}

func (m *DebugManager) stackTrace(id DebugSessionID, threadID, levels int) ([]DebugFrame, error) {
	session, err := m.get(id)
	if err != nil {
		return nil, err
	}
	var response struct {
		StackFrames []struct {
			ID     int    `json:"id"`
			Name   string `json:"name"`
			Line   int    `json:"line"`
			Column int    `json:"column"`
			Source *struct {
				Path string `json:"path"`
			} `json:"source"`
			InstructionPointerReference string `json:"instructionPointerReference"`
		} `json:"stackFrames"`
	}
	if err := m.call(id, "stackTrace", map[string]any{"threadId": threadID, "startFrame": 0, "levels": levels}, &response); err != nil {
		return nil, err
	}
	frames := make([]DebugFrame, 0, len(response.StackFrames))
	for _, frame := range response.StackFrames {
		converted := DebugFrame{ID: frame.ID, Name: frame.Name, Line: frame.Line, Column: frame.Column, InstructionPointer: frame.InstructionPointerReference}
		if frame.Source != nil {
			converted.Path = frame.Source.Path
			converted.RelativePath = filepath.ToSlash(relativeWithin(session.root, frame.Source.Path))
		}
		frames = append(frames, converted)
	}
	return frames, nil
}

// Scopes restituisce gli scope (argomenti, locali) di un frame.
func (m *DebugManager) Scopes(id DebugSessionID, frameID int) ([]DebugScope, error) {
	var response struct {
		Scopes []DebugScope `json:"scopes"`
	}
	if err := m.call(id, "scopes", map[string]any{"frameId": frameID}, &response); err != nil {
		return nil, err
	}
	return response.Scopes, nil
}

// ShowRegisters aggiunge (o toglie) lo scope "Registers" ai frame, tramite la configurazione DAP di debug adapter.

// Disassemble restituisce le istruzioni attorno a un indirizzo (DAP disassemble): before istruzioni
// prima e after dopo quella indicata, che resta marcata come corrente.
func (m *DebugManager) Disassemble(id DebugSessionID, address string, before, after int) ([]DebugInstruction, error) {
	session, err := m.get(id)
	if err != nil {
		return nil, err
	}
	address = strings.TrimSpace(address)
	if address == "" {
		return nil, fmt.Errorf("instruction address missing: the frame has no instruction pointer")
	}
	before, after = min(max(before, 0), maxDisassembly), min(max(after, 0), maxDisassembly)
	var response struct {
		Instructions []struct {
			Address          string `json:"address"`
			InstructionBytes string `json:"instructionBytes"`
			Instruction      string `json:"instruction"`
			Symbol           string `json:"symbol"`
			Location         *struct {
				Path string `json:"path"`
			} `json:"location"`
			Line int `json:"line"`
		} `json:"instructions"`
	}
	arguments := map[string]any{"memoryReference": address, "instructionOffset": -before, "instructionCount": before + after + 1, "resolveSymbols": true}
	if err := m.call(id, "disassemble", arguments, &response); err != nil {
		return nil, err
	}
	instructions := make([]DebugInstruction, 0, len(response.Instructions))
	for _, item := range response.Instructions {
		// La corrente si riconosce dall'indirizzo: debug adapter può restituire meno istruzioni prima.
		converted := DebugInstruction{Address: item.Address, Bytes: item.InstructionBytes, Instruction: item.Instruction, Symbol: item.Symbol, Line: item.Line, Current: strings.EqualFold(item.Address, address)}
		if item.Location != nil {
			converted.Path = item.Location.Path
			converted.RelativePath = filepath.ToSlash(relativeWithin(session.root, item.Location.Path))
		}
		instructions = append(instructions, converted)
	}
	return instructions, nil
}

// Variables espande un riferimento (scope o variabile composta), con un limite al numero di figli.
func (m *DebugManager) Variables(id DebugSessionID, reference int) ([]DebugVariable, error) {
	var response struct {
		Variables []DebugVariable `json:"variables"`
	}
	if err := m.call(id, "variables", map[string]any{"variablesReference": reference, "count": maxDebugVariables}, &response); err != nil {
		return nil, err
	}
	if len(response.Variables) > maxDebugVariables {
		response.Variables = response.Variables[:maxDebugVariables]
	}
	return response.Variables, nil
}

// Evaluate valuta un'espressione nel frame (watch o console); gli errori di debug adapter arrivano leggibili.
func (m *DebugManager) Evaluate(id DebugSessionID, expression string, frameID int, context string) (EvaluateResult, error) {
	expression = strings.TrimSpace(expression)
	if expression == "" {
		return EvaluateResult{}, fmt.Errorf("empty expression")
	}
	if context != "watch" && context != "repl" && context != "hover" {
		context = "watch"
	}
	arguments := map[string]any{"expression": expression, "context": context}
	session, lookupErr := m.get(id)
	if lookupErr != nil {
		return EvaluateResult{}, lookupErr
	}
	// Con js-debug il primo frame ha id 0: va incluso, o l'espressione viene valutata nello scope globale.
	if frameID > 0 || (frameID == 0 && session.spec.ZeroFrameIDs) {
		arguments["frameId"] = frameID
	}
	var response EvaluateResult
	err := m.call(id, "evaluate", arguments, &response)
	if err != nil && session.spec.RetryEvaluate != nil {
		if replacement, retry := session.spec.RetryEvaluate(expression, context, err); retry {
			arguments["expression"] = replacement
			response = EvaluateResult{}
			err = m.call(id, "evaluate", arguments, &response)
		}
	}
	if err != nil {
		if session.spec.ExplainEvaluateError != nil {
			return EvaluateResult{}, session.spec.ExplainEvaluateError(err, context)
		}
		return EvaluateResult{}, err
	}
	return response, nil
}

func (m *DebugManager) Call(id DebugSessionID, command string, arguments, result any) error {
	return m.call(id, command, arguments, result)
}

func (m *DebugManager) StackTraceLimit(id DebugSessionID, threadID, levels int) ([]DebugFrame, error) {
	return m.stackTrace(id, threadID, levels)
}

func (m *DebugManager) BuildDirectory(id DebugSessionID) (string, error) {
	session, err := m.get(id)
	if err != nil {
		return "", err
	}
	return session.buildDir, nil
}
