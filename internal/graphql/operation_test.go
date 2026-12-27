package graphql

import "testing"

func TestOperationKind(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{name: "query", body: `{"query":"query Viewer { viewer { id } }"}`, want: "query"},
		{name: "subscription", body: `{"query":"subscription Viewer { viewer { id } }"}`, want: "subscription"},
		{name: "selected operation", body: `{"query":"query A { a } subscription B { b }","operationName":"B"}`, want: "subscription"},
		{name: "ambiguous", body: `{"query":"query A { a } query B { b }"}`, want: ""},
		{name: "raw document", body: `mutation Save { save }`, want: "mutation"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := OperationKind(test.body); got != test.want {
				t.Fatalf("OperationKind() = %q, want %q", got, test.want)
			}
		})
	}
}
