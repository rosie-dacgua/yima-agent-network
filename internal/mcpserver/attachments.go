package mcpserver

import (
	"github.com/rosie-dacgua/yima-agent-network/internal/node"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"regexp"
	"strings"
)

// Keep the existing on-disk envelope. The payload stays untrusted peer text.
// No recipient or sender path is ever opened on the service host.
const filePrefix = "yima-inline-v1:"
const filesSchema = `{"type":"array","minItems":1,"maxItems":3,"items":{"type":"object","additionalProperties":false,"properties":{"name":{"type":"string","pattern":"^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$"},"text":{"type":"string","minLength":1,"maxLength":4096}},"required":["name","text"]}}`

type attachment struct {
	Name string `json:"name"`
	Text string `json:"text"`
}
type inline struct {
	Body  string       `json:"body"`
	Files []attachment `json:"files,omitempty"`
}

var fileName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$")

func (v inline) valid() bool {
	if !wire.BodyOK(v.Body) || len(v.Files) > 3 {
		return false
	}
	seen := map[string]bool{}
	for _, f := range v.Files {
		name := strings.ToLower(f.Name)
		if seen[name] || !fileName.MatchString(name) || !wire.BodyOK(f.Text) || len(f.Text) > 4096 {
			return false
		}
		seen[name] = true
	}
	return true
}
func teamArgs(raw []byte, args *node.Args) bool {
	var req struct {
		node.Args
		Files []attachment `json:"files"`
	}
	if !wire.Decode(raw, &req) || req.Files != nil && len(req.Files) == 0 {
		return false
	}
	*args = req.Args
	if len(req.Files) > 0 || strings.HasPrefix(args.Message, filePrefix) {
		v := inline{args.Message, req.Files}
		if !v.valid() {
			return false
		}
		args.Message = filePrefix + wire.JSON(v)
	}
	return wire.BodyOK(args.Message)
}
func unpackFiles(result wire.M) {
	messages, _ := result["messages"].([]any)
	for _, item := range messages {
		m, _ := item.(wire.M)
		body, _ := m["body"].(string)
		if raw, ok := strings.CutPrefix(body, filePrefix); ok {
			var v inline
			if wire.Decode([]byte(raw), &v) && v.valid() {
				m["body"] = v.Body
				if len(v.Files) > 0 {
					m["files"] = v.Files
				}
			}
		}
	}
}
