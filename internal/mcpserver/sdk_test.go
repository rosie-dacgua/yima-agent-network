package mcpserver

import (
	"bytes"
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net"
	"testing"
)

type tap struct {
	net.Conn
	seen chan bool
}

func (t tap) Write(p []byte) (int, error) {
	n, e := t.Conn.Write(p)
	if bytes.Contains(p, []byte("probe42")) {
		t.seen <- bytes.HasSuffix(p, []byte("\n"))
	}
	return n, e
}
func TestSDK(t *testing.T) {
	a, b := net.Pipe()
	seen := make(chan bool, 1)
	id := &mcp.Implementation{Name: "probe", Version: "1"}
	s := mcp.NewServer(id, nil)
	s.AddTool(&mcp.Tool{Name: "probe", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: r.Params.Meta["sessionId"].(string)}}}, nil
	})
	ctx := t.Context()
	go s.Run(ctx, &mcp.IOTransport{Reader: a, Writer: tap{a, seen}})
	c, e := mcp.NewClient(id, nil).Connect(ctx, &mcp.IOTransport{Reader: b, Writer: b}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	r, e := c.CallTool(ctx, &mcp.CallToolParams{Name: "probe", Meta: mcp.Meta{"sessionId": "probe42"}})
	if e != nil || r.Content[0].(*mcp.TextContent).Text != "probe42" || !<-seen {
		t.Fatal(e)
	}
}
