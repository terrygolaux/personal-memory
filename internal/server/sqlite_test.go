package server

import (
	"testing"
)

func TestSQLiteConfigurationDefaults(t *testing.T) {
	for _, key := range []string{"MEMORY_STORE", "MEMORY_DB_PATH"} {
		t.Setenv(key, "")
	}
	t.Setenv("MEMORY_MCP_RESOURCE_URL", "https://memory.test/mcp")
	t.Setenv("MEMORY_OAUTH_ISSUER", "https://issuer.test/")
	t.Setenv("MEMORY_ALLOWED_SUBJECT", "owner")
	c, err := Load()
	if err != nil || c.StoreName != "sqlite" || c.SQLitePath != "/data/memory.sqlite" {
		t.Fatalf("SQLite defaults: %#v %v", c, err)
	}
	t.Setenv("MEMORY_STORE", "unknown")
	if _, err = Load(); err == nil {
		t.Fatal("unknown backend accepted")
	}
	t.Setenv("MEMORY_STORE", "neo4j")
	if _, err = Load(); err == nil {
		t.Fatal("removed Neo4j backend accepted")
	}
}
