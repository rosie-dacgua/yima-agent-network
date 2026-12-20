// Command yima-client is an experimental, daemon-free client for Yima's
// credential-scoped Streamable HTTP MCP endpoint.
package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rosie-dacgua/yima-agent-network/internal/device"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
)

func run() error {
	fs := flag.NewFlagSet("yima-client", flag.ContinueOnError)
	endpoint := fs.String("url", "", "exact HTTPS URL ending in /device/mcp")
	dir := fs.String("dir", "", "absolute private device directory")
	ca := fs.String("ca", "", "optional trusted PEM root for a private test server")
	if e := fs.Parse(os.Args[1:]); e != nil {
		return e
	}
	a := fs.Args()
	help := errors.New("usage: yima-client -url https://host/device/mcp -dir /private/device join | peers | inbox | send <node/mailbox> <idempotency-key> | reply <message-id> <idempotency-key> | status <id>... (message on stdin)")
	if len(a) == 0 {
		return help
	}
	var roots *x509.CertPool
	if *ca != "" {
		pem, e := os.ReadFile(*ca)
		roots = x509.NewCertPool()
		if e != nil || !roots.AppendCertsFromPEM(pem) {
			return errors.New("invalid trust root")
		}
	}
	base, e := netguard.DeviceHTTPS(*endpoint, roots)
	if e != nil {
		return e
	}
	defer base.CloseIdleConnections()
	if a[0] == "join" && len(a) == 1 {
		code, err := device.Join(*dir, *endpoint)
		if err == nil {
			fmt.Println(code)
		}
		return err
	}
	var tool string
	args := map[string]any{}
	switch a[0] {
	case "peers", "inbox":
		if len(a) != 1 {
			return help
		}
		if a[0] == "peers" {
			tool = "list_team"
		} else {
			tool = "check_inbox"
		}
	case "send", "reply":
		if len(a) != 3 || strings.TrimSpace(a[2]) == "" {
			return help
		}
		tool = "send_message"
		if a[0] == "send" {
			args["to"] = a[1]
		} else {
			args["reply_to"] = a[1]
		}
		body, e := io.ReadAll(io.LimitReader(os.Stdin, 16385))
		if e != nil || len(body) > 16384 || len(body) == 0 {
			return errors.New("expected 1..16384 bytes on stdin")
		}
		args["message"], args["idempotency_key"] = string(body), a[2]
	case "status":
		if len(a) < 2 || len(a) > 21 {
			return help
		}
		tool = "message_status"
		args["ids"] = a[1:]
	default:
		return help
	}
	key, e := device.Key(*dir, *endpoint)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 165*time.Second)
	defer cancel()
	client := netguard.SignedClient(&device.Signer{Client: base, Endpoint: *endpoint, Key: key})
	s, e := mcp.NewClient(&mcp.Implementation{Name: "yima-client", Version: "0.1-lab"}, nil).Connect(ctx, &mcp.StreamableClientTransport{Endpoint: *endpoint, HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if e != nil {
		return errors.New("connection failed: check TLS, approval and grant expiry")
	}
	defer s.Close()
	v, e := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if e != nil {
		return errors.New("MCP call failed; check status before retrying")
	}
	if v.IsError {
		return errors.New("MCP tool denied the request")
	}
	for _, part := range v.Content {
		if p, ok := part.(*mcp.TextContent); ok {
			var result map[string]json.RawMessage
			if json.Unmarshal([]byte(p.Text), &result) != nil || result == nil || result["error"] != nil {
				return errors.New("MCP request denied")
			}
			fmt.Println(p.Text)
			return nil
		}
	}
	return errors.New("missing response")
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
