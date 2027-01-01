package golang

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
)

func TestCovGoValidateHitConditionAcceptsDelveForms(t *testing.T) {
	for _, value := range []string{"", "   ", "0", "123", ">= 3", "<=4", "== 5", "!=6", ">7", "< 8", "% 2", "%2", "  >= 10  "} {
		if err := validateHitCondition(value); err != nil {
			t.Errorf("validateHitCondition(%q): %v", value, err)
		}
	}
	for _, value := range []string{"abc", ">=", "1.5", "-1", "+1", "=> 2", "% x", ">= -1", "1\n2"} {
		if err := validateHitCondition(value); err == nil || !strings.Contains(err.Error(), "hit count") {
			t.Errorf("validateHitCondition(%q) error = %v", value, err)
		}
	}
	if err := validateHitCondition("  nope  "); err == nil || strings.Contains(err.Error(), "  nope  ") {
		t.Fatalf("error does not use the trimmed value: %v", err)
	}
}

func TestCovGoNormalizeBreakpointsValidatesAndDelegates(t *testing.T) {
	values := []dap.Breakpoint{
		{Line: 2, Condition: " first ", HitCondition: ">= 2", LogMessage: " message "},
		{Line: 1, HitCondition: "% 3"},
		{Line: 2, Condition: " last "},
		{Line: 0, Condition: "discarded"},
	}
	got, err := NormalizeBreakpoints(values)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Line != 1 || got[0].HitCondition != "% 3" || got[1].Line != 2 || got[1].Condition != "last" {
		t.Fatalf("normalized breakpoints = %+v", got)
	}
	if values[0].Condition != " first " || values[2].Condition != " last " {
		t.Fatal("normalization mutated the caller's breakpoints")
	}
}

func TestCovGoNormalizeBreakpointsRejectsInvalidHitConditions(t *testing.T) {
	for _, line := range []int{0, 4} {
		got, err := NormalizeBreakpoints([]dap.Breakpoint{{Line: line, HitCondition: "sometimes"}})
		if err == nil || got != nil || !strings.Contains(err.Error(), "hit count") {
			t.Fatalf("line %d result = %+v, %v", line, got, err)
		}
	}
	if _, err := NormalizeBreakpoints([]dap.Breakpoint{{Line: 4, Condition: strings.Repeat("x", 1001)}}); err == nil || !strings.Contains(err.Error(), "line 4") {
		t.Fatalf("delegated normalization error = %v", err)
	}
}

func TestCovGoNormalizeFunctionBreakpointsValidatesAndDelegates(t *testing.T) {
	settings := dap.FunctionBreakpointSettings{
		StopOnPanic: true,
		Functions: []dap.FunctionBreakpoint{
			{Name: " main.main ", Condition: " ready ", HitCondition: ">= 2"},
			{Name: "main.main", Condition: "duplicate"},
			{Name: " "},
			{Name: "pkg.Work", HitCondition: "% 4"},
		},
	}
	got, err := NormalizeFunctionBreakpoints(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !got.StopOnPanic || len(got.Functions) != 2 {
		t.Fatalf("normalized settings = %+v", got)
	}
	if got.Functions[0].Name != "main.main" || got.Functions[0].Condition != "ready" || got.Functions[0].HitCondition != ">= 2" || got.Functions[1].Name != "pkg.Work" {
		t.Fatalf("normalized functions = %+v", got.Functions)
	}
	if settings.Functions[0].Name != " main.main " {
		t.Fatal("normalization mutated the caller's settings")
	}
}

func TestCovGoNormalizeFunctionBreakpointsRejectsInvalidInputs(t *testing.T) {
	settings := dap.FunctionBreakpointSettings{StopOnPanic: true, Functions: []dap.FunctionBreakpoint{{Name: "main.main", HitCondition: "often"}}}
	got, err := NormalizeFunctionBreakpoints(settings)
	if err == nil || got.StopOnPanic || got.Functions != nil || !strings.Contains(err.Error(), "hit count") {
		t.Fatalf("invalid hit condition result = %+v, %v", got, err)
	}
	settings.Functions = []dap.FunctionBreakpoint{{Name: strings.Repeat("x", 301)}}
	if _, err := NormalizeFunctionBreakpoints(settings); err == nil || !strings.Contains(err.Error(), "function name not valid") {
		t.Fatalf("delegated normalization error = %v", err)
	}
}
