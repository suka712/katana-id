package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"time"
)

// wire is one keep-alive HTTP/1.1 connection that sends requests written out
// ahead of time. net/http's client passes every request through two more
// goroutines, which made the load generator, not the server, the first to run
// out of CPU when the two share a machine.
type wire struct {
	addr string
	conn net.Conn
	r    *bufio.Reader
}

const wireTimeout = 10 * time.Second

// wireRequest writes out a POST with no body.
func wireRequest(u *url.URL, bearer, audience string) []byte {
	return fmt.Appendf(nil, "POST %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: katana-bench\r\nContent-Length: 0\r\nAuthorization: %s\r\nKatana-Audience: %s\r\n\r\n",
		u.RequestURI(), u.Host, bearer, audience)
}

// do sends req, reads the whole answer and returns its status code. After an
// error the next call connects again.
func (w *wire) do(req []byte) (string, error) {
	if err := w.connect(); err != nil {
		return "", err
	}
	code, keep, err := w.exchange(req)
	if err != nil || !keep {
		w.close()
	}
	return code, err
}

func (w *wire) connect() error {
	if w.conn != nil {
		return nil
	}
	c, err := net.DialTimeout("tcp", w.addr, wireTimeout)
	if err != nil {
		return err
	}
	w.conn, w.r = c, bufio.NewReader(c)
	return nil
}

func (w *wire) close() {
	if w.conn != nil {
		w.conn.Close()
		w.conn = nil
	}
}

func (w *wire) exchange(req []byte) (code string, keep bool, err error) {
	w.conn.SetDeadline(time.Now().Add(wireTimeout))
	if _, err := w.conn.Write(req); err != nil {
		return "", false, err
	}
	line, err := w.r.ReadSlice('\n')
	if err != nil {
		return "", false, err
	}
	// "HTTP/1.1 200 OK"
	if len(line) < 12 || !bytes.HasPrefix(line, []byte("HTTP/1.1 ")) {
		return "", false, fmt.Errorf("not an HTTP/1.1 answer: %q", line)
	}
	code = string(line[9:12])
	keep = true
	length := -1
	for {
		line, err := w.r.ReadSlice('\n')
		if err != nil {
			return "", false, err
		}
		line = bytes.TrimRight(line, "\r\n")
		if len(line) == 0 {
			break
		}
		k, v, _ := bytes.Cut(line, []byte(":"))
		v = bytes.TrimSpace(v)
		switch {
		case bytes.EqualFold(k, []byte("Content-Length")):
			if length, err = strconv.Atoi(string(v)); err != nil {
				return "", false, err
			}
		case bytes.EqualFold(k, []byte("Connection")) && bytes.EqualFold(v, []byte("close")):
			keep = false
		}
	}
	if length < 0 {
		return "", false, errors.New("an answer without Content-Length")
	}
	if _, err := io.CopyN(io.Discard, w.r, int64(length)); err != nil {
		return "", false, err
	}
	return code, keep, nil
}
