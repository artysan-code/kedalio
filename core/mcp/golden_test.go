package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tools/list each kind of caller sees is pinned byte for byte in testdata/: the policy mechanism (scopes, the
// composed policies) is built from the tools' own declarations, and this is what proves a refactor of it changed no
// client's list. Regenerate on purpose with KEDALIO_GOLDEN=update, and read the diff.
func goldenList(t *testing.T, s *sdk.ClientSession) []byte {
	t.Helper()
	res, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(res.Tools, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("KEDALIO_GOLDEN") == "update" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s changed: the tools/list of this caller is not what it was (KEDALIO_GOLDEN=update to accept)", name)
	}
}

func TestToolsListGolden(t *testing.T) {
	r, web, local, up := cloudRig(t)
	_, token, _ := cloudTokenRig(t)
	checkGolden(t, "tools_list_cloud.golden.json", goldenList(t, token))
	checkGolden(t, "tools_list_local.golden.json", goldenList(t, web))
	checkGolden(t, "tools_list_local.golden.json", goldenList(t, local))
	checkGolden(t, "tools_list_upkeep.golden.json", goldenList(t, up))
	checkGolden(t, "tools_list_owner.golden.json", goldenList(t, r.session(t)))
}
