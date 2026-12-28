package mcp

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/activity"
	"kedalio/core/db"
)

// logRig is a rig whose server keeps an activity log in a database of its own.
func logRig(t *testing.T, r *rig, mask func(string) string) (*activity.Log, *sql.DB) {
	t.Helper()
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	l, err := activity.New(ctx, d, mask, r.srv.questionSecret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close(); d.Close() })
	r.srv.cfg.Activity = l
	return l, d
}

func rows(t *testing.T, d *sql.DB, where string) int {
	t.Helper()
	var n int
	if err := d.QueryRow("select count(*) from activity where " + where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEveryCallIsARowAndNeverHoldsAnArgument(t *testing.T) {
	const marker = "ZQXMARK9f3a"
	r := newOpsRig(t)
	l, d := logRig(t, r, nil)
	s := r.session(t)
	mustCall(t, s, "settings_set", map[string]any{"key": "activity", "value": map[string]any{"questions": false}})
	calls := 1
	step := func(name string, args map[string]any) {
		t.Helper()
		call(t, s, name, args)
		calls++
	}
	step("memory_write", map[string]any{"op": "write", "path": "notes/a.md", "body": "# A\n\nbody " + marker + "\n", "base_rev": 0})
	step("memory_read", map[string]any{"path": "notes/a.md"})
	step("memory_write", map[string]any{"op": "edit", "path": "notes/a.md", "find": marker, "replace": marker + "2", "base_rev": 1})
	step("memory_write", map[string]any{"op": "append", "where": "diary", "text": "line " + marker})
	step("memory_write", map[string]any{"op": "remember", "text": "fact " + marker, "about": marker})
	step("memory_recall", map[string]any{"query": "wxyz" + marker})
	step("memory_recall", map[string]any{"mode": "search", "query": "wxyz" + marker})
	step("memory_list", map[string]any{"what": marker})                // refused by the schema
	step("memory_write", map[string]any{"op": marker, "body": marker}) // refused by the schema
	step("tasks_save", map[string]any{"title": "task " + marker})
	l.Flush()
	if n := rows(t, d, "1"); n != calls {
		t.Fatalf("%d rows for %d calls", n, calls)
	}
	var all string
	if err := d.QueryRow(`select group_concat(at || '|' || by || '|' || tool || '|' || op || '|' || paths || '|' || outcome || '|' || ms || '|' || coalesce(question, ''), char(10)) from activity`).Scan(&all); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(all, marker) || strings.Contains(strings.ToLower(all), strings.ToLower(marker)) {
		t.Fatalf("an argument is in the log:\n%s", all)
	}
	if rows(t, d, "tool = 'memory_write' and op = 'write' and paths = 'notes/a.md' and outcome = 'ok'") != 1 {
		t.Fatalf("the write is not recorded with its path:\n%s", all)
	}
	if rows(t, d, "outcome = 'refused' and tool in ('memory_list', 'memory_write')") != 2 {
		t.Fatalf("the refused calls are not marked:\n%s", all)
	}
	if rows(t, d, "tool = 'memory_recall' and outcome = 'nothing'") != 2 || rows(t, d, "op = 'search'") != 1 {
		t.Fatalf("the recalls that found nothing are not marked:\n%s", all)
	}
}

func TestUnansweredQuestionsAreKeptMaskedAndListed(t *testing.T) {
	r := newOpsRig(t)
	l, _ := logRig(t, r, func(s string) string { return strings.ReplaceAll(s, "hunter2", "***") })
	s := r.session(t)
	for _, q := range []string{"Où est le plan zorblax", "ou est le plan ZORBLAX"} {
		mustCall(t, s, "memory_recall", map[string]any{"query": q})
	}
	mustCall(t, s, "memory_recall", map[string]any{"mode": "search", "query": "zorblax quux"})
	mustCall(t, s, "memory_recall", map[string]any{"query": "the password is hunter2 and flarb"})
	got := mustCall(t, s, "memory_list", map[string]any{"what": "unanswered"})
	list, _ := got["unanswered"].([]any)
	if len(list) != 2 {
		t.Fatalf("%v", got)
	}
	first := list[0].(map[string]any)
	if first["count"].(float64) != 2 || first["last_day"] == "" {
		t.Fatalf("the two askings of one question are not grouped: %v", list)
	}
	if strings.Contains(strings.ToLower(toJSON(got)), "hunter2") {
		t.Fatal("a secret is in the list")
	}
	acts := mustCall(t, s, "memory_list", map[string]any{"what": "activity", "limit": 3})
	if a, _ := acts["activity"].([]any); len(a) != 3 {
		t.Fatalf("limit 3: %v", acts)
	}
	l.Flush()
	today := time.Now().In(r.srv.zone).Format(time.DateOnly)
	for _, c := range []struct {
		args map[string]any
		some bool
	}{
		{map[string]any{"by": "nobody-of-that-name"}, false},
		{map[string]any{"day": "2001-01-01"}, false},
		{map[string]any{"day": today}, true},
	} {
		c.args["what"] = "activity"
		a, _ := mustCall(t, s, "memory_list", c.args)["activity"].([]any)
		if (len(a) > 0) != c.some {
			t.Errorf("%v: %d rows", c.args, len(a))
		}
	}
	if _, failed := call(t, s, "memory_list", map[string]any{"what": "activity", "day": "18/12"}); !failed {
		t.Error("a day not YYYY-MM-DD was taken")
	}
}

func TestSettingsClearWhatTheySayThroughTheTool(t *testing.T) {
	r := newOpsRig(t)
	l, d := logRig(t, r, nil)
	s := r.session(t)
	mustCall(t, s, "memory_recall", map[string]any{"query": "zorblax"})
	l.Flush()
	if rows(t, d, "question is not null") != 1 {
		t.Fatal("no question stored")
	}
	got := mustCall(t, s, "settings_set", map[string]any{"key": "activity", "value": map[string]any{"questions": false}})
	if v := got["value"].(map[string]any); v["questions"] != false || v["log"] != true || v["days"].(float64) != 90 {
		t.Fatalf("%v", got)
	}
	if rows(t, d, "question is not null") != 0 || rows(t, d, "1") == 0 {
		t.Fatal("questions off clears the texts, not the rows")
	}
	if _, failed := call(t, s, "settings_set", map[string]any{"key": "activity", "value": map[string]any{"days": 400}}); !failed {
		t.Fatal("400 days accepted")
	}
	if _, failed := call(t, s, "settings_set", map[string]any{"key": "activity", "value": map[string]any{"nope": 1}}); !failed {
		t.Fatal("an unknown field accepted")
	}
	mustCall(t, s, "settings_set", map[string]any{"key": "activity", "value": map[string]any{"log": false}})
	if rows(t, d, "1") != 0 {
		t.Fatal("log off clears the table")
	}
	call(t, s, "memory_read", map[string]any{"path": "x.md"})
	l.Flush()
	if rows(t, d, "1") != 0 {
		t.Fatal("a row was kept with the log off")
	}
	keys := mustCall(t, s, "settings_get", nil)["keys"].(map[string]any)
	if !strings.Contains(keys["activity"].(string), "clears the table") {
		t.Fatalf("the shape does not say what the settings clear: %v", keys)
	}
}

func TestActivityIsTheOwnersOnly(t *testing.T) {
	r, cloud, local, up := cloudTokenRigUp(t)
	logRig(t, r, nil)
	r.srv.cfg.Scope = func(_ context.Context, token string) (string, error) {
		if token == testLocalToken {
			return "read", nil
		}
		return "full", nil
	}
	owner := r.session(t)
	mustCall(t, owner, "memory_list", map[string]any{"what": "activity"})
	mustCall(t, owner, "memory_list", map[string]any{"what": "unanswered"})
	mustCall(t, owner, "settings_get", map[string]any{"key": "activity"})
	for who, s := range map[string]*sdk.ClientSession{"cloud": cloud, "local read scope": local, "upkeep": up} {
		for _, what := range []string{"activity", "unanswered"} {
			if out, failed := call(t, s, "memory_list", map[string]any{"what": what}); !failed {
				t.Errorf("%s read %s: %v", who, what, out)
			}
		}
	}
	// settings_get is the cloud's too: the key is not
	if out, failed := call(t, cloud, "settings_get", map[string]any{"key": "activity"}); !failed {
		t.Errorf("a cloud client read the activity setting: %v", out)
	}
	// the cloud list has no settings_set at all: the call does not even reach the handler
	if res, err := cloud.CallTool(ctx, &sdk.CallToolParams{Name: "settings_set", Arguments: map[string]any{"key": "activity", "value": map[string]any{"log": false}}}); err == nil && !res.IsError {
		t.Error("a cloud client set the activity setting")
	}
	if out := mustCall(t, cloud, "settings_get", nil); strings.Contains(toJSON(out), "clears the table") {
		t.Error("a cloud client is told the shape of the activity setting")
	}
}

// The log must not slow a read: the two timings are logged (go test ./core/mcp -run ReadWithLog -v); they differ by less
// than the noise.
func timeRead(t *testing.T, logged bool) testing.BenchmarkResult {
	r := newOpsRig(t)
	if logged {
		logRig(t, r, nil)
	}
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/a.md", "body": "# A\n\nsome text\n", "base_rev": 0})
	return testing.Benchmark(func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := s.CallTool(ctx, &sdk.CallToolParams{Name: "memory_read", Arguments: map[string]any{"path": "notes/a.md"}}); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestReadWithLogTiming(t *testing.T) {
	without, with := timeRead(t, false), timeRead(t, true)
	t.Logf("memory_read: %d ns/op without the log, %d with it", without.NsPerOp(), with.NsPerOp())
}

func TestSecretsAndCallersTextStayOutOfTheLog(t *testing.T) {
	r := newOpsRig(t)
	l, d := logRig(t, r, nil)
	s := r.session(t)
	for _, q := range []string{"pass" + "word: hunter2 quetzal", "what is api_" + "key=Abcd" + "1234efgh for", "gh" + "p_" + strings.Repeat("a1", 18) + " where"} {
		mustCall(t, s, "memory_recall", map[string]any{"query": q})
	}
	mustCall(t, s, "memory_recall", map[string]any{"query": "plain unknown quetzal"})
	call(t, s, "memory_read", map[string]any{"path": "pass" + "word: hunter2 secret sentence"})
	call(t, s, "memory_read", map[string]any{"path": "notes/missing.md"})
	call(t, s, "memory_write", map[string]any{"op": "move", "from": "notes/a.md", "to": "notes/b.md"})
	call(t, s, "tasks_list", map[string]any{"from": "2026-01-01", "to": "2026-02-01"})
	call(t, s, "memory_recall", map[string]any{"mode": "search", "query": "nothing at all zzv", "version": "9"})
	l.Flush()
	var all string
	if err := d.QueryRow(`select group_concat(paths || '|' || coalesce(question, ''), char(10)) from activity`).Scan(&all); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"hunter2", "Abcd" + "1234", "gh" + "p_", "secret sentence", "2026-01-01", "2026-02-01", "zzv"} {
		if strings.Contains(all, bad) {
			t.Errorf("%q is in the log:\n%s", bad, all)
		}
	}
	if rows(t, d, "question = 'plain unknown quetzal'") != 1 || rows(t, d, "paths = 'notes/missing.md'") != 1 || rows(t, d, "paths = 'notes/a.md\nnotes/b.md'") != 1 {
		t.Errorf("what is plain was not kept:\n%s", all)
	}
	if rows(t, d, "tool = 'memory_recall' and op = 'search'") != 1 || rows(t, d, "op = 'search' and outcome = 'nothing'") != 0 {
		t.Error("a search narrowed by a version counts as unanswered")
	}
}

func TestAPanickingCallLeavesAnErrorRow(t *testing.T) {
	r := newOpsRig(t)
	l, d := logRig(t, r, nil)
	h := r.srv.recorded(r.srv.tools["memory_read"], func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		panic("boom")
	})
	func() {
		defer func() {
			if recover() != "boom" {
				t.Error("the panic did not go on")
			}
		}()
		h(ctx, &sdk.CallToolRequest{Params: &sdk.CallToolParamsRaw{Name: "memory_read", Arguments: []byte(`{}`)}})
	}()
	l.Flush()
	if rows(t, d, "tool = 'memory_read' and outcome = 'error'") != 1 {
		t.Fatal("no error row")
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// All the conversations of one client sign with its name: the project one opened and the tasks it touched tell them apart.
func TestTheLogSaysTheProjectAndTheTask(t *testing.T) {
	r := newOpsRig(t)
	logRig(t, r, nil)
	s := r.session(t)
	mustCall(t, s, "session_start", map[string]any{"project": "work/bakery"})
	mustCall(t, s, "session_start", map[string]any{})
	id := mustCall(t, s, "tasks_save", map[string]any{"title": "Buy the flour nobody must read about here"})["id"].(string)
	mustCall(t, s, "tasks_save", map[string]any{"id": id, "log": "two sacks"})
	if _, failed := call(t, s, "tasks_save", map[string]any{"id": "a ref with words", "log": "x"}); !failed {
		t.Fatal("a task that is not there was changed")
	}
	got := []string{}
	for _, x := range mustCall(t, s, "memory_list", map[string]any{"what": "activity"})["activity"].([]any) {
		row := x.(map[string]any)
		got = append(got, fmt.Sprint(row["tool"], row["paths"]))
	}
	page := "tasks/" + id + ".md"
	want := []string{"tasks_save<nil>", "tasks_save[" + page + "]", "tasks_save[" + page + "]", "session_start<nil>", "session_start[work/bakery]"}
	if !slices.Equal(got, want) {
		t.Errorf("the log says %v, want %v", got, want)
	}
}
