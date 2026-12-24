package web

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// TrackDeadlines wraps the plaintext HTTP/1 listener before Server.Serve.
// net/http sets absolute deadlines before running the handler and resets
// them for each keep-alive request. ResponseController has no getters.
func TrackDeadlines(srv *http.Server, listener net.Listener) net.Listener {
	previous := srv.ConnContext
	srv.ConnContext = func(ctx context.Context, conn net.Conn) context.Context {
		if previous != nil {
			ctx = previous(ctx, conn)
		}
		return context.WithValue(ctx, deadlineKey{}, conn)
	}
	return deadlineListener{listener}
}

type deadlineKey struct{}

type deadlineListener struct {
	net.Listener
}

func (l deadlineListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &deadlineConn{Conn: conn}, nil
}

type deadlineConn struct {
	net.Conn
	mu           sync.Mutex
	read, write  time.Time
	readTimeouts atomic.Uint64
}

func (c *deadlineConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		c.readTimeouts.Add(1)
	}
	return n, err
}

// Preserve the TCP operations net/http uses to send a FIN before closing a
// rejected upload and to stream files directly to the socket.
func (c *deadlineConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return http.ErrNotSupported
}

func (c *deadlineConn) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(c.Conn, r)
}

func (c *deadlineConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.Conn.SetReadDeadline(t); err != nil {
		return err
	}
	c.read = t
	return nil
}

func (c *deadlineConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.Conn.SetWriteDeadline(t); err != nil {
		return err
	}
	c.write = t
	return nil
}

func (c *deadlineConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.Conn.SetDeadline(t); err != nil {
		return err
	}
	c.read, c.write = t, t
	return nil
}

// TrackBodyTimeout wraps the request body and returns a function reporting
// whether a read of this body timed out, even if decoding hid the error.
func TrackBodyTimeout(ctx context.Context, r *http.Request) func() bool {
	c, _ := ctx.Value(deadlineKey{}).(*deadlineConn)
	b := &timeoutBody{ReadCloser: r.Body, conn: c}
	r.Body = b
	return func() bool { return b.timedOut }
}

type timeoutBody struct {
	io.ReadCloser
	conn     *deadlineConn
	timedOut bool
}

func (b *timeoutBody) Read(p []byte) (int, error) {
	// net/http can replace a timeout reading chunk trailers with a framing
	// error. Compare only across this foreground read: net/http also expires
	// background reads between keep-alive requests.
	var before uint64
	if b.conn != nil {
		before = b.conn.readTimeouts.Load()
	}
	n, err := b.ReadCloser.Read(p)
	if err == nil || errors.Is(err, io.EOF) {
		return n, err
	}
	ne, ok := errors.AsType[net.Error](err)
	if (ok && ne.Timeout()) || (b.conn != nil && b.conn.readTimeouts.Load() != before) {
		b.timedOut = true
	}
	return n, err
}

// LimitDeadlines applies tighter per-request deadlines synchronously. A zero
// deadline leaves that side of the connection alone.
func LimitDeadlines(ctx context.Context, read, write time.Time) error {
	w := GetWriter(ctx)
	if w == nil {
		return nil
	}

	var currentRead, currentWrite time.Time
	if c, ok := ctx.Value(deadlineKey{}).(*deadlineConn); ok {
		c.mu.Lock()
		currentRead, currentWrite = c.read, c.write
		c.mu.Unlock()
	} else if srv, ok := ctx.Value(http.ServerContextKey).(*http.Server); ok {
		// Standalone handlers without TrackDeadlines have only the server's
		// configured durations, not the times at which they started.
		now := time.Now()
		if srv.ReadTimeout > 0 {
			currentRead = now.Add(srv.ReadTimeout)
		}
		if srv.WriteTimeout > 0 {
			currentWrite = now.Add(srv.WriteTimeout)
		}
	}

	rc := http.NewResponseController(w)
	if !read.IsZero() && (currentRead.IsZero() || read.Before(currentRead)) {
		if err := rc.SetReadDeadline(read); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
	}
	if !write.IsZero() && (currentWrite.IsZero() || write.Before(currentWrite)) {
		if err := rc.SetWriteDeadline(write); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
	}
	return nil
}
