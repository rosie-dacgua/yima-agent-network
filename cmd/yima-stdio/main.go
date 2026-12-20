// Command yima-stdio relays one local MCP session to a fixed private team bridge.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
)

var unavailable = errors.New("team session unavailable; reconnect without replaying writes")

func main() {
	endpoint := flag.String("url", "", "private HTTPS IP:port/mcp or loopback HTTP")
	file := flag.String("token-file", "", "absolute private token file")
	flag.Parse()
	if run(*endpoint, *file, os.Stdin, os.Stdout) != nil {
		fmt.Fprintln(os.Stderr, unavailable)
		os.Exit(1)
	}
}
func run(endpoint, file string, in io.Reader, out io.Writer) error {
	c, err := netguard.TeamClient(endpoint)
	if err != nil || !filepath.IsAbs(file) || identity.Private(filepath.Dir(file), true) != nil || identity.Private(file, false) != nil {
		return unavailable
	}
	data, e := os.ReadFile(file)
	token := strings.TrimSuffix(string(data), "\n")
	if e != nil || len(token) < 32 || len(token) > 512 || strings.ContainsAny(token, " \t\n\r") {
		return unavailable
	}

	defer c.CloseIdleConnections()
	var sid, version string
	request := func(method string, b []byte) (*http.Response, error) {
		r, err := http.NewRequest(method, endpoint, bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		if sid != "" {
			r.Header.Set("Mcp-Session-Id", sid)
			r.Header.Set("MCP-Protocol-Version", version)
		}
		return c.Do(r)
	}
	defer func() {
		if sid != "" {
			c.Timeout = 2 * time.Second
			if res, err := request("DELETE", nil); err == nil {
				res.Body.Close()
			}
		}
	}()
	sc := bufio.NewScanner(in)
	sc.Buffer(nil, 128<<10)
	for sc.Scan() {
		var msg struct {
			Method string
			ID     json.RawMessage
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil || msg.Method == "" {
			return unavailable
		}
		// Newer clients probe this before falling back to stateful initialize.
		if sid == "" && msg.Method == "server/discover" && len(msg.ID) > 0 {
			if err := json.NewEncoder(out).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "Method not found"}}); err != nil {
				return err
			}
			continue
		}
		if (msg.Method == "initialize") != (sid == "") {
			return unavailable
		}
		res, err := request("POST", sc.Bytes())
		if err != nil {
			return unavailable
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
		res.Body.Close()
		if err != nil || len(b) > 1<<20 {
			return unavailable
		}
		if res.StatusCode == 202 && len(msg.ID) == 0 {
			continue
		}
		if res.StatusCode != 200 {
			return unavailable
		}
		var reply struct {
			ID     json.RawMessage
			Result struct{ ProtocolVersion string }
		}
		if json.Unmarshal(b, &reply) != nil || len(reply.ID) == 0 || !bytes.Equal(msg.ID, reply.ID) {
			return unavailable
		}
		if sid == "" {
			sid = res.Header.Get("Mcp-Session-Id")
			version = reply.Result.ProtocolVersion
			if sid == "" || version == "" {
				return unavailable
			}
		}
		var line bytes.Buffer
		if json.Compact(&line, b) != nil {
			return unavailable
		}
		line.WriteByte('\n')
		if _, err = line.WriteTo(out); err != nil {
			return err
		}
	}
	return sc.Err()
}
