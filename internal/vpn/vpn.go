// Package vpn держит одно подключение L2TP/IPsec: поднимает, проверяет и переподключает.
package vpn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/Sanickson/vpn2port/internal/ikev1"
	"github.com/Sanickson/vpn2port/internal/l2tp"
	"github.com/Sanickson/vpn2port/internal/netstack"
	"github.com/Sanickson/vpn2port/internal/ppp"
	"github.com/Sanickson/vpn2port/internal/vlog"
)

type Config struct {
	Server, User, Password, PSK string
	Rekey                       time.Duration // период перевыпуска ключей
	// Persist: раз подключившись, восстанавливать связь без ограничения числа попыток.
	Persist bool
}

const (
	mtu          = 1280
	dialTimeout  = 100 * time.Second // сервер после обрыва может молчать десятки секунд
	probeEvery   = 15 * time.Second
	probeTimeout = 5 * time.Second
	probeFails   = 4
	stableAfter  = 5 * time.Minute
)

var delays = []time.Duration{2 * time.Second, 10 * time.Second, 20 * time.Second}

// Event это смена состояния подключения (режим движка передаёт её наружу в JSON).
type Event struct {
	Event   string   `json:"event"` // listening, connecting, connected, lost, failed, stopped
	Socks   string   `json:"socks,omitempty"`
	Address string   `json:"address,omitempty"`
	DNS     []string `json:"dns,omitempty"`
	Error   string   `json:"error,omitempty"`
	Auth    bool     `json:"auth,omitempty"`  // failed из-за пароля или общего ключа
	Retry   int      `json:"retry,omitempty"` // секунд до повтора после lost
}

type Tunnel struct {
	cfg Config
	log *slog.Logger

	// OnEvent получает смены состояния; задаётся до Run.
	OnEvent func(Event)

	mu  sync.RWMutex
	net *netstack.Net
}

func New(cfg Config, log *slog.Logger) *Tunnel { return &Tunnel{cfg: cfg, log: log} }

func (t *Tunnel) emit(e Event) {
	if t.OnEvent != nil {
		t.OnEvent(e)
	}
}

// Dial открывает соединение внутри поднятого VPN.
func (t *Tunnel) Dial(ctx context.Context, host string, port uint16) (net.Conn, error) {
	t.mu.RLock()
	n := t.net
	t.mu.RUnlock()
	if n == nil {
		return nil, errors.New("VPN не подключён")
	}
	return n.Dial(ctx, host, port)
}

// IsAuth сообщает, что отказ из-за пароля или общего ключа.
func IsAuth(err error) bool {
	return errors.Is(err, ikev1.ErrAuth) || errors.Is(err, ppp.ErrAuth)
}

// Run держит подключение до отмены ctx; не больше трёх попыток подряд.
func (t *Tunnel) Run(ctx context.Context) error {
	failed, worked := 0, false
	for {
		started, err := t.session(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if IsAuth(err) {
			return err
		}
		worked = worked || !started.IsZero()
		// после сна и смены сети прежние неудачи не в счёт
		if !started.IsZero() && (time.Since(started) >= stableAfter || errors.Is(err, errSlept) || errors.Is(err, errNetwork)) {
			failed = 0
		}
		delay, ok := retryDelay(failed, t.cfg.Persist && worked)
		if !ok {
			return fmt.Errorf("переподключение не удалось: %w", err)
		}
		t.log.Info(fmt.Sprintf("связь потеряна: %v; повтор через %s", err, delay))
		t.emit(Event{Event: "lost", Error: err.Error(), Retry: int(delay.Seconds())})
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		failed++
	}
}

// session это одно подключение от согласования до разрыва; started нулевой, если не поднялось.
func (t *Tunnel) session(ctx context.Context) (started time.Time, err error) {
	raddr, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(t.cfg.Server, "500"))
	if err != nil {
		return started, err
	}
	local, err := localAddr(raddr)
	if err != nil {
		return started, err
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: local})
	if err != nil {
		return started, err
	}
	stack, err := netstack.New(mtu)
	if err != nil {
		conn.Close()
		return started, err
	}
	defer stack.Close()

	c := l2tp.NewClient(conn, stack, l2tp.ClientConfig{
		ServerIP: raddr.IP, LocalIP: local,
		PSK: []byte(t.cfg.PSK), Username: t.cfg.User, Password: t.cfg.Password,
		Logger: vlog.New(t.log), Rekey: t.cfg.Rekey,
	})
	defer c.Close()

	t.log.Info("подключение", "server", raddr.IP)
	t.emit(Event{Event: "connecting"})
	hctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	nc, err := c.Handshake(hctx)
	if err != nil {
		return started, err
	}
	addr, ok := netip.AddrFromSlice(nc.AssignedIP.To4())
	if !ok {
		return started, fmt.Errorf("сервер не выдал адрес IPv4")
	}
	var dns []netip.Addr
	for _, ip := range nc.DNS {
		if a, ok := netip.AddrFromSlice(ip.To4()); ok && !a.IsUnspecified() {
			dns = append(dns, a)
		}
	}
	if err := stack.Up(addr, dns); err != nil {
		return started, err
	}
	started = time.Now()
	t.set(stack)
	defer t.set(nil)
	t.log.Info("подключено", "address", addr, "gateway", nc.Gateway, "dns", dns)
	names := make([]string, len(dns))
	for i, a := range dns {
		names[i] = a.String()
	}
	t.emit(Event{Event: "connected", Address: addr.String(), DNS: names})

	lost := make(chan error, 1)
	go func() { lost <- c.Wait() }()
	watch := time.NewTicker(watchEvery)
	defer watch.Stop()
	last, probed := time.Now(), time.Now()
	misses := 0
	for {
		select {
		case <-ctx.Done():
			return started, nil
		case err := <-lost:
			if err == nil {
				err = errors.New("туннель закрыт")
			}
			return started, err
		case <-watch.C:
			now := time.Now()
			is, routeErr := localAddr(raddr)
			if err := changed(last, now, local, is, routeErr); err != nil {
				return started, err
			}
			last = now
			if now.Sub(probed) < probeEvery {
				continue
			}
			probed = now
			pctx, cancel := context.WithTimeout(ctx, probeTimeout)
			err := c.Probe(pctx)
			cancel()
			if err == nil {
				misses = 0
			} else if misses++; misses >= probeFails {
				return started, fmt.Errorf("сервер не отвечает: %w", err)
			}
		}
	}
}

func (t *Tunnel) set(n *netstack.Net) {
	t.mu.Lock()
	t.net = n
	t.mu.Unlock()
}
