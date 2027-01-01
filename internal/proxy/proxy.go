// Package proxy отдаёт VPN наружу: SOCKS5 (только CONNECT) и проброс TCP-портов.
package proxy

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/binary"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"time"
)

type Dialer func(ctx context.Context, host string, port uint16) (net.Conn, error)

const connectTimeout = 30 * time.Second

func serve(l net.Listener, handle func(net.Conn)) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			handle(c)
		}()
	}
}

func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	copyHalf := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if w, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = w.CloseWrite()
		}
		done <- struct{}{}
	}
	go copyHalf(a, b)
	go copyHalf(b, a)
	<-done
	<-done
}

// Forward передаёт соединения с локального порта на host:port внутри VPN.
func Forward(l net.Listener, host string, port uint16, dial Dialer, log *slog.Logger) {
	serve(l, func(c net.Conn) {
		ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
		defer cancel()
		r, err := dial(ctx, host, port)
		if err != nil {
			log.Info("проброс: "+err.Error(), "host", host, "port", port)
			return
		}
		defer r.Close()
		pipe(c, r)
	})
}

// Socks5 это сервер без пароля: слушать только 127.0.0.1.
func Socks5(l net.Listener, dial Dialer, log *slog.Logger) {
	socks5(l, "", "", dial, log)
}

// Socks5Auth принимает только с этими именем и паролем (RFC 1929).
func Socks5Auth(l net.Listener, user, password string, dial Dialer, log *slog.Logger) {
	socks5(l, user, password, dial, log)
}

func socks5(l net.Listener, user, password string, dial Dialer, log *slog.Logger) {
	serve(l, func(c net.Conn) {
		_ = c.SetDeadline(time.Now().Add(connectTimeout))
		host, port, ok := socksRequest(c, user, password)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
		defer cancel()
		r, err := dial(ctx, host, port)
		if err != nil {
			log.Info("socks: "+err.Error(), "host", host, "port", port)
			socksReply(c, 1)
			return
		}
		defer r.Close()
		socksReply(c, 0)
		_ = c.SetDeadline(time.Time{})
		pipe(c, r)
	})
}

func read(c net.Conn, n int) ([]byte, bool) {
	b := make([]byte, n)
	_, err := io.ReadFull(c, b)
	return b, err == nil
}

func socksReply(c net.Conn, code byte) {
	_, _ = c.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
}

// socksGreet выбирает способ входа: без пароля при пустом user, иначе только по паролю.
func socksGreet(c net.Conn, methods []byte, user, password string) bool {
	method := byte(0)
	if user != "" {
		method = 2
	}
	if !bytes.Contains(methods, []byte{method}) {
		_, _ = c.Write([]byte{5, 0xff})
		return false
	}
	if _, err := c.Write([]byte{5, method}); err != nil {
		return false
	}
	if user == "" {
		return true
	}
	field := func() ([]byte, bool) {
		n, ok := read(c, 1)
		if !ok {
			return nil, false
		}
		return read(c, int(n[0]))
	}
	if v, ok := read(c, 1); !ok || v[0] != 1 {
		return false
	}
	u, ok1 := field()
	if !ok1 {
		return false
	}
	pw, ok2 := field()
	good := ok2 && subtle.ConstantTimeCompare(u, []byte(user))&subtle.ConstantTimeCompare(pw, []byte(password)) == 1
	status := byte(1)
	if good {
		status = 0
	}
	_, err := c.Write([]byte{1, status})
	return good && err == nil
}

func socksRequest(c net.Conn, user, password string) (string, uint16, bool) {
	h, ok := read(c, 2)
	if !ok || h[0] != 5 {
		return "", 0, false
	}
	methods, ok := read(c, int(h[1]))
	if !ok || !socksGreet(c, methods, user, password) {
		return "", 0, false
	}
	req, ok := read(c, 4)
	if !ok || req[0] != 5 {
		return "", 0, false
	}
	if req[1] != 1 {
		socksReply(c, 7)
		return "", 0, false
	}
	var host string
	switch req[3] {
	case 1, 4:
		size := 4
		if req[3] == 4 {
			size = 16
		}
		b, ok := read(c, size)
		if !ok {
			return "", 0, false
		}
		ip, _ := netip.AddrFromSlice(b)
		host = ip.String()
	case 3:
		n, ok := read(c, 1)
		if !ok {
			return "", 0, false
		}
		b, ok := read(c, int(n[0]))
		if !ok {
			return "", 0, false
		}
		host = string(b)
	default:
		socksReply(c, 8)
		return "", 0, false
	}
	p, ok := read(c, 2)
	if !ok {
		return "", 0, false
	}
	return host, binary.BigEndian.Uint16(p), true
}
