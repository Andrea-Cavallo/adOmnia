package dap

import "testing"

// An adapter that does not declare function breakpoints may never answer the request (js-debug): it is not
// sent, or every start would wait for the timeout. The client here would panic on any call.
func TestFunctionBreakpointsAreNotSentToAnAdapterWithoutThem(t *testing.T) {
	manager := &DebugManager{}
	session := &debugger{client: &Client{}}
	view := manager.sendFunctionBreakpoints(session, FunctionBreakpointSettings{Functions: []FunctionBreakpoint{{Name: "greet"}}})
	if view == nil || len(view.Functions) != 1 || view.Functions[0].Verified || view.Functions[0].Message == "" {
		t.Fatalf("view = %+v", view)
	}
}
