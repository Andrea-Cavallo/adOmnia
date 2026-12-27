package agentmode

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

const maxDeltasPerStep = 4096

type turnExecution struct {
	runtime           *TurnRuntime
	thread            Thread
	ref               ThreadRef
	request           TurnRequest
	turn              *Turn
	conversation      []Message
	systemPrompt      string
	maxSteps          int
	definitions       []ToolDefinition
	byName            map[string]ToolDefinition
	outputBytes       int
	conversationBytes int
}

func (r *TurnRuntime) execute(ctx context.Context, execution *turnExecution) error {
	definitions, byName, err := r.toolDefinitions(ctx, execution.ref)
	if err != nil {
		return err
	}
	execution.definitions = definitions
	execution.byName = byName
	execution.outputBytes = messageSize(execution.turn.Messages[0])
	execution.conversationBytes = messagesSize(execution.conversation)
	for step := 0; step < execution.maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := execution.reserveRequest(); err != nil {
			return err
		}
		calls, err := r.providerStep(ctx, execution, step)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(calls) == 0 {
			return nil
		}
		if err := execution.runToolCalls(ctx, calls); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if step == execution.maxSteps-1 {
			return ErrTurnStepLimit
		}
	}
	return ErrTurnStepLimit
}

func (r *TurnRuntime) providerStep(ctx context.Context, execution *turnExecution, step int) ([]ToolCall, error) {
	emitter := &deltaEmitter{
		runtime: r, callback: execution.request.OnDelta, ctx: ctx,
		threadID: execution.ref.ThreadID, turnID: execution.turn.ID, step: step,
	}
	request := ProviderRequest{
		ThreadID: execution.ref.ThreadID, TurnID: execution.turn.ID, Step: step, Model: execution.thread.Model,
		ConnectionID: execution.thread.ConnectionID, SystemPrompt: r.cleanText(execution.systemPrompt, maxSystemPromptBytes),
		Messages: cloneMessages(execution.conversation), Tools: cloneToolDefinitions(execution.definitions),
	}
	response, callErr := r.provider.Complete(ctx, request, emitter.emit)
	if callErr != nil {
		return nil, r.providerFailure(ctx, callErr)
	}
	streamedText, streamErr := emitter.finish()
	if streamErr != nil {
		return nil, r.providerFailure(ctx, streamErr)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return r.acceptProviderResponse(execution, response, streamedText, step)
}

func (r *TurnRuntime) acceptProviderResponse(execution *turnExecution, response ProviderResponse, streamedText string, step int) ([]ToolCall, error) {
	if err := execution.acceptUsage(response); err != nil {
		return nil, err
	}
	blocks, err := r.sanitizeBlocks(response.Blocks)
	if err != nil {
		return nil, err
	}
	if err := r.rejectForgedToolResults(blocks); err != nil {
		return nil, err
	}
	if !hasTextBlock(blocks) && streamedText != "" {
		blocks = append(blocks, ContentBlock{Type: "text", Text: streamedText})
	}
	blocks, err = normalizeToolBlocks(blocks, step)
	if err != nil {
		return nil, err
	}
	execution.addWarnings(response.Warnings)
	if len(blocks) > 0 {
		if err := execution.appendMessage(Message{Role: "assistant", Blocks: blocks}); err != nil {
			return nil, err
		}
		if text := textFromBlocks(blocks); text != "" {
			execution.turn.Text = truncateText(text, maxTextBlockBytes)
		}
	}
	if err := execution.checkTokenBudget(); err != nil {
		return nil, err
	}
	return toolCallsFromBlocks(blocks), nil
}

func (e *turnExecution) runToolCalls(ctx context.Context, calls []ToolCall) error {
	results := make([]ContentBlock, 0, len(calls))
	for index, call := range calls {
		result, toolErr := e.callTool(ctx, call)
		results = append(results, result)
		if toolErr != nil {
			for _, pending := range calls[index+1:] {
				results = append(results, ContentBlock{
					Type: toolResultBlock, ID: pending.ID, Name: pending.Name,
					Text: "Stopped before the tool ran.", IsError: true,
				})
			}
			if appendErr := e.appendToolResults(results); appendErr != nil {
				return errors.Join(toolErr, appendErr)
			}
			return toolErr
		}
	}
	return e.appendToolResults(results)
}

func (e *turnExecution) acceptUsage(response ProviderResponse) error {
	usage := response.Usage
	usage.CostCurrency = e.runtime.cleanText(usage.CostCurrency, maxCostCurrencyBytes)
	if err := validateUsage(usage); err != nil {
		return fmt.Errorf("%w: %s", ErrProviderCall, e.runtime.cleanText(err.Error(), maxErrorBytes))
	}
	combined, err := addUsage(e.turn.Usage, usage)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrProviderCall, e.runtime.cleanText(err.Error(), maxErrorBytes))
	}
	e.turn.Usage = combined
	e.turn.HasUsage = e.turn.HasUsage || response.HasUsage
	return nil
}

