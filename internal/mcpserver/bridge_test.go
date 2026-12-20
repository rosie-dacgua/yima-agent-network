package mcpserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRejectDuplicateCredentials(t *testing.T) {
	d := strings.Repeat("ab", 32)
	for _, hashes := range [][]string{nil, {d}, {d, d}, {d, strings.ToUpper(d)}, {d, "x"}, {d, strings.Repeat("g", 64)}} {
		if _, e := Bridge(t.Context(), "", hashes); e == nil || strings.Contains(e.Error(), "node") {
			t.Fatal("accepted invalid credentials")
		}
	}
}

type failResponse struct {
	*httptest.ResponseRecorder
	short bool
}

func (f failResponse) Write(b []byte) (int, error) {
	if f.short {
		return len(b) - 1, nil
	}
	return f.ResponseRecorder.Write(b)
}
func (f failResponse) FlushError() error { return io.ErrClosedPipe }

func TestLeaseOnWriteFailure(t *testing.T) {
	for _, short := range []bool{true, false} {
		rec := httptest.NewRecorder()
		response := postResponse{code: http.StatusOK, header: rec.Header()}
		response.WriteString(`{"jsonrpc":"2.0","id":1,"result":{"_meta":{"yima/lease":"internal-only"},"content":[]}}`)
		// A nil client would panic on an erroneous confirm attempt.
		response.deliver(failResponse{rec, short}, nil)
		if strings.Contains(rec.Body.String(), "internal-only") {
			t.Fatal("lease leaked")
		}
	}
}
