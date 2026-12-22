package server

import (
	"encoding/json"
	"personal-memory/internal/memory"
	"strings"
	"testing"
)

func TestDomainMCPMemoryTags(t *testing.T) {
	c, h, key, _, _ := domainHandler(t, "domain-v1")
	read, admin := signed(t, key, c, "memory:read", nil), signed(t, key, c, "memory:admin", nil)
	tags := []string{"Humour", "Ridicule"}
	source := memory.Source{OriginalText: "Souvenir fictif"}
	var receipt memory.DomainReceipt
	input := memory.DomainRecord{RequestKey: memory.UUID(), Source: source, Memories: []memory.DomainNewMemory{{
		Kind: "fact", MemoryContent: memory.MemoryContent{Text: "Souvenir fictif", Tags: &tags},
	}}}
	if failure := domainCall(t, h, admin, "record_knowledge", input, &receipt); failure != "" || len(receipt.Objects) != 1 {
		t.Fatal("MCP tagged creation failed", failure, receipt)
	}
	id := receipt.Objects[0].ID
	query := memory.DomainSearch{Corpus: "memories", Tag: "hUMOUR"}
	var search memory.DomainPage
	if failure := domainCall(t, h, read, "search_knowledge", query, &search); failure != "" || len(search.Items) != 1 || search.Items[0].ID != id {
		t.Fatal("MCP tag search failed", failure, search)
	}
	if failure := domainCall(t, h, read, "search_knowledge", memory.DomainSearch{Tag: "Humour"}, nil); !strings.Contains(failure, "INVALID_QUERY") {
		t.Fatal("MCP ignored tag without memory corpus", failure)
	}
	lookup := memory.DomainRead{Objects: []memory.DomainRef{{Category: "memory", ID: id}}, View: "content"}
	var object memory.DomainReadPage
	if failure := domainCall(t, h, read, "read_objects", lookup, &object); failure != "" || len(object.Items) != 1 || !strings.Contains(memory.JSON(object.Items[0].Data), `"tags":["Humour","Ridicule"]`) {
		t.Fatal("MCP returned no tags", failure, object)
	}
	update := memory.DomainCorrection{RequestKey: memory.UUID(), ChangeSource: source, Changes: []memory.DomainPatch{{
		Category: "memory", ID: id, ExpectedVersion: 1, Patch: map[string]json.RawMessage{"text": json.RawMessage(`"Texte fictif corrigé"`)},
	}}}
	if failure := domainCall(t, h, admin, "correct_knowledge", update, &receipt); failure != "" {
		t.Fatal("MCP text correction failed", failure)
	}
	if failure := domainCall(t, h, read, "search_knowledge", query, &search); failure != "" || len(search.Items) != 1 || search.Items[0].Version != 2 {
		t.Fatal("text correction lost tags", failure, search)
	}
	update.RequestKey = memory.UUID()
	update.Changes[0].ExpectedVersion = 2
	update.Changes[0].Patch = map[string]json.RawMessage{"tags": json.RawMessage(`[]`)}
	if failure := domainCall(t, h, admin, "correct_knowledge", update, &receipt); failure != "" {
		t.Fatal("MCP tag clear failed", failure)
	}
	if failure := domainCall(t, h, read, "search_knowledge", query, &search); failure != "" || len(search.Items) != 0 {
		t.Fatal("cleared tag still matched", failure, search)
	}
}
