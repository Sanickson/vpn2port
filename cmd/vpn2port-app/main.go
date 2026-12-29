// vpn2port-app: окна и значок в трее.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"

	"github.com/Sanickson/vpn2port/internal/app"
	"github.com/Sanickson/vpn2port/internal/ui"
	"github.com/Sanickson/vpn2port/internal/update"
	"github.com/Sanickson/vpn2port/internal/version"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func run() error {
	hidden := flag.Bool("hidden", false, "не показывать окно при запуске")
	showVersion := flag.Bool("version", false, "показать версию и выйти")
	flag.Parse()
	if *showVersion {
		fmt.Println("vpn2port", version.Version)
		return nil
	}
	path, err := app.DefaultPath()
	if err != nil {
		return err
	}
	// для проверок: своя папка настроек вместо общей, без автозапуска и защиты от второй копии
	testDir := os.Getenv("VPN2PORT_DIR")
	if testDir != "" {
		path = filepath.Join(testDir, "config.json")
	}
	var window atomic.Pointer[ui.UI]
	if testDir == "" {
		release, first := app.Single(app.InstanceAddr, func() {
			if u := window.Load(); u != nil {
				fyne.Do(u.Show)
			}
		})
		if !first {
			return nil // уже запущена и показала окно
		}
		defer release()
	}
	m, err := app.NewManager(path, app.Keychain{})
	if err != nil {
		return err
	}
	a := fyneapp.NewWithID("app.vpn2port")
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		fyne.Do(a.Quit)
	}()
	u := ui.New(a, m)
	u.Hidden = *hidden
	u.Updates = update.New(filepath.Join(filepath.Dir(path), "update.json"), version.Version)
	if testDir == "" {
		if s, err := app.NewAutostart(); err == nil {
			u.Autostart = &s
			// своя сборка не забирает автозапуск у установленной
			if s.Enabled() && !strings.HasSuffix(version.Version, "-dev") {
				_ = s.Set(true) // программу могли переложить: обновить путь
			}
		}
	}
	window.Store(u)
	u.Run()
	return nil
}
