package main

import "testing"

func TestLoopbackOnly(t *testing.T) {
	if !loopback("127.0.0.1:18444") {
		t.Fatal("loopback denied")
	}
	for _, addr := range []string{"", "0.0.0.0:18444", "10.0.0.1:18444", "[::]:18444", "localhost:18444", "127.0.0.1:0", "[::ffff:127.0.0.1]:18444"} {
		if loopback(addr) {
			t.Fatalf("accepted %s", addr)
		}
	}
}
