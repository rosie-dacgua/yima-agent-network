package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPrivateConfigAndCLI(t *testing.T) {
	d := t.TempDir()
	p := d + "/config.json"
	if err := os.WriteFile(p, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ConfigAt(d); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ConfigAt(d); err == nil {
		t.Fatal("public config")
	}
	if e := Main(t.Context(), []string{"--state-dir", d, "send", "--to", "a/b", "--idempotency-key", "k1"}); e != usage {
		t.Fatal(e)
	}
	src := "中文\x7f\u0080\u009b\u009f"
	v := terminalJSON(src)
	var dst string
	if strings.ContainsAny(v, "\x7f\u0080\u009b\u009f") || json.Unmarshal([]byte(v), &dst) != nil || dst != src {
		t.Fatal(v)
	}
}