func (e *turnExecution) addWarnings(warnings []string) {
	for _, warning := range warnings {
		if len(e.turn.Warnings) >= 32 {
			return
		}
		clean := e.runtime.cleanText(warning, maxWarningBytes)
		if clean != "" {
			e.turn.Warnings = append(e.turn.Warnings, clean)
		}
	}
}

func (e *turnExecution) appendMessage(message Message) error {
	if len(e.turn.Messages) >= maxConversationMessages {
		return errOutputLimit
	}
	size := messageSize(message)
	if e.outputBytes+size > maxTurnOutputBytes || e.conversationBytes+size > maxConversationBytes {
		return errOutputLimit
	}
	e.outputBytes += size
	e.conversationBytes += size
	e.turn.Messages = append(e.turn.Messages, message)
	e.conversation = append(e.conversation, message)
	return nil
}

func (e *turnExecution) appendToolResults(results []ContentBlock) error {
	if len(results) == 0 {
		return nil
	}
	return e.appendMessage(Message{Role: "tool", Blocks: results})
}

func (e *turnExecution) closePendingToolUses() error {
	if len(e.turn.Messages) == 0 {
		return nil
	}
	last := e.turn.Messages[len(e.turn.Messages)-1]
	if last.Role != "assistant" {
		return nil
	}
	results := make([]ContentBlock, 0)
	for _, block := range last.Blocks {
		if block.Type != "tool_use" {
			continue
		}
		results = append(results, ContentBlock{
			Type: toolResultBlock, ID: block.ID, Name: block.Name,
			Text: "Stopped before the tool ran.", IsError: true,
		})
	}
	return e.appendToolResults(results)
}

func (e *turnExecution) checkTokenBudget() error {
	return wrapBudgetError(budgetError(budgetInput{
		prior: e.thread.Usage, extra: e.turn.Usage, tokenLimit: e.thread.BudgetTokens,
	}))
}

func (e *turnExecution) checkRequestBudget() error {
	total, err := addRequestCounts(e.thread.RequestsSent, e.turn.RequestsSent)
	if err != nil {
		return err
	}
	if e.thread.BudgetRequests > 0 && total >= e.thread.BudgetRequests {
		return wrapBudgetError(budgetError(budgetInput{
			requestLimit: e.thread.BudgetRequests, requestsSent: total,
		}))
	}
	return nil
}

func (e *turnExecution) reserveRequest() error {
	if err := e.checkTokenBudget(); err != nil {
		return err
	}
	if err := e.checkRequestBudget(); err != nil {
		return err
	}
	count, err := addRequestCounts(e.turn.RequestsSent, 1)
	if err != nil {
		return err
	}
	e.turn.RequestsSent = count
	return nil
}

