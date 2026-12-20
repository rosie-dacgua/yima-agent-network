package main

import (
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"testing"
)

func TestEndpoint(t *testing.T) {
	for _, s := range []string{"http://example.invalid/mcp", "http://127.0.0.1.example.invalid/mcp", "https://user:pass@example.invalid/mcp", "https://example.invalid/mcp?secret", "https://example.invalid/mcp#token", "https://example.invalid/%6dcp", "http://localhost:8443/mcp", "https://example.invalid:443/mcp", "https://192.0.2.1:443/mcp", "http://192.168.0.1:80/mcp", "https://127.0.0.1:443/mcp?key"} {
		if _, e := netguard.TeamClient(s); e == nil {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"https://192.168.0.1:443/mcp", "http://127.0.0.1:1234/mcp"} {
		if _, e := netguard.TeamClient(s); e != nil {
			t.Fatal(s)
		}
	}
}
