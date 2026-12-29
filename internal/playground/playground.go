// Package playground is a local server for trying every kind of request the
// app sends, as Postman Echo is for Postman, without leaving the computer.
// It listens on loopback only: HTTP (echo, auth, cookies, response formats,
// a users resource, SSE, WebSocket, GraphQL, Socket.IO and MCP) on one port,
// HTTPS, gRPC and MQTT on ports of their own. Everything it keeps is in memory and
// starts over with the server.
package playground

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"
)

// Server is a running playground. Its addresses are host:port on 127.0.0.1.
type Server struct {
	HTTP  string // http:// and ws:// endpoints
	HTTPS string // self-signed lesson server
	GRPC  string // plaintext gRPC with reflection
	MQTT  string // mqtt:// broker, open to any client

	http  *http.Server
	stops []func()
	once  sync.Once
}

// Start listens on free loopback ports and serves until Close.
func Start() (*Server, error) {
	s := &Server{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s.HTTP = ln.Addr().String()
	addr, stop, err := startLessonTLS()
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	s.HTTPS = addr
	s.stops = append(s.stops, stop)
	ctx, cancel := context.WithCancel(context.Background())
	s.stops = append(s.stops, cancel)
	s.http = &http.Server{Handler: s.routes(ctx), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.http.Serve(ln) }()

	grpcAddr, stopGRPC, err := startGRPC()
	if err != nil {
		s.Close()
		return nil, err
	}
	s.GRPC = grpcAddr
	s.stops = append(s.stops, stopGRPC)

	mqttAddr, stopMQTT, err := startMQTT(ctx)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.MQTT = mqttAddr
	s.stops = append(s.stops, stopMQTT)
	return s, nil
}

// URL is the HTTP base URL, such as http://127.0.0.1:52971.
func (s *Server) URL() string { return "http://" + s.HTTP }

// Close stops every listener; open streams and connections end.
func (s *Server) Close() error {
	var err error
	s.once.Do(func() {
		if s.http != nil {
			err = s.http.Close()
		}
		for _, stop := range slices.Backward(s.stops) {
			stop()
		}
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	})
	return err
}

// routes is the HTTP side. Each group of endpoints registers itself; the
// handlers live in the file named for the group.
func (s *Server) routes(ctx context.Context) http.Handler {
	mux := http.NewServeMux()
	registerLessons(mux)
	registerEcho(mux)    // echo.go: methods, headers, status, delay, redirects, cookies
	registerAuth(mux)    // auth.go: Basic, Bearer, API key, Digest, OAuth 2.0
	registerFormats(mux) // formats.go: JSON, XML, HTML, images, bytes, compression, streaming
	registerUsers(mux)   // users.go: an in-memory REST resource
	registerSSE(ctx, mux)
	registerWebSocket(ctx, mux) // websocket.go: /ws/echo and /ws/ticker
	mux.Handle("/graphql", graphqlHandler(ctx))
	mux.Handle("/socket.io/", socketIOHandler(ctx))
	mcp := mcpHandler() // mcp.go: Streamable HTTP at /mcp, legacy SSE at /mcp/sse
	mux.Handle("/mcp", mcp)
	mux.Handle("/mcp/sse", mcp)
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "no playground endpoint at " + r.URL.Path})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"name": "Playground", "docs": "Open the Playground collection's overview."})
	}))
	return mux
}
