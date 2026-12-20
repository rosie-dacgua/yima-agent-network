package netguard

import (
	"crypto/tls"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestA09(t *testing.T) {
	m := wire.Message{V: 1, ID: "id", From: wire.Address{Node: "a", Mailbox: "aa"}, To: wire.Address{Node: "b", Mailbox: "bb"}, Thread: "id", Origin: "cli", Body: "你好🙂"}
	if m.Sum() != "a32242cfc064d1622f1abed8ce2d9ae54780b7160dade882d0d513217fc24181" {
		t.Fatal(m.Sum())
	}
}
func TestC01C02C03C04N02(t *testing.T) {
	for _, a := range []string{"0.0.0.0:1", "[::]:1", "[::ffff:127.0.0.1]:1", "8.8.8.8:443", "localhost:80", "[fe80::1]:80"} {
		if Allowed(a) {
			t.Fatal(a)
		}
	}
	for _, a := range []string{"10.1.1.1:1", "192.168.1.1:80", "[fc00::1]:80", "172.31.1.1:1"} {
		if !Allowed(a) {
			t.Fatal(a)
		}
	}
	mk := func() (tls.Certificate, string) {
		d, e := os.MkdirTemp("/tmp", "yn")
		if e != nil {
			t.Fatal(e)
		}
		pin, e := identity.Init(d)
		if e != nil {
			t.Fatal(e)
		}
		for path, want := range map[string]os.FileMode{d: 0700, d + "/key": 0600, d + "/cert": 0600} {
			if info, e := os.Stat(path); e != nil || info.Mode().Perm() != want {
				t.Fatal(path, e)
			}
		}
		if _, e = identity.Init(d); e == nil {
			t.Fatal("overwrite")
		}
		c, e := identity.Load(d)
		if e != nil || identity.Finger(c.Leaf) != pin {
			t.Fatal(e)
		}
		l, e := Socket(d + "/sock")
		if e != nil {
			t.Fatal(e)
		}
		defer l.Close()
		f, _ := os.Stat(d + "/sock")
		if f.Mode().Perm() != 0600 {
			t.Fatal(f.Mode())
		}
		return c, pin
	}
	h, hp := mk()
	n, np := mk()
	var hits atomic.Int32
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); http.Redirect(w, r, "/redirect", 302) }))
	s.TLS = TLS(h, func(p string) bool { return p == np })
	s.StartTLS()
	defer s.Close()
	addr := s.Listener.Addr().String()
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	old := Hub(addr, hp, n)
	old.Transport.(*http.Transport).TLSClientConfig.MinVersion = tls.VersionTLS12
	old.Transport.(*http.Transport).TLSClientConfig.MaxVersion = tls.VersionTLS12
	missing := Hub(addr, hp, n)
	missing.Transport.(*http.Transport).TLSClientConfig.Certificates = nil
	for _, c := range []*http.Client{old, missing, Hub(addr, hp, h), Hub(addr, np, n)} {
		if _, e := c.Get(s.URL); e == nil {
			t.Fatal("TLS bypass")
		}
	}
	c := Hub(addr, hp, n)
	if _, e := c.Get("https://192.168.0.1:1"); e == nil || !strings.Contains(e.Error(), "denied") {
		t.Fatal(e)
	}
	r, e := c.Get(s.URL)
	if e != nil || r.StatusCode != 302 || hits.Load() != 1 || c.Transport.(*http.Transport).Proxy != nil {
		t.Fatal(e, hits.Load())
	}
	r.Body.Close()
}
func unsafeFile(path string, src any) bool {
	f, e := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if e != nil {
		panic(e)
	}
	imports := map[string]string{}
	bad := false
	for _, i := range f.Imports {
		p := strings.Trim(i.Path.Value, "\"")
		name := filepath.Base(p)
		if i.Name != nil {
			name = i.Name.Name
		}
		if p == "os/exec" || name == "." {
			bad = true
		}
		imports[name] = p
	}
	if filepath.Base(filepath.Dir(path)) == "netguard" {
		return bad
	}
	pointerTypes := map[ast.Expr]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if field, ok := n.(*ast.Field); ok {
			if ptr, ok := field.Type.(*ast.StarExpr); ok {
				pointerTypes[ptr.X] = true
			}
		}
		s, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := s.X.(*ast.Ident)
		if !ok {
			return true
		}
		a := s.Sel.Name
		switch imports[x.Name] {
		case "net", "crypto/tls":
			for _, p := range []string{"Dial", "Listen", "Lookup", "Resolver", "DefaultResolver", "Resolve"} {
				if strings.HasPrefix(a, p) {
					bad = true
				}
			}
		case "net/http":
			switch a {
			case "Get", "Head", "Post", "PostForm", "DefaultTransport", "DefaultClient", "ListenAndServe", "ListenAndServeTLS", "Client", "Transport":
				if a != "Client" || !pointerTypes[s] {
					bad = true
				}
			}
		}
		return true
	})
	return bad
}
func TestN01(t *testing.T) {
	if !unsafeFile("bad.go", `package bad;import n "net";var _=n.Dial`) {
		t.Fatal("negative control")
	}
	for _, decl := range []string{"var _=&h.Client{}", "var _=h.Client{}", "var c h.Client", "var _=new(h.Client)", "type C=h.Client", "var _=&h.Transport{}"} {
		if !unsafeFile("bad.go", `package bad;import h "net/http";`+decl) {
			t.Fatal(decl)
		}
	}
	e := filepath.Walk("../../", func(p string, f os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if f.IsDir() && (f.Name() == "vendor" || f.Name() == "_待删除" || f.Name() == ".git") {
			return filepath.SkipDir
		}
		if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") && unsafeFile(p, nil) {
			t.Error(p)
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}
