package e2e

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
)

func TestDevicePair(t *testing.T) {
	device, cli := os.Getenv("YIMA_DEVICE"), os.Getenv("YIMA_CLIENT")
	if device == "" || cli == "" || os.Getenv("YIMA_EXE") == "" {
		t.Skip("run scripts/device-test.sh")
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	root, e := os.MkdirTemp(testRoot(), "yd")
	must(e)
	t.Cleanup(func() { os.RemoveAll(root) })
	port := func() string {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		must(err)
		defer l.Close()
		return l.Addr().String()
	}
	hub := port()
	hp := run(t, root+"/h", "hub", "init", "--listen", hub)
	for _, n := range []string{"dot", "test", "other"} {
		pin := run(t, root+"/"+n, "node", "init", "--name", n+"-gw")
		run(t, root+"/h", "hub", "node", "add", "--name", n+"-gw", "--fingerprint", pin)
		run(t, root+"/"+n, "node", "pair", "--hub", hub, "--fingerprint", hp)
	}
	start(t, root+"/h", "hub")
	for _, n := range []string{"dot", "test", "other"} {
		d := root + "/" + n
		start(t, d, "node")
		until(t, 10*time.Second, func() bool {
			b, e := cmd(d, "doctor", "--json").Output()
			return e == nil && strings.Contains(string(b), "online")
		})
	}
	peer := client(t, root+"/test", "codex", "test")
	P := func(op string, a M) M { return call(t, peer, "test-session", op, a) }
	P("list_peers", M{})
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(e)
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	must(e)
	kb, e := x509.MarshalPKCS8PrivateKey(key)
	must(e)
	ca := root + "/tls.pem"
	must(os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600))
	must(os.WriteFile(root+"/tls.key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb}), 0600))
	addr := port()
	endpoint := "https://" + addr + "/device/mcp"
	admin := func(args ...string) *exec.Cmd {
		return exec.Command(device, append([]string{"-url", endpoint, "-dir", root}, args...)...)
	}
	srv := admin("-listen", addr, "-root", root, "-cert", ca, "-key", root+"/tls.key", "serve")
	srv.Stderr = os.Stderr
	must(srv.Start())
	t.Cleanup(func() { kill(srv) })
	until(t, 5*time.Second, func() bool {
		c, e := net.DialTimeout("tcp", addr, time.Second)
		if e != nil {
			return false
		}
		c.Close()
		return true
	})
	tool := func(body string, args ...string) (string, error) {
		c := exec.Command(cli, append([]string{"-url", endpoint, "-dir", root + "/device", "-ca", ca}, args...)...)
		c.Stdin = strings.NewReader(body)
		b, e := c.CombinedOutput()
		return strings.TrimSpace(string(b)), e
	}
	good := func(body string, args ...string) M {
		t.Helper()
		s, e := tool(body, args...)
		if e != nil {
			t.Fatal(args[0], s)
		}
		var v M
		must(json.Unmarshal([]byte(s), &v))
		return v
	}
	reject := func(args ...string) {
		t.Helper()
		if _, e := tool("not allowed", args...); e == nil {
			t.Fatal("unexpected success", args)
		}
	}
	code, e := tool("", "join")
	must(e)
	reject("join")
	reject("peers")
	must(admin("approve", code).Run())
	until(t, 8*time.Second, func() bool {
		v := good("", "peers")
		return v["you"] == "dot-gw/dot" && strings.Contains(wire.JSON(v["peers"]), "test-gw/test") && len(v["peers"].([]any)) == 1
	})
	reject("send", "other-gw/other", "no")
	a := good("hello", "send", "test-gw/test", "test1")
	id := a["id"].(string)
	if good("hello", "send", "test-gw/test", "test1")["duplicate"] != true {
		t.Fatal("duplicate")
	}
	status := func(id, stage string) {
		until(t, 6*time.Second, func() bool { return strings.Contains(wire.JSON(good("", "status", id)), stage) })
	}
	status(id, "delivered")
	if !strings.Contains(wire.JSON(P("check_inbox", M{"wait_secs": 4})), id) {
		t.Fatal("missing first request")
	}
	status(id, "handed")
	rid := P("send_message", M{"reply_to": id, "message": "ack"})["id"]
	status(id, "replied")
	inbox := func(id any) M {
		var m M
		until(t, 7*time.Second, func() bool {
			items := good("", "inbox")["messages"].([]any)
			if len(items) == 0 {
				return false
			}
			m = items[0].(M)
			return m["id"] == id
		})
		return m
	}
	if inbox(rid)["reply_to"] != id {
		t.Fatal("wrong reply")
	}
	back := P("send_message", M{"to": "dot-gw/dot", "message": "reverse"})["id"].(string)
	inbox(back)
	reply := good("pong", "reply", back, "reverse1")["id"].(string)
	if !strings.Contains(wire.JSON(P("check_inbox", M{"wait_secs": 4})), reply) {
		t.Fatal("missing reverse reply")
	}
	status(reply, "handed")
	until(t, 6*time.Second, func() bool {
		return strings.Contains(wire.JSON(P("message_status", M{"ids": []string{back}})), "replied")
	})
	must(admin("revoke").Run())
	reject("peers")
	if admin("approve", code).Run() == nil {
		t.Fatal("reused revoked code")
	}
	t.Log("both directions, independent processes, linked receipts, duplicate, ACL and revocation passed")
}
