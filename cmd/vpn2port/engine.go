package main

// Режим движка для другой программы (AvianFire): одна строка JSON с параметрами в stdin, события
// строками JSON в stdout, журнал в stderr. На диск ничего не пишется. Конец stdin (вызывающая
// программа закрыла его или умерла) или SIGTERM: отключение с прощанием и выход.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Sanickson/vpn2port/internal/proxy"
	"github.com/Sanickson/vpn2port/internal/vpn"
)

type request struct {
	Server   string   `json:"server"`
	User     string   `json:"user"`
	Password string   `json:"password"`
	PSK      string   `json:"psk"`
	Socks    string   `json:"socks"`    // пусто: 127.0.0.1 и свободный порт
	Forwards []string `json:"forwards"` // "порт:хост:порт"
	Rekey    *int     `json:"rekey"`    // секунды; нет: 45 минут; 0: не перевыпускать
}

func engine() error {
	var mu sync.Mutex
	out := json.NewEncoder(os.Stdout)
	emit := func(e vpn.Event) {
		mu.Lock()
		defer mu.Unlock()
		_ = out.Encode(e)
	}
	fail := func(err error) error {
		emit(vpn.Event{Event: "failed", Error: err.Error(), Auth: vpn.IsAuth(err)})
		return err
	}

	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadBytes('\n')
	if err != nil {
		return fail(fmt.Errorf("нет параметров в stdin: %w", err))
	}
	var r request
	if err := json.Unmarshal(line, &r); err != nil {
		return fail(fmt.Errorf("параметры не разобраны: %w", err))
	}
	if r.Server == "" || r.User == "" || r.Password == "" || r.PSK == "" {
		return fail(fmt.Errorf("нужны server, user, password и psk"))
	}
	rekey := 45 * time.Minute
	if r.Rekey != nil {
		rekey = time.Duration(*r.Rekey) * time.Second
	}
	if r.Socks == "" {
		r.Socks = "127.0.0.1:0"
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	t := vpn.New(vpn.Config{Server: r.Server, User: r.User, Password: r.Password, PSK: r.PSK, Rekey: rekey}, log)
	t.OnEvent = emit

	socks, err := net.Listen("tcp", r.Socks)
	if err != nil {
		return fail(err)
	}
	defer socks.Close()
	go proxy.Socks5(socks, t.Dial, log)
	for _, f := range r.Forwards {
		l, err := proxy.ListenForward(f, t.Dial, log)
		if err != nil {
			return fail(err)
		}
		defer l.Close()
	}
	emit(vpn.Event{Event: "listening", Socks: socks.Addr().String()})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		_, _ = io.Copy(io.Discard, in)
		cancel()
	}()
	if err := t.Run(ctx); err != nil {
		return fail(err)
	}
	emit(vpn.Event{Event: "stopped"})
	return nil
}
