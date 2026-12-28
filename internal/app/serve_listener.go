package app

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
)

// acquireSocketOrTCPListener binds a Unix socket if socketPath != "", otherwise binds TCP socket.
func acquireSocketOrTCPListener(socketPath string, host string, port int, strictPort bool, inheritedFD string) (net.Listener, int, error) {
	if fdStr := inheritedFD; fdStr != "" {
		if fd, err := strconv.Atoi(fdStr); err == nil {
			file := os.NewFile(uintptr(fd), "inherited-listener")
			if ln, err := net.FileListener(file); err == nil {
				_ = file.Close()
				p := 0
				if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
					p = tcpAddr.Port
				}
				return ln, p, nil
			}
		}
	}
	if socketPath != "" {
		_ = os.Remove(socketPath)
		ln, err := listenContext("unix", socketPath)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to bind unix socket %s: %w", socketPath, err)
		}
		// 0660 lets the owning group use the socket; the socket is also unlinked on shutdown.
		_ = os.Chmod(socketPath, 0660) // #nosec G302 -- group-shared IPC socket by design
		return ln, 0, nil
	}
	return acquireListener(host, port, strictPort)
}

// acquireListener binds a TCP socket with TOCTOU race protection and auto-port fallback.
func acquireListener(host string, port int, strictPort bool) (net.Listener, int, error) {
	if host == "" {
		host = "127.0.0.1"
	}
	bindLocalhostDual := strings.EqualFold(host, "localhost")
	primaryHost := host
	if bindLocalhostDual {
		primaryHost = "127.0.0.1"
	}
	wrapDual := func(ln4 net.Listener, p int) (net.Listener, int, error) {
		if bindLocalhostDual {
			if ln6, err6 := listenContext("tcp", fmt.Sprintf("[::1]:%d", p)); err6 == nil {
				return newDualStackListener(ln4, ln6), p, nil
			}
		}
		return ln4, p, nil
	}
	if port == 0 {
		ln, err := listenContext("tcp", primaryHost+":0")
		if err != nil {
			return nil, 0, fmt.Errorf("failed to bind ephemeral port: %w", err)
		}
		return wrapDual(ln, ln.Addr().(*net.TCPAddr).Port)
	}

	targetAddr := fmt.Sprintf("%s:%d", primaryHost, port)
	ln, err := listenContext("tcp", targetAddr)
	if err == nil {
		return wrapDual(ln, port)
	}

	if strictPort {
		return nil, 0, WrapExitCode(ExitPortConflict, fmt.Errorf("port %d is not available: %w", port, err))
	}

	for p := port + 1; p <= port+100; p++ {
		candidate := fmt.Sprintf("%s:%d", primaryHost, p)
		if l, err := listenContext("tcp", candidate); err == nil {
			_, _ = fmt.Fprintf(os.Stderr, "⚠️  Port %d is busy, switched to available port %d\n", port, p)
			return wrapDual(l, p)
		}
	}

	return nil, 0, fmt.Errorf("no available port found in range %d-%d", port, port+100)
}

type acceptRes struct {
	conn net.Conn
	err  error
}

type dualStackListener struct {
	primary net.Listener
	extra   net.Listener
	ch      chan acceptRes
	closed  chan struct{}
	once    sync.Once
}

func newDualStackListener(primary, extra net.Listener) net.Listener {
	d := &dualStackListener{
		primary: primary,
		extra:   extra,
		ch:      make(chan acceptRes, 16),
		closed:  make(chan struct{}),
	}
	for _, ln := range []net.Listener{primary, extra} {
		go func(l net.Listener) {
			for {
				c, err := l.Accept()
				select {
				case d.ch <- acceptRes{conn: c, err: err}:
				case <-d.closed:
					if c != nil {
						_ = c.Close()
					}
					return
				}
				if err != nil {
					return
				}
			}
		}(ln)
	}
	return d
}

func (d *dualStackListener) Accept() (net.Conn, error) {
	for {
		select {
		case res := <-d.ch:
			if res.err != nil {
				select {
				case <-d.closed:
					return nil, net.ErrClosed
				default:
					continue
				}
			}
			return res.conn, nil
		case <-d.closed:
			return nil, net.ErrClosed
		}
	}
}

func (d *dualStackListener) Close() error {
	var err error
	d.once.Do(func() {
		close(d.closed)
		err = d.primary.Close()
		if d.extra != nil {
			_ = d.extra.Close()
		}
	})
	return err
}

func (d *dualStackListener) Addr() net.Addr { return d.primary.Addr() }

func (d *dualStackListener) File() (*os.File, error) {
	if fl, ok := d.primary.(interface{ File() (*os.File, error) }); ok {
		return fl.File()
	}
	return nil, fmt.Errorf("underlying listener does not expose file descriptor")
}

// listenContext binds a listener using a context-aware ListenConfig.
func listenContext(network, address string) (net.Listener, error) {
	var lc net.ListenConfig
	return lc.Listen(context.Background(), network, address)
}
