package proxy

import (
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
)

// ParseForward разбирает "порт:хост:порт".
func ParseForward(spec string) (local, host string, port uint16, err error) {
	local, rest, _ := strings.Cut(strings.TrimSpace(spec), ":")
	if n, e := strconv.ParseUint(local, 10, 16); e != nil || n == 0 {
		return "", "", 0, fmt.Errorf("проброс %q: нужен вид порт:хост:порт", spec)
	}
	host, p, err := net.SplitHostPort(rest)
	n, e := strconv.ParseUint(p, 10, 16)
	if err != nil || e != nil || n == 0 || host == "" {
		return "", "", 0, fmt.Errorf("проброс %q: нужен вид порт:хост:порт", spec)
	}
	return local, host, uint16(n), nil
}

// ListenForward открывает порт на 127.0.0.1 и передаёт соединения внутрь VPN.
func ListenForward(spec string, dial Dialer, log *slog.Logger) (net.Listener, error) {
	local, host, port, err := ParseForward(spec)
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+local)
	if err != nil {
		return nil, fmt.Errorf("проброс %q: %w", spec, err)
	}
	go Forward(l, host, port, dial, log)
	return l, nil
}
