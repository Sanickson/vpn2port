// vpn2port: пробник. Поднимает L2TP/IPsec без прав администратора и отдаёт его как SOCKS5
// и проброшенные порты. Адрес и пароли спрашиваются с клавиатуры или читаются из stdin
// четырьмя строками (сервер, пользователь, пароль, общий ключ), в аргументы не попадают.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/Sanickson/vpn2port/internal/proxy"
	"github.com/Sanickson/vpn2port/internal/version"
	"github.com/Sanickson/vpn2port/internal/vpn"
)

type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 && os.Args[1] == "engine" {
		return engine()
	}
	socks := flag.String("socks", "127.0.0.1:10900", "адрес SOCKS5 (пусто: не открывать)")
	rekey := flag.Duration("rekey", 45*time.Minute, "период перевыпуска ключей (0: не перевыпускать)")
	showVersion := flag.Bool("version", false, "показать версию и выйти")
	verbose := flag.Bool("v", false, "подробный журнал")
	var forwards list
	flag.Var(&forwards, "L", "проброс порт:хост:порт (можно повторять)")
	flag.Parse()
	if *showVersion {
		fmt.Println("vpn2port", version.Version)
		return nil
	}

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	cfg, err := readConfig()
	if err != nil {
		return err
	}
	cfg.Rekey = *rekey
	t := vpn.New(cfg, log)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *socks != "" {
		l, err := net.Listen("tcp", *socks)
		if err != nil {
			return err
		}
		defer l.Close()
		go proxy.Socks5(l, t.Dial, log)
		log.Info("SOCKS5", "listen", l.Addr())
	}
	for _, f := range forwards {
		l, err := proxy.ListenForward(f, t.Dial, log)
		if err != nil {
			return err
		}
		defer l.Close()
		log.Info("проброс", "listen", l.Addr(), "spec", f)
	}
	return t.Run(ctx)
}

func readConfig() (vpn.Config, error) {
	in := bufio.NewReader(os.Stdin)
	tty := term.IsTerminal(int(os.Stdin.Fd()))
	ask := func(prompt string, secret bool) (string, error) {
		if tty {
			fmt.Fprint(os.Stderr, prompt+": ")
		}
		if tty && secret {
			b, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			return string(b), err
		}
		s, err := in.ReadString('\n')
		s = strings.TrimRight(s, "\r\n")
		if s == "" {
			return "", errors.Join(fmt.Errorf("не задано: %s", prompt), err)
		}
		return s, nil
	}
	var c vpn.Config
	var err error
	for _, q := range []struct {
		to     *string
		prompt string
		secret bool
	}{{&c.Server, "Сервер", false}, {&c.User, "Пользователь", false}, {&c.Password, "Пароль", true}, {&c.PSK, "Общий ключ", true}} {
		if *q.to, err = ask(q.prompt, q.secret); err != nil {
			return c, err
		}
	}
	return c, nil
}
