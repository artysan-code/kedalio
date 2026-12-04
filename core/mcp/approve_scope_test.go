package mcp

import "testing"

func TestClientsApproveCarriesTheScopeAndDefaultsToFull(t *testing.T) {
	f := &fakeApprovals{view: localView()}
	_, _, local, _ := approvalRig(t, f)
	mustCall(t, local, "clients_approve", map[string]any{"code": "AAAA-AAAA", "confirm": true, "host": "localhost", "scope": "read"})
	if f.scope != "read" {
		t.Errorf("approved with scope %q, want read", f.scope)
	}
	f.view, f.scope = localView(), ""
	mustCall(t, local, "clients_approve", map[string]any{"code": "AAAA-AAAA", "confirm": true, "host": "localhost"})
	if f.scope != "full" {
		t.Errorf("without a scope: %q, want full", f.scope)
	}
	f.view = localView()
	if _, failed := call(t, local, "clients_approve", map[string]any{"code": "AAAA-AAAA", "confirm": true, "host": "localhost", "scope": "root"}); !failed {
		t.Error("an unknown scope was accepted")
	}
}
