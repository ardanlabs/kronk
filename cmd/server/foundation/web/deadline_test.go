package web

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBodyTimeoutDisconnectAfterKeepAlive(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		timedOut := TrackBodyTimeout(r.Context(), r)
		_, err := io.Copy(io.Discard, r.Body)
		if timedOut() {
			t.Errorf("%s: got timeout for read error %v, want no timeout", r.URL.Path, err)
		}
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	idle := make(chan struct{}, 1)
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateIdle {
			idle <- struct{}{}
		}
	}
	srv.Listener = TrackDeadlines(srv.Config, srv.Listener)
	srv.Start()
	defer srv.Close()

	conn, err := net.DialTCP("tcp", nil, srv.Listener.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	if _, err := io.WriteString(conn, "POST /first HTTP/1.1\r\nHost: test\r\nContent-Length: 1\r\n\r\nx"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("first status: got %d, want 204", resp.StatusCode)
	}

	// Wait for net/http to abort the first request's background read. An EOF
	// in the next request's trailer must not inherit that socket timeout.
	select {
	case <-idle:
	case <-time.After(time.Second):
		t.Fatal("connection did not become idle")
	}
	if _, err := io.WriteString(conn, "POST /second HTTP/1.1\r\nHost: test\r\nTransfer-Encoding: chunked\r\n\r\n1\r\nx\r\n0\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	resp, err = http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("second status: got %d, want 400", resp.StatusCode)
	}
}
