package e2e

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rosie-dacgua/yima-agent-network/internal/device"
)

// This smoke test needs only HTTPS loopback. The MCP directory is simulated.
// TestDevicePair separately exercises actual Hub, Node and bridge processes.
func TestDeviceCloud(t *testing.T) {
	cli := os.Getenv("YIMA_CLIENT")
	if cli == "" {
		t.Skip("run scripts/device-cloud-test.sh")
	}
	dir := t.TempDir()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(os.Chmod(dir, 0700))
	svc := mcp.NewServer(&mcp.Implementation{Name: "lab", Version: "1"}, nil)
	mcp.AddTool(svc, &mcp.Tool{Name: "list_team"}, func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"you":"dot-gw/dot","peers":[{"address":"test-gw/test"}]}`}}}, nil, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return svc }, &mcp.StreamableHTTPOptions{JSONResponse: true})
	srv := httptest.NewUnstartedServer(nil)
	endpoint := "https://" + srv.Listener.Addr().String() + "/device/mcp"
	srv.Config.Handler = device.NewGate(dir, endpoint, "lab", handler)
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	defer srv.Close()
	ca := dir + "/ca.pem"
	must(os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0600))
	command := func(op string) (string, error) {
		b, e := exec.Command(cli, "-ca", ca, "-url", endpoint, "-dir", dir+"/client", op).CombinedOutput()
		return strings.TrimSpace(string(b)), e
	}
	code, e := command("join")
	must(e)
	if _, e = command("peers"); e == nil {
		t.Fatal("unapproved")
	}
	must(device.Approve(dir, endpoint, code, time.Now()))
	s, e := command("peers")
	must(e)
	if !strings.Contains(s, "dot-gw/dot") || !strings.Contains(s, "test-gw/test") {
		t.Fatal("wrong identity")
	}
	must(device.Revoke(dir))
	if _, e = command("peers"); e == nil {
		t.Fatal("revoked")
	}
	t.Log("HTTPS loopback only, simulated directory: join, reject, approve, peers, revoke passed")
}
