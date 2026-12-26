package server

import (
	"strings"
	"testing"
)

// configurationEnv sets a minimal valid environment, independent of the
// variables exported by the shell that runs the tests.
func configurationEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"LISTEN_ADDR", "MEMORY_DB_PATH", "MEMORY_MCP_CATALOG", "MEMORY_STORE", "MEMORY_WEB_CLIENT_ID", "MEMORY_WEB_CLIENT_SECRET", "MEMORY_WEB_WRITE_ENABLED"} {
		t.Setenv(key, "")
	}
	t.Setenv("MEMORY_MCP_RESOURCE_URL", "https://memory.test/mcp")
	t.Setenv("MEMORY_OAUTH_ISSUER", "https://issuer.test/")
	t.Setenv("MEMORY_ALLOWED_SUBJECT", "owner")
}

func TestConfigurationDefaultsAndDerivedAddresses(t *testing.T) {
	configurationEnv(t)
	c, err := Load()
	if err != nil || c.StoreName != "sqlite" || c.SQLitePath != "/data/memory.sqlite" || c.Listen != ":3000" || c.WebWriteEnabled {
		t.Fatalf("defaults: %#v %v", c, err)
	}
	if c.Host != "memory.test" || c.Origin != "https://memory.test" || c.MetadataURL != "https://memory.test/.well-known/oauth-protected-resource/mcp" {
		t.Fatalf("derived addresses: %#v", c)
	}
	t.Setenv("MEMORY_WEB_WRITE_ENABLED", "true")
	if c, err = Load(); err != nil || !c.WebWriteEnabled {
		t.Fatal("explicit write opt-in ignored", err)
	}
	t.Setenv("MEMORY_WEB_WRITE_ENABLED", "false")
	if c, err = Load(); err != nil || c.WebWriteEnabled {
		t.Fatal("explicit write opt-out ignored", err)
	}
}

func TestConfigurationRejectsUnsafeValues(t *testing.T) {
	for _, tc := range []struct{ name, key, value string }{
		{"unknown backend", "MEMORY_STORE", "unknown"},
		{"removed backend", "MEMORY_STORE", "neo4j"},
		{"ambiguous write opt-in", "MEMORY_WEB_WRITE_ENABLED", "1"},
		{"missing owner", "MEMORY_ALLOWED_SUBJECT", ""},
		{"oversized owner", "MEMORY_ALLOWED_SUBJECT", strings.Repeat("x", 256)},
		{"missing resource", "MEMORY_MCP_RESOURCE_URL", ""},
		{"insecure resource", "MEMORY_MCP_RESOURCE_URL", "http://memory.test/mcp"},
		{"resource without host", "MEMORY_MCP_RESOURCE_URL", "https:///mcp"},
		{"other resource path", "MEMORY_MCP_RESOURCE_URL", "https://memory.test/mcp/"},
		{"resource credentials", "MEMORY_MCP_RESOURCE_URL", "https://user@memory.test/mcp"},
		{"resource query", "MEMORY_MCP_RESOURCE_URL", "https://memory.test/mcp?x=1"},
		{"resource fragment", "MEMORY_MCP_RESOURCE_URL", "https://memory.test/mcp#x"},
		{"missing issuer", "MEMORY_OAUTH_ISSUER", ""},
		{"insecure issuer", "MEMORY_OAUTH_ISSUER", "http://issuer.test/"},
		{"issuer without slash", "MEMORY_OAUTH_ISSUER", "https://issuer.test"},
		{"issuer path", "MEMORY_OAUTH_ISSUER", "https://issuer.test/tenant/"},
		{"issuer query", "MEMORY_OAUTH_ISSUER", "https://issuer.test/?x=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configurationEnv(t)
			t.Setenv(tc.key, tc.value)
			// The message must name the faulty setting, not another one.
			want := tc.key
			if tc.key == "MEMORY_ALLOWED_SUBJECT" {
				want = "allowed subject"
			}
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("%s=%q: %v", tc.key, tc.value, err)
			}
		})
	}
}
