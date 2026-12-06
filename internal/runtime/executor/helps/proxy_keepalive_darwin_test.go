package helps

import (
	"net"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func keepAliveIdle(t *testing.T, conn *net.TCPConn) time.Duration {
	t.Helper()
	raw, err := conn.SyscallConn()
	if err != nil {
		t.Fatalf("syscall conn: %v", err)
	}
	var secs int
	var errOpt error
	if err = raw.Control(func(fd uintptr) {
		secs, errOpt = unix.GetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_KEEPALIVE)
	}); err != nil || errOpt != nil {
		t.Fatalf("read TCP_KEEPALIVE: %v %v", err, errOpt)
	}
	return time.Duration(secs) * time.Second
}
