package cockroachdb

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/orlangure/gnomock"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
)

// TestConnect_failureClosesPool checks that a failed connection attempt
// returns no pool and leaves no database/sql goroutine behind. Init returns
// right away on a connect error, so a pool returned with the error would
// leak its opener goroutine. No Docker needed: the address refuses
// connections, and the second case uses an expired context.
func TestConnect_failureClosesPool(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())

	addr := refusedAddr(t)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	for name, ctx := range map[string]context.Context{
		"connection refused": context.Background(),
		"canceled context":   canceled,
	} {
		t.Run(name, func(t *testing.T) {
			db, err := connect(ctx, testContainer(addr), "d")
			require.Error(t, err)
			require.Nil(t, db)
		})
	}
}

// TestConnect_silentServer checks that the start timeout also bounds the
// startup handshake: the server accepts the connection and never answers.
func TestConnect_silentServer(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	accepted := make(chan net.Conn, 1)

	go func() {
		conn, err := l.Accept()
		if err == nil {
			accepted <- conn
		}

		close(accepted)
	}()

	defer func() {
		require.NoError(t, l.Close())

		if conn, ok := <-accepted; ok {
			require.NoError(t, conn.Close())
		}
	}()

	addr, ok := l.Addr().(*net.TCPAddr)
	require.True(t, ok)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	done := make(chan error, 1)

	go func() {
		db, err := connect(ctx, testContainer(addr), "d")
		if err == nil {
			_ = db.Close()
		}

		done <- err
	}()

	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("connect didn't return after the context deadline")
	}
}

// refusedAddr returns a local TCP address that nothing listens on.
func refusedAddr(t *testing.T) *net.TCPAddr {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	addr, ok := l.Addr().(*net.TCPAddr)
	require.True(t, ok)
	require.NoError(t, l.Close())

	return addr
}

func testContainer(addr *net.TCPAddr) *gnomock.Container {
	return &gnomock.Container{
		Host: addr.IP.String(),
		Ports: gnomock.NamedPorts{
			gnomock.DefaultPort: {Protocol: "tcp", Port: addr.Port},
		},
	}
}