func (e *turnExecution) callTool(ctx context.Context, call ToolCall) (ContentBlock, error) {
	call.Ref = e.ref
	call.TurnID = e.turn.ID
	result := ContentBlock{Type: toolResultBlock, ID: call.ID, Name: call.Name}
	if e.runtime.tools == nil {
		result.Text = "No read-only tool bridge is configured."
		result.IsError = true
		return result, ErrToolCall
	}
	if _, ok := e.byName[call.Name]; !ok {
		result.Text = "The requested read-only tool is not available."
		result.IsError = true
		return result, ErrToolCall
	}
	if err := e.checkRequestBudget(); err != nil {
		result.Text = "The tool call was not run because the thread request budget is exhausted."
		result.IsError = true
		return result, err
	}
	if e.runtime.approvalRequired(e.thread, call.Name) {
		allowed, err := e.runtime.askApproval(ctx, e.ref, e.turn.ID, call)
		if err != nil {
			result.Text = "The tool call was not approved."
			result.IsError = true
			return result, err
		}
		if !allowed {
			result.Text = "The user declined this tool call, so it did not run."
			result.IsError = true
			return result, fmt.Errorf("%w: %s", ErrApprovalDenied, call.Name)
		}
	}
	if err := ctx.Err(); err != nil {
		result.Text = "The tool call was cancelled before it ran."
		result.IsError = true
		return result, err
	}
	if err := e.reserveRequest(); err != nil {
		result.Text = "The tool call was not run because the thread budget is exhausted."
		result.IsError = true
		return result, err
	}
	toolResult, err := e.runtime.tools.CallTool(ctx, call)
	if err != nil {
		result.Text = e.runtime.cleanToolResultText(err.Error())
		result.IsError = true
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, fmt.Errorf("%w: %s", ErrToolCall, e.runtime.safeError(err))
	}
	if err := ctx.Err(); err != nil {
		result.Text = "The tool call was cancelled before its result was accepted."
		result.IsError = true
		return result, err
	}
	result.Text = e.runtime.cleanToolResultText(toolResult.Text)
	result.IsError = toolResult.IsError
	if result.IsError {
		return result, fmt.Errorf("%w: %s", ErrToolCall, e.runtime.cleanText(result.Text, maxErrorBytes))
	}
	return result, nil
}

func (r *TurnRuntime) approvalRequired(thread Thread, tool string) bool {
	if neverAutoOperation(strings.ToLower(tool)) {
		return true
	}
	if slices.Contains(thread.AllowedTools, tool) {
		return false
	}
	return thread.Mode != modeAuto
}

func (r *TurnRuntime) askApproval(ctx context.Context, ref ThreadRef, turnID string, call ToolCall) (bool, error) {
	if r.approve == nil {
		return false, fmt.Errorf("%w: no approval callback is configured", ErrApprovalDenied)
	}
	decision, err := r.approve(ctx, ApprovalRequest{
		ThreadID: ref.ThreadID, TurnID: turnID, ToolUseID: call.ID, Tool: call.Name,
		Arguments: call.Input, Reason: "Approve this read-only tool call before it runs.",
	})
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fmt.Errorf("agent approval callback: %s", r.cleanText(err.Error(), maxErrorBytes))
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if decision == ApprovalAllow {
		return true, nil
	}
	if decision == ApprovalDeny {
		return false, nil
	}
	return false, fmt.Errorf("%w: unknown approval decision", ErrApprovalDenied)
}

func (r *TurnRuntime) providerFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	message := r.cleanText(err.Error(), maxErrorBytes)
	if message == "" {
		message = "provider returned an unspecified error"
	}
	return fmt.Errorf("%w: %s", ErrProviderCall, message)
}

func (r *TurnRuntime) rejectForgedToolResults(blocks []ContentBlock) error {
	for _, block := range blocks {
		if block.Type == toolResultBlock {
			return errors.New("provider returned a forged tool result")
		}
	}
	return nil
}

