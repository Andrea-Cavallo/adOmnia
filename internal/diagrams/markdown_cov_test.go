package diagrams

import "testing"

func TestFromMarkdownCovGroupsRelationsAndMermaid(t *testing.T) {
	markdown := "# Order Platform\n\n## Services\n\n- **Orders API** (Go): handles orders\n- Payments API\n- Orders API\n\n## Data\n\n- Orders API\n- PostgreSQL database\n\nOrders API -> Payments API: calls\nPayments API -.->|events| Orders API\nOrders API => Database\n\n```mermaid\nflowchart LR\n  A[Client] --> B{Decision}\n  B -->|yes| C[(Database)]\n  D((Circle)) --> A\n```\n"
	bp, err := FromMarkdown(markdown)
	if err != nil {
		t.Fatal(err)
	}
	if bp.Name != "Order Platform" || len(bp.Nodes) == 0 || len(bp.Links) == 0 {
		t.Fatalf("blueprint = %+v", bp)
	}
	// Validate accepts the generated blueprint.
	if err := Validate(&bp); err != nil {
		t.Fatalf("generated blueprint invalid: %v", err)
	}
	// Re-annotating a known component under a new section calls setParent.
	var orders Node
	for _, node := range bp.Nodes {
		if node.Label == "Orders API" {
			orders = node
		}
	}
	if orders.Key == "" || orders.Parent == "" {
		t.Fatalf("Orders API node = %+v", orders)
	}
	// Invalid markdown yields a clear error.
	if _, err := FromMarkdown("just some prose without structure"); err == nil {
		t.Fatal("empty markdown should fail")
	}
	// Over-limit markdown is rejected before parsing.
	huge := make([]byte, MaxMarkdownBytes+1)
	for i := range huge {
		huge[i] = 'a'
	}
	if _, err := FromMarkdown(string(huge)); err == nil {
		t.Fatal("oversized markdown should fail")
	}
	// A sequence-only mermaid block produces a sequence diagram.
	sequence, err := FromMarkdown("```mermaid\nsequenceDiagram\n  Alice->>Bob: hello\n  Bob-->>Alice: hi\n```\n")
	if err != nil || sequence.Sequence == "" {
		t.Fatalf("sequence = %+v err=%v", sequence, err)
	}
}
