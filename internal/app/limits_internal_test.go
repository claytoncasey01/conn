package app

import (
	"testing"

	"github.com/claytoncasey01/conn/internal/server"
)

func TestTheServerReadsHeadersWithinTheHandshakeDeadline(t *testing.T) {
	t.Parallel()

	got := newHTTPServer(nil).ReadHeaderTimeout
	if got != server.HandshakeTimeout {
		t.Fatalf("ReadHeaderTimeout %v, want the handshake deadline %v", got,
			server.HandshakeTimeout)
	}
}