func normalizeToolBlocks(blocks []ContentBlock, step int) ([]ContentBlock, error) {
	normalized := append([]ContentBlock(nil), blocks...)
	calls := 0
	for index := range normalized {
		if normalized[index].Type != "tool_use" {
			continue
		}
		calls++
		if calls > maxToolCallsPerStep {
			return nil, errOutputLimit
		}
		name, err := normalizeIdentifier(normalized[index].Name, "tool name")
		if err != nil {
			return nil, errors.New("provider returned an invalid tool name")
		}
		id := strings.TrimSpace(normalized[index].ID)
		if id == "" {
			id = fmt.Sprintf("call-%d-%d", step, index)
		}
		input := strings.TrimSpace(normalized[index].Input)
		if input == "" {
			input = "{}"
		}
		if len(input) > maxToolInputBytes || !jsonv1.Valid([]byte(input)) || !strings.HasPrefix(input, "{") {
			return nil, errors.New("provider returned invalid tool arguments")
		}
		normalized[index].Name = name
		normalized[index].ID = id
		normalized[index].Input = input
	}
	return normalized, nil
}

func toolCallsFromBlocks(blocks []ContentBlock) []ToolCall {
	calls := make([]ToolCall, 0)
	for _, block := range blocks {
		if block.Type == "tool_use" {
			calls = append(calls, ToolCall{ID: block.ID, Name: block.Name, Input: block.Input})
		}
	}
	return calls
}

func hasTextBlock(blocks []ContentBlock) bool {
	for _, block := range blocks {
		if block.Type == "text" && block.Text != "" {
			return true
		}
	}
	return false
}

func textFromBlocks(blocks []ContentBlock) string {
	var text strings.Builder
	for _, block := range blocks {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	return text.String()
}

func messagesSize(messages []Message) int {
	total := 0
	for _, message := range messages {
		total += messageSize(message)
	}
	return total
}

func cloneMessages(messages []Message) []Message {
	out := make([]Message, len(messages))
	for index, message := range messages {
		out[index].Role = message.Role
		out[index].Blocks = append([]ContentBlock(nil), message.Blocks...)
	}
	return out
}

func cloneToolDefinitions(definitions []ToolDefinition) []ToolDefinition {
	return append([]ToolDefinition(nil), definitions...)
}

type deltaEmitter struct {
	runtime  *TurnRuntime
	callback DeltaCallback
	ctx      context.Context
	threadID string
	turnID   string
	step     int

	mu     sync.Mutex
	err    error
	deltas int
	text   strings.Builder
}

func (e *deltaEmitter) emit(delta StreamDelta) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.err != nil {
		return e.err
	}
	if err := e.ctx.Err(); err != nil {
		e.err = err
		return err
	}
	if e.deltas >= maxDeltasPerStep {
		e.err = errOutputLimit
		return e.err
	}
	clean := StreamDelta{
		ThreadID: e.threadID, TurnID: e.turnID, Step: e.step, Index: delta.Index,
		Type:      strings.TrimSpace(e.runtime.cleanText(delta.Type, maxBlockTypeBytes)),
		Text:      e.runtime.cleanText(delta.Text, maxDeltaBytes),
		ID:        e.runtime.cleanText(delta.ID, maxBlockIDBytes),
		Name:      e.runtime.cleanText(delta.Name, maxBlockNameBytes),
		Input:     e.runtime.cleanText(delta.Input, maxToolInputBytes),
		Signature: e.runtime.cleanText(delta.Signature, maxSignatureBytes),
	}
	if (clean.Type == "" || clean.Type == "text") && clean.Text != "" {
		if e.text.Len()+len(clean.Text) > maxTextBlockBytes {
			e.err = errOutputLimit
			return e.err
		}
		e.text.WriteString(clean.Text)
	}
	e.deltas++
	if e.callback != nil {
		// Stream adapters may decode on a worker. Serialize callbacks and keep
		// the collector consistent without starting a runtime-owned goroutine.
		if err := e.callback(clean); err != nil {
			e.err = err
			return err
		}
	}
	return nil
}

func (e *deltaEmitter) finish() (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.text.String(), e.err
}
