package wire

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type M = map[string]any

var Name = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,31}$")
var Rank = map[string]int{"queued": 0, "accepted": 10, "delivered": 20, "expired": 25, "refused": 25, "handed": 30, "replied": 40}

type Address struct {
	Node    string `json:"node"`
	Mailbox string `json:"mailbox"`
}

func (a Address) String() string { return a.Node + "/" + a.Mailbox }
func (a Address) Valid() bool    { return Name.MatchString(a.Node) && Name.MatchString(a.Mailbox) }

type Message struct {
	V      int     `json:"v"`
	ID     string  `json:"id"`
	From   Address `json:"from"`
	To     Address `json:"to"`
	Thread string  `json:"thread_id"`
	Reply  *string `json:"reply_to"`
	Origin string  `json:"origin"`
	Body   string  `json:"body"`
	Digest string  `json:"digest"`
	TTL    int64   `json:"ttl_remaining_s"`
}

func JSON(v any) string {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return string(b)
}
func Decode(b []byte, v any) bool {
	if !utf8.Valid(b) || !json.Valid(b) || bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil
}
func Hash(parts ...string) string {
	h := sha256.New()
	for _, s := range parts {
		binary.Write(h, binary.BigEndian, uint32(len(s)))
		h.Write([]byte(s))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
func (m Message) Sum() string {
	r := ""
	if m.Reply != nil {
		r = *m.Reply
	}
	return Hash(fmt.Sprint(m.V), m.ID, m.From.Node, m.From.Mailbox, m.To.Node, m.To.Mailbox, m.Thread, r, m.Origin, m.Body)
}
func BodyOK(s string) bool {
	return len(s) > 0 && len(s) <= 16384 && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}
func ValidID(s string) bool {
	u, e := uuid.Parse(s)
	return e == nil && u.Version() == 7 && u.String() == s && u.Variant() == uuid.RFC4122
}
func (m Message) Check(now int64) string {
	if m.V != 1 || !ValidID(m.ID) || !ValidID(m.Thread) || (m.Reply == nil && m.Thread != m.ID) || (m.Reply != nil && !ValidID(*m.Reply)) || !m.From.Valid() || !m.To.Valid() || !BodyOK(m.Body) || m.Digest != m.Sum() || m.TTL < 1 || m.TTL > 604800 || (m.Origin != "cli" && m.Origin != "mcp") {
		return "bad_request"
	}
	u, _ := uuid.Parse(m.ID)
	s, _ := u.Time().UnixTime()
	if s < now-14*86400 || s > now+86400 {
		return "stale_id"
	}
	return ""
}
func Now() int64 { return time.Now().Unix() }

type Receipt struct {
	ID     string `json:"msg_id"`
	Stage  string `json:"stage"`
	Reason string `json:"reason,omitempty"`
}
type Event struct {
	Seq     int64    `json:"seq"`
	Kind    string   `json:"kind"`
	Message *Message `json:"message,omitempty"`
	ID      string   `json:"msg_id,omitempty"`
	Stage   string   `json:"stage,omitempty"`
	Reason  string   `json:"reason,omitempty"`
}
type Box struct {
	Name   string `json:"name"`
	Agent  string `json:"agent"`
	Dir    string `json:"dir"`
	Online bool   `json:"online"`
	Seen   int64  `json:"last_seen_at"`
}
type Peer struct {
	Name   string `json:"name"`
	Online bool   `json:"online"`
	Seen   int64  `json:"last_seen_at"`
	Boxes  []Box  `json:"mailboxes"`
}
