//go:build darwin || linux

package helps

import (
	"net"
	"testing"
	"time"
)

// Anthropic streams can go silent for well over 30s while a model thinks. A
// keepalive idle time of 30s let the path to api.anthropic.com forget those
// connections before the first probe, so streams were reset exactly 30s after
// their last byte. Go's own dialer default of 15s kept them alive.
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
