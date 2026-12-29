package proxy

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	log "github.com/sirupsen/logrus"
)

// StripHopHeaders removes fields specific to the incoming connection. Callers
// regenerate any needed on the next hop, including framing and authentication.
func StripHopHeaders(h http.Header) {
	for _, connection := range h.Values("Connection") {
		for name := range strings.SplitSeq(connection, ",") {
			h.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range []string{
		"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
		"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
	} {
		h.Del(name)
	}
}

// Copy after addon edits without changing the headers seen by capture.
func copyEndToEndHeaders(dst, src http.Header, allowUpgrade bool) {
	for key, values := range src {
		for _, v := range values {
			dst.Add(key, v)
		}
	}
	upgrade := dst.Values("Upgrade")
	switching := allowUpgrade && dst.Get("Upgrade") != "" && headerHasToken(dst, "Connection", "upgrade")
	StripHopHeaders(dst)
	if switching {
		dst.Set("Connection", "Upgrade")
		dst["Upgrade"] = upgrade
	}
}

var normalErrMsgs []string = []string{
	"read: connection reset by peer",
	"write: broken pipe",
	"i/o timeout",
	"net/http: TLS handshake timeout",
	"io: read/write on closed pipe",
	"connect: connection refused",
	"connect: connection reset by peer",
	"use of closed network connection",
}

// 仅打印预料之外的错误信息
func logErr(log *log.Entry, err error) (loged bool) {
	msg := err.Error()

	for _, str := range normalErrMsgs {
		if strings.Contains(msg, str) {
			log.Debug(err)
			return
		}
	}

	log.Error(err)
	loged = true
	return
}

// closeWrite passes the end of one direction on to c, leaving the other open.
func closeWrite(c any) error {
	if c, ok := c.(interface{ CloseWrite() error }); ok {
		return c.CloseWrite()
	}
	return errors.ErrUnsupported
}

// TCP FIN can mean either a disconnect or a half-close. Bound the wait for
// a silent peer after FIN, not the duration of an active reply.
type tunnelReply struct {
	server   net.Conn
	draining atomic.Bool
}

const drainIdle = 30 * time.Second

func (r *tunnelReply) Read(p []byte) (int, error) {
	n, err := r.server.Read(p)
	if n > 0 && r.draining.Load() {
		r.server.SetReadDeadline(time.Now().Add(drainIdle))
	}
	return n, err
}

func transfer(log *log.Entry, server, client net.Conn) {
	reply := &tunnelReply{server: server}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := io.Copy(server, client)
		if err == nil {
			// A connection that cannot half-close still drains its reply.
			if err = closeWrite(server); errors.Is(err, errors.ErrUnsupported) {
				err = nil
			}
		}
		if err != nil {
			logErr(log, err)
			server.Close()
			return
		}
		reply.draining.Store(true)
		server.SetReadDeadline(time.Now().Add(drainIdle))
	}()
	if _, err := io.Copy(client, reply); err != nil {
		logErr(log, err)
	}
	client.Close()
	server.Close()
	<-done
}

func httpError(w http.ResponseWriter, error string, code int) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Proxy-Authenticate", `Basic realm="proxy"`) // Indicates that the proxy server requires client credentials
	w.WriteHeader(code)
	fmt.Fprintln(w, error)
}
