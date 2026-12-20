package mcpserver

import (
	"context"
	"encoding/hex"
	"errors"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"net/http"
	"slices"
	"strings"
)

// A digest of "node" declares an external mTLS node with no bearer endpoint.
// Member is one credential-bound logical session. Edges must be explicit on both sides.
type Member struct {
	Name   string   `json:"name"`
	Digest string   `json:"sha256"`
	Peers  []string `json:"peers"`
}

func ValidateTeam(members []Member) error {
	invalid := errors.New("invalid team registry")
	if len(members) < 2 || len(members) > 64 {
		return invalid
	}
	byName := map[string][]string{}
	used := map[string]bool{}
	hosted := 0
	for _, m := range members {
		d := strings.ToLower(m.Digest)
		_, err := hex.DecodeString(d)
		if !wire.Name.MatchString(m.Name) || len(m.Name) > 29 || m.Name == "terminal" || m.Name == "h" || byName[m.Name] != nil || (m.Digest != "node" && (len(d) != 64 || err != nil || used[d])) || len(m.Peers) < 1 || len(m.Peers) >= len(members) {
			return invalid
		}
		byName[m.Name] = m.Peers
		if m.Digest != "node" {
			used[d] = true
			hosted++
		}
	}
	if hosted == 0 {
		return invalid
	}
	for name, peers := range byName {
		for i, peer := range peers {
			if name == peer || slices.Contains(peers[:i], peer) || !slices.Contains(byName[peer], name) {
				return invalid
			}
		}
	}
	return nil
}

func TeamBridge(ctx context.Context, root string, members []Member) (http.Handler, error) {
	if err := ValidateTeam(members); err != nil {
		return nil, err
	}
	var hosted []Member
	for _, m := range members {
		if m.Digest != "node" {
			hosted = append(hosted, m)
		}
	}
	return buildBridge(ctx, root, hosted, true)
}
