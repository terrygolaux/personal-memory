package server

import (
	"context"
	"encoding/json"
	"os"
	"personal-memory/internal/memory"
	"strings"
	"testing"
)

func TestKnowledgeHTTPExamplesScopesSchemasAndPrivacy(t *testing.T) {
	c, h, key, s, logs := graphHandler(t)
	read := signed(t, key, c, "memory:read", nil)
	call := func(name string, args any, token string, out any) bool {
		t.Helper()
		r := rpc(t, h, token, "tools/call", map[string]any{"name": name, "arguments": args})
		var response struct {
			Result struct {
				IsError bool            `json:"isError"`
				Data    json.RawMessage `json:"structuredContent"`
			} `json:"result"`
			Error json.RawMessage `json:"error"`
		}
		if e := json.Unmarshal(r.Body.Bytes(), &response); e != nil || r.Code != 200 {
			t.Fatal(name, r.Body)
		}
		if len(response.Error) > 0 {
			return false
		}
		if out != nil && len(response.Result.Data) > 0 {
			if e := json.Unmarshal(response.Result.Data, out); e != nil {
				t.Fatal(name, e, r.Body)
			}
		}
		if response.Result.IsError {
			t.Logf("%s refused: %s", name, response.Result.Data)
		}
		return !response.Result.IsError
	}
	raw, err := os.ReadFile("../../docs/examples/record-knowledge.json")
	if err != nil {
		t.Fatal(err)
	}
	var w memory.DomainRecord
	if err = json.Unmarshal(raw, &w); err != nil {
		t.Fatal(err)
	}
	// Seed the fictional scenario through storage; recording through MCP is
	// covered by the domain-v1 contract tests.
	if _, err = s.DomainRecord(context.Background(), c.Subject, w); err != nil {
		t.Fatal("recording example", err)
	}
	raw, err = os.ReadFile("../../docs/examples/query-knowledge.json")
	if err != nil {
		t.Fatal(err)
	}
	var q memory.KnowledgeRequest
	if err = json.Unmarshal(raw, &q); err != nil {
		t.Fatal(err)
	}
	var result memory.KnowledgeResponse
	if !call("query_knowledge", q, read, &result) {
		t.Fatal("read requires admin")
	}
	if len(result.Results) != 3 || len(result.Results[0].Groups) != 2 || len(result.Results[1].Facts) != 4 || len(result.Results[2].Memories) != 1 {
		t.Fatal("query example", memory.JSON(result))
	}
	for _, r := range result.Results {
		if r.Error != "" || !r.Complete {
			t.Fatal("incomplete example", memory.JSON(r))
		}
	}
	for _, group := range result.Results[0].Groups {
		if group.Witness == nil || group.Witness.Assertion.Source.OriginalText != w.Source.OriginalText {
			t.Fatal("lost exact evidence")
		}
	}
	if call("query_knowledge", q, signed(t, key, c, "memory:write", nil), nil) {
		t.Fatal("write scope grants read")
	}
	if call("query_knowledge", map[string]any{"queries": q.Queries, "sql": "SELECT * FROM entities"}, read, nil) {
		t.Fatal("arbitrary SQL accepted")
	}
	q.Entities[0].Create = true
	if call("query_knowledge", q, read, nil) {
		t.Fatal("read accepts identity creation")
	}
	for _, secret := range []string{"Paul Démo", "Fibre Démo", w.Source.OriginalText, "swim_seconds", "coupure"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("private value leaked into logs", secret)
		}
	}
	listed := rpc(t, h, read, "tools/list", map[string]any{})
	var catalog struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Annotations struct {
					Read        bool `json:"readOnlyHint"`
					Destructive bool `json:"destructiveHint"`
				} `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err = json.Unmarshal(listed.Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, tool := range catalog.Result.Tools {
		if tool.Name == "query_knowledge" {
			seen++
			if !tool.Annotations.Read || tool.Annotations.Destructive {
				t.Fatal("wrong read annotation")
			}
		}
	}
	if seen != 1 {
		t.Fatal("missing knowledge tools")
	}
}

func TestKnowledgeHTTPPreservesOpaqueNumbersAndScopedErrors(t *testing.T) {
	c, h, key, _, _ := graphHandler(t)
	token := signed(t, key, c, "memory:admin", nil)
	input := `{"request_key":"` + memory.UUID() + `","source":{"original_text":"Fictional exact number 9007199254740993"},"entities":[{"ref":"person","create":{"name":"Fictional numeric identity","kind":"person"}}],"definitions":[{"category":"attribute","name":"EXACT_NUMBER","description":"Fictional exact number","subject_kinds":["person"],"value_type":"number"}],"assertions":[{"ref":"fact","kind":"attribute","type":"EXACT_NUMBER","subject_id":"$person","value":9007199254740993}]}`
	var arguments json.RawMessage = []byte(input)
	response := rpc(t, h, token, "tools/call", map[string]any{"name": "record_knowledge", "arguments": arguments})
	if strings.Contains(response.Body.String(), `"isError":true`) {
		t.Fatal("exact opaque number write refused", response.Body)
	}
	q := memory.KnowledgeRequest{Queries: []memory.KnowledgeQuery{{Key: "raw", Match: []memory.KnowledgeMatch{{Types: []string{"EXACT_NUMBER"}}}}, {Key: "unsafe", Match: []memory.KnowledgeMatch{{Types: []string{"EXACT_NUMBER"}}}, Aggregate: "max"}, {Key: "unknown", Match: []memory.KnowledgeMatch{{Types: []string{"UNKNOWN_TYPE"}}}}}}
	response = rpc(t, h, token, "tools/call", map[string]any{"name": "query_knowledge", "arguments": q})
	if strings.Contains(response.Body.String(), `"isError":true`) || !strings.Contains(response.Body.String(), "9007199254740993") || !strings.Contains(response.Body.String(), `"error":"INVALID_VALUE"`) || !strings.Contains(response.Body.String(), `"error":"UNKNOWN_TYPE"`) {
		t.Fatal("scoped errors or exact raw value lost", response.Body)
	}
}
