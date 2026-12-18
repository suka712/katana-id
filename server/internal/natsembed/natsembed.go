// Package natsembed runs a NATS server with JetStream inside this process.
// A single Katana node uses it as its revocation bus, so the bus costs no
// extra machine; tests and the fleet benchmark use it too. Several nodes
// share a real NATS cluster instead (NATS_URL).
package natsembed

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
)

// Options for Start. The zero value accepts in-process clients only.
type Options struct {
	// Listen is a host:port for clients in other processes, such as
	// katana-verifier; port 0 picks a free one. Empty: in-process only.
	Listen string
	// MaxMemory caps JetStream's memory streams. Default 64 MiB.
	MaxMemory int64
	// MaxStore caps JetStream's disk streams, such as the audit stream.
	// Default 64 MiB.
	MaxStore int64
	// StoreDir is where disk streams live. Default: a temporary directory,
	// removed by Close.
	StoreDir string
}

// Server is a running embedded NATS server.
type Server struct {
	ns       *server.Server
	storeDir string
}

// Start runs the server and waits until it takes connections.
func Start(o Options) (*Server, error) {
	dir, temp := o.StoreDir, false
	if dir == "" {
		var err error
		if dir, err = os.MkdirTemp("", "katana-nats-"); err != nil {
			return nil, err
		}
		temp = true
	}
	opts := &server.Options{
		ServerName:         "katana",
		JetStream:          true,
		JetStreamMaxMemory: o.MaxMemory,
		JetStreamMaxStore:  o.MaxStore,
		StoreDir:           dir,
		NoSigs:             true,
		NoLog:              true,
		DontListen:         o.Listen == "",
	}
	if opts.JetStreamMaxMemory == 0 {
		opts.JetStreamMaxMemory = 64 << 20
	}
	if opts.JetStreamMaxStore == 0 {
		opts.JetStreamMaxStore = 64 << 20
	}
	if o.Listen != "" {
		host, port, err := net.SplitHostPort(o.Listen)
		if err != nil {
			return nil, fmt.Errorf("natsembed: listen address %q: %w", o.Listen, err)
		}
		opts.Host = host
		if opts.Port, err = strconv.Atoi(port); err != nil {
			return nil, fmt.Errorf("natsembed: listen port %q: %w", port, err)
		}
		if opts.Port == 0 {
			opts.Port = server.RANDOM_PORT
		}
	}
	ns, err := server.NewServer(opts)
	if err != nil {
		if temp {
			os.RemoveAll(dir)
		}
		return nil, fmt.Errorf("natsembed: %w", err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(10 * time.Second) {
		ns.Shutdown()
		if temp {
			os.RemoveAll(dir)
		}
		return nil, fmt.Errorf("natsembed: the server did not start")
	}
	if !temp {
		dir = "" // not ours to remove
	}
	return &Server{ns: ns, storeDir: dir}, nil
}

// Connect opens a client connection, in-process (no socket) either way.
func (s *Server) Connect(opts ...nats.Option) (*nats.Conn, error) {
	return nats.Connect(s.ns.ClientURL(), append(opts, nats.InProcessServer(s.ns))...)
}

// URL is the address for clients in other processes, when it listens.
func (s *Server) URL() string { return s.ns.ClientURL() }

// Close stops the server and removes its files, unless Options.StoreDir
// named where they go.
func (s *Server) Close() {
	s.ns.Shutdown()
	s.ns.WaitForShutdown()
	if s.storeDir != "" {
		os.RemoveAll(s.storeDir)
	}
}
