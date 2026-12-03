package diagnostics

import (
	"strings"
	"testing"
)

func TestSuppressRemovesOnlyNamedRules(t *testing.T) {
	diags := []Diagnostic{
		{ID: "DEP-001", Title: "dependencies"},
		{ID: "PY-001", Title: "python"},
		{ID: "DEP-001", Title: "another dependency finding"},
		{ID: "PORT-001", Title: "port"},
	}

	kept, suppressed := Suppress(diags, []string{"DEP-001"})

	if len(kept) != 2 {
		t.Fatalf("kept %d diagnostics, want 2: %+v", len(kept), kept)
	}
	if kept[0].ID != "PY-001" || kept[1].ID != "PORT-001" {
		t.Errorf("kept order = %s, %s; want the remaining rules in their original order", kept[0].ID, kept[1].ID)
	}
	// Two findings were removed; the reason is named once.
	if got := strings.Join(suppressed, ","); got != "DEP-001" {
		t.Errorf("suppressed = %q, want DEP-001 once", got)
	}
}

func TestSuppressReportsOnlyMatchedIDs(t *testing.T) {
	diags := []Diagnostic{{ID: "PY-001"}}

	kept, suppressed := Suppress(diags, []string{"GIT-001", "PY-001"})

	if len(kept) != 0 {
		t.Errorf("kept %d diagnostics, want none: %+v", len(kept), kept)
	}
	// A suppression for a rule that never fired changed nothing, so naming it
	// would suggest it had.
	if got := strings.Join(suppressed, ","); got != "PY-001" {
		t.Errorf("suppressed = %q, want only the rule that matched", got)
	}
}

func TestSuppressWithoutRequestsIsIdentity(t *testing.T) {
	diags := []Diagnostic{{ID: "PY-001"}, {ID: "GIT-001"}}

	kept, suppressed := Suppress(diags, nil)

	if len(kept) != len(diags) || len(suppressed) != 0 {
		t.Errorf("Suppress(nil) = %d kept, %d suppressed; want everything kept", len(kept), len(suppressed))
	}
}
