// vpn2port-app: значок в трее и подключения (фон), окна отдельным процессом (--window).
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	fyneapp "fyne.io/fyne/v2/app"

	"github.com/Sanickson/vpn2port/internal/access"
	"github.com/Sanickson/vpn2port/internal/agent"
	"github.com/Sanickson/vpn2port/internal/api"
	"github.com/Sanickson/vpn2port/internal/app"
	"github.com/Sanickson/vpn2port/internal/channel"
	"github.com/Sanickson/vpn2port/internal/ui"
	"github.com/Sanickson/vpn2port/internal/update"
	"github.com/Sanickson/vpn2port/internal/version"
)

func main() {
	var err error
	if len(os.Args) == 2 && os.Args[1] == agent.WindowFlag {
		err = window()
	} else {
		err = background()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

// settings это путь к настройкам; VPN2PORT_DIR для проверок: своя папка вместо общей, без
// автозапуска и защиты от второй копии.
func settings() (path string, test bool, err error) {
	if dir := os.Getenv("VPN2PORT_DIR"); dir != "" {
		return filepath.Join(dir, "config.json"), true, nil
	}
	path, err = app.DefaultPath()
	return path, false, err
}

func background() error {
	hidden := flag.Bool("hidden", false, "не показывать окно при запуске")
	forClient := flag.Bool("for-client", false, "запуск другой программой: без окна, выход без дела")
	showVersion := flag.Bool("version", false, "показать версию и выйти")
	flag.Parse()
	if *showVersion {
		fmt.Println("vpn2port", version.Version)
		return nil
	}
	path, test, err := settings()
	if err != nil {
		return err
	}
	m, err := app.NewManager(path, app.Keychain{})
	if err != nil {
		return err
	}
	// доступ других программ: без него остальное работает
	var server *api.Server
	dir := filepath.Dir(path)
	if store, err := access.Open(filepath.Join(dir, "access.json")); err != nil {
		m.Trace("доступ программ: %v", err)
	} else {
		server = api.New(m, store, version.Version, slog.New(slog.DiscardHandler))
	}
	var show atomic.Pointer[agent.Agent]
	if !test {
		release, first := app.Single(app.InstanceAddr, func() {
			if a := show.Load(); a != nil {
				a.Show()
			}
		})
		if !first {
			return nil // уже запущена и показала окно
		}
		defer release()
		// своя сборка не забирает автозапуск у установленной
		if s, err := app.NewAutostart(); err == nil && s.Enabled() && !strings.HasSuffix(version.Version, "-dev") {
			_ = s.Set(true) // программу могли переложить: обновить путь
		}
	}
	if server != nil {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := server.Listen(filepath.Join(dir, "api.sock")); err != nil {
			m.Trace("сокет для программ: %v", err)
			server = nil
		}
	}
	a := agent.New(m, server)
	show.Store(a)
	a.Run(agent.Options{Hidden: *hidden, ForClient: *forClient})
	return nil
}

func window() error {
	// stdout занят каналом: всё, что напечатают библиотеки, уходит в stderr
	out := os.Stdout
	os.Stdout = os.Stderr
	path, test, err := settings()
	if err != nil {
		return err
	}
	// файл настроек читает и пишет только фон; здесь менеджер нужен лишь ради app.log
	log, err := app.NewManager(path, app.Keychain{})
	if err != nil {
		return err
	}
	client, listen, err := channel.NewClient(os.Stdin, out, log.Trace)
	if err != nil {
		return err
	}
	u := ui.New(fyneapp.NewWithID("app.vpn2port"), client)
	u.Updates = update.New(filepath.Join(filepath.Dir(path), "update.json"), version.Version)
	if !test {
		if s, err := app.NewAutostart(); err == nil {
			u.Autostart = &s
		}
	}
	u.Run(func() {
		client.Ready()
		listen(u.Changed, u.Front, u.Quit)
	})
	return nil
}
