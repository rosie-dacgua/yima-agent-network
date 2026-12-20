// Package device implements local approval of one ephemeral signing key.
// The public request is copied out of band. There is no network admin API.
package device

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
)

var raw = base64.RawURLEncoding
var denied = errors.New("device request invalid, expired or already used")

const Lifetime = 15 * time.Minute
const TeamLifetime = 90 * 24 * time.Hour

// Code binds the device key to the exact deployment URL and creation time.
func Code(pub ed25519.PublicKey, endpoint string, now time.Time) string {
	h := sha256.Sum256([]byte(endpoint))
	b := binary.BigEndian.AppendUint64(nil, uint64(now.Unix()))
	b = append(b, h[:12]...)
	return raw.EncodeToString(append(b, pub...))
}

func parse(code, endpoint string, now time.Time) (ed25519.PublicKey, error) {
	b, e := raw.DecodeString(code)
	if e != nil || len(b) != 20+ed25519.PublicKeySize {
		return nil, denied
	}
	born := time.Unix(int64(binary.BigEndian.Uint64(b)), 0)
	pub := ed25519.PublicKey(b[20:])
	if born.After(now.Add(30*time.Second)) || !now.Before(born.Add(5*time.Minute)) || Code(pub, endpoint, born) != code {
		return nil, denied
	}
	return pub, nil
}

func Join(dir, endpoint string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", errors.New("use an absolute private directory")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	if err := identity.Private(dir, true); err != nil {
		return "", err
	}
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return "", e
	}
	code := Code(pub, endpoint, time.Now())
	if e = identity.Create(filepath.Join(dir, "device.key"), append(key.Seed(), endpoint...)); e != nil {
		return "", e
	}
	return code, nil
}
func Key(dir, endpoint string) (ed25519.PrivateKey, error) {
	path := filepath.Join(dir, "device.key")
	if !filepath.IsAbs(dir) || identity.Private(dir, true) != nil || identity.Private(path, false) != nil {
		return nil, denied
	}
	b, e := os.ReadFile(path)
	if e != nil || len(b) != 32+len(endpoint) || string(b[32:]) != endpoint {
		return nil, denied
	}
	return ed25519.NewKeyFromSeed(b[:32]), nil
}

// Only a local operator can grant access. Hard links publish fully written
// grants without overwriting an active one. Retain used keys after revocation.
func Approve(dir, endpoint, code string, now time.Time) error {
	return approve(dir, endpoint, code, now, "")
}
func ApproveTeam(dir, endpoint, code string, now time.Time) error {
	return approve(dir, endpoint, code, now, "team90:")
}
func approve(dir, endpoint, code string, now time.Time, prefix string) error {
	if identity.Private(dir, true) != nil {
		return denied
	}
	pub, e := parse(code, endpoint, now)
	if e != nil {
		return e
	}
	used := filepath.Join(dir, "used-"+raw.EncodeToString(pub))
	if e = identity.Create(used, []byte(fmt.Sprintf("%d %s", now.Unix(), prefix+code))); e != nil {
		return denied
	}
	if e = os.Link(used, filepath.Join(dir, "active")); e != nil {
		return errors.New("grant not activated: revoke the existing grant and use a fresh code")
	}
	return nil
}
func Revoke(dir string) error {
	if identity.Private(dir, true) != nil {
		return denied
	}
	return os.Remove(filepath.Join(dir, "active"))
}
func active(dir, endpoint string, now time.Time) (ed25519.PublicKey, error) {
	return readGrant(dir, endpoint, now, false)
}
func readGrant(dir, endpoint string, now time.Time, team bool) (ed25519.PublicKey, error) {
	path := filepath.Join(dir, "active")
	if identity.Private(dir, true) != nil || identity.Private(path, false) != nil {
		return nil, denied
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, denied
	}
	var ts int64
	var code string
	if _, e = fmt.Sscan(string(b), &ts, &code); e != nil {
		return nil, denied
	}
	ttl := Lifetime
	if team {
		if len(code) < 7 || code[:7] != "team90:" {
			return nil, denied
		}
		code = code[7:]
		ttl = TeamLifetime
	}
	start := time.Unix(ts, 0)
	if now.Before(start) || !now.Before(start.Add(ttl)) {
		return nil, denied
	}
	return parse(code, endpoint, start)
}
