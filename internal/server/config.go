package server

import (
	"fmt"
	"net/url"
	"os"
)

type Config struct {
	MCPCatalog      string
	WebWriteEnabled bool
	// WebRequestsPerMinute bounds the graph web interface; zero keeps the default of 240.
	// Only the local development harness overrides it.
	WebRequestsPerMinute                                                                                              int
	Resource, Issuer, Subject, Host, Origin, MetadataURL, Listen, StoreName, SQLitePath, WebClientID, WebClientSecret string
}

func Load() (Config, error) {
	c := Config{Resource: os.Getenv("MEMORY_MCP_RESOURCE_URL"), Issuer: os.Getenv("MEMORY_OAUTH_ISSUER"), Subject: os.Getenv("MEMORY_ALLOWED_SUBJECT"), Listen: os.Getenv("LISTEN_ADDR")}
	switch os.Getenv("MEMORY_WEB_WRITE_ENABLED") {
	case "", "false":
	case "true":
		c.WebWriteEnabled = true
	default:
		return c, fmt.Errorf("MEMORY_WEB_WRITE_ENABLED must be true or false")
	}
	c.WebClientID = os.Getenv("MEMORY_WEB_CLIENT_ID")
	c.WebClientSecret = os.Getenv("MEMORY_WEB_CLIENT_SECRET")
	if (c.WebClientID == "") != (c.WebClientSecret == "") || len(c.WebClientID) > 255 || len(c.WebClientSecret) > 4096 {
		return c, fmt.Errorf("MEMORY_WEB_CLIENT_ID and MEMORY_WEB_CLIENT_SECRET must be configured together")
	}
	c.StoreName = os.Getenv("MEMORY_STORE")
	if c.StoreName == "" {
		c.StoreName = "sqlite"
	}
	if c.StoreName != "sqlite" {
		return c, fmt.Errorf("MEMORY_STORE must be sqlite")
	}
	c.MCPCatalog = os.Getenv("MEMORY_MCP_CATALOG")
	if c.MCPCatalog == "" {
		c.MCPCatalog = "domain-v1"
	}
	if c.MCPCatalog != "domain-v1" {
		return c, fmt.Errorf("MEMORY_MCP_CATALOG must be domain-v1; the legacy and admin-v1 catalogues were removed")
	}
	c.SQLitePath = os.Getenv("MEMORY_DB_PATH")
	if c.SQLitePath == "" {
		c.SQLitePath = "/data/memory.sqlite"
	}
	if c.Listen == "" {
		c.Listen = ":3000"
	}
	if c.Subject == "" || len(c.Subject) > 255 {
		return c, fmt.Errorf("allowed subject is required")
	}
	r, e := url.Parse(c.Resource)
	if e != nil || r.Scheme != "https" || r.Host == "" || r.User != nil || r.Path != "/mcp" || r.RawQuery != "" || r.Fragment != "" || r.String() != c.Resource {
		return c, fmt.Errorf("MEMORY_MCP_RESOURCE_URL must be a canonical HTTPS URL ending in /mcp")
	}
	i, e := url.Parse(c.Issuer)
	if e != nil || i.Scheme != "https" || i.Host == "" || i.User != nil || i.Path != "/" || i.RawQuery != "" || i.Fragment != "" || i.String() != c.Issuer {
		return c, fmt.Errorf("MEMORY_OAUTH_ISSUER must be an HTTPS issuer ending in /")
	}
	c.Host = r.Host
	c.Origin = r.Scheme + "://" + r.Host
	c.MetadataURL = c.Origin + "/.well-known/oauth-protected-resource/mcp"
	return c, nil
}
