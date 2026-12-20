//go:build darwin || linux

package helps

import (
	"context"
	gotls "crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Pooled upstream connections keep net.Dialer's 15s keepalive idle time.
func TestStampProxyKeepAliveProbesBeforeThirtySecondsOfSilence(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		c, errAccept := ln.Accept()
		if errAccept == nil {
			_ = c.Close()
		}
	}()

	// KeepAlive: -1 leaves the socket without Go's dialer default, so the idle
	// time read back below is the one stampProxyKeepAlive set.
	conn, err := (&net.Dialer{KeepAlive: -1}).Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()

	idle := keepAliveIdle(t, stampProxyKeepAlive(conn).(*net.TCPConn))
	if idle <= 0 || idle > 15*time.Second {
		t.Fatalf("keepalive idle = %s, want at most 15s", idle)
	}
}

// A 2-minute idle on the Claude Code dial did not lower the hub's stream reset
// rate; it only reported each dead stream 2 minutes late. The Claude dial uses
// the same 15s idle as every other upstream connection.
func TestClaudeCodeDialProbesWithinFifteenSecondsOfSilence(t *testing.T) {
	certificate := newResumptionTestCertificate(t)
	roots := x509.NewCertPool()
	roots.AddCert(certificate.Leaf)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.TLS = &gotls.Config{
		Certificates: []gotls.Certificate{certificate},
		MinVersion:   gotls.VersionTLS13,
		NextProtos:   []string{"http/1.1"},
	}
	server.StartTLS()
	defer server.Close()

	var dialed *net.TCPConn
	dialer := contextDialerFunc(func(ctx context.Context, network, _ string) (net.Conn, error) {
		// Dial without keepalive so the test sees only what the Claude dial stamps.
		conn, err := (&net.Dialer{KeepAlive: -1}).DialContext(ctx, network, server.Listener.Addr().String())
		if err == nil {
			dialed = conn.(*net.TCPConn)
		}
		return conn, err
	})
	tr := newClaudeCodeRoundTripperForDialerAndRoots(dialer, roots)
	defer tr.CloseIdleConnections()
	conn, err := tr.DialTLSContext(context.Background(), "tcp", "api.anthropic.com:443")
	if err != nil {
		t.Fatalf("DialTLSContext: %v", err)
	}
	defer func() { _ = conn.Close() }()

	if idle := keepAliveIdle(t, dialed); idle <= 0 || idle > 15*time.Second {
		t.Fatalf("keepalive idle = %s, want at most 15s", idle)
	}
}
