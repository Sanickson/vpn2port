// Package agent это фоновая часть программы: значок в трее, уведомления, подключения и запуск
// окна отдельным процессом. Оконную библиотеку Fyne не использует: ради этого фон и отделён.
package agent

import (
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"fyne.io/systray"

	"github.com/Sanickson/vpn2port/internal/api"
	"github.com/Sanickson/vpn2port/internal/app"
	"github.com/Sanickson/vpn2port/internal/channel"
	"github.com/Sanickson/vpn2port/internal/icon"
)

// WindowFlag запускает программу процессом окна.
const WindowFlag = "--window"

type window struct {
	server *channel.Server
	stdin  io.Closer
	cmd    *exec.Cmd
	done   chan struct{}
}

// idleQuit это сколько запущенная программой vpn2port ждёт без дела, прежде чем выйти.
const idleQuit = 3 * time.Minute

type Agent struct {
	m       *app.Manager
	api     *api.Server
	changes chan struct{}
	show    chan struct{}
	seen    map[string]seenState

	mu      sync.Mutex
	win     *window
	quit    bool
	touched bool // пользователь сам пользовался программой: сама она не выйдет

	shown string        // что уже в меню
	menu  chan struct{} // закрывается перед новым меню
}

// New; server может быть nil: сокет для других программ не открылся.
func New(m *app.Manager, server *api.Server) *Agent {
	return &Agent{m: m, api: server, changes: make(chan struct{}, 1), show: make(chan struct{}, 1), seen: map[string]seenState{}}
}

// Show открывает окно по просьбе пользователя или выносит открытое вперёд; можно звать до Run и из
// любой горутины.
func (a *Agent) Show() {
	a.touch()
	a.open()
}

func (a *Agent) touch() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.touched = true
}

// open открывает окно по просьбе программы.
func (a *Agent) open() {
	select {
	case a.show <- struct{}{}:
	default:
	}
}

// Options это то, как запущена программа.
type Options struct {
	Hidden bool // без окна
	// ForClient: запущена другой программой и выйдет сама, когда станет не нужна.
	ForClient bool
}

// idle сообщает, что программой никто не пользуется.
func (a *Agent) idle() bool {
	a.mu.Lock()
	used := a.touched || a.win != nil
	a.mu.Unlock()
	return !used && !a.m.Busy() && (a.api == nil || !a.api.Busy())
}

func (a *Agent) quitWhenIdle() {
	since := time.Now()
	for range time.Tick(10 * time.Second) {
		if !a.idle() {
			since = time.Now()
		} else if time.Since(since) >= idleQuit {
			a.m.Trace("выход: запускалась другой программой и больше не нужна")
			systray.Quit()
			return
		}
	}
}

// Run живёт в трее до «Выхода»; подключения к этому моменту отключены.
func (a *Agent) Run(o Options) {
	if o.ForClient {
		o.Hidden = true
	}
	if a.api != nil {
		a.api.Show = a.open
		a.api.OnRequest = func(notice string) {
			if notice != "" {
				send("vpn2port", notice)
				a.open()
			}
			if w := a.window(); w != nil {
				w.server.Changed()
			}
		}
	}
	a.m.OnChange = func() {
		select {
		case a.changes <- struct{}{}:
		default:
		}
	}
	var once sync.Once
	stop := func() {
		once.Do(func() {
			a.mu.Lock()
			a.quit = true
			a.mu.Unlock()
			a.closeWindow()
			if a.api != nil {
				a.api.Close()
			}
			a.m.Close()
		})
	}
	prepare(a.Show)
	systray.Run(func() {
		systray.SetTooltip("vpn2port")
		a.refresh()
		if !o.Hidden && !launchedAtLogin() {
			a.Show()
		}
		go func() {
			for range a.show {
				a.openWindow()
			}
		}()
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		go func() {
			<-signals
			stop()
			systray.Quit()
		}()
		go a.m.ConnectAuto()
		if o.ForClient {
			go a.quitWhenIdle()
		}
		// изменения приходят пачками (журнал): разбираем не чаще 5 раз в секунду
		go func() {
			for range a.changes {
				a.notify()
				a.refresh()
				if a.api != nil {
					a.api.Changed()
				}
				if w := a.window(); w != nil {
					w.server.Changed()
				}
				time.Sleep(200 * time.Millisecond)
			}
		}()
	}, stop)
	stop()
}

func (a *Agent) window() *window {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.win
}

func (a *Agent) openWindow() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.quit {
		return
	}
	if w := a.win; w != nil {
		yield(w.cmd.Process.Pid)
		go w.server.Show()
		return
	}
	w, err := a.startWindow()
	if err != nil {
		a.m.Trace("окно не запустилось: %v", err)
		return
	}
	a.win = w
}

func (a *Agent) startWindow() (*window, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, WindowFlag)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pid := cmd.Process.Pid
	w := &window{stdin: stdin, cmd: cmd, done: make(chan struct{})}
	w.server = channel.NewServer(a.m, stdin, func() { yield(pid) })
	if a.api != nil {
		w.server.Access = a.api
	}
	go func() {
		w.server.Serve(stdout)
		if err := cmd.Wait(); err != nil {
			a.m.Trace("окно завершилось: %v", err)
		}
		a.mu.Lock()
		if a.win == w {
			a.win = nil
		}
		a.mu.Unlock()
		close(w.done)
	}()
	return w, nil
}

// closeWindow закрывает канал: окно выходит само; не вышло за несколько секунд, завершаем.
func (a *Agent) closeWindow() {
	w := a.window()
	if w == nil {
		return
	}
	_ = w.stdin.Close()
	select {
	case <-w.done:
	case <-time.After(5 * time.Second):
		_ = w.cmd.Process.Kill()
	}
}

func trayIcon(c color.NRGBA) []byte {
	if runtime.GOOS == "windows" {
		return icon.ICO(c)
	}
	return icon.PNG(c)
}

type entry struct {
	id, title, tooltip string
	shape              icon.Shape  // кто управляет
	color              color.NRGBA // состояние
}

// entries это пункты VPN и общий цвет значка.
func entries(profiles []app.Profile, state func(string) app.State) (list []entry, overall color.NRGBA) {
	overall = icon.Gray
	for _, p := range profiles {
		s := state(p.ID)
		e := entry{id: p.ID, title: p.Name, color: icon.Gray, tooltip: strings.Join(s.Programs, ", ")}
		if !s.User && len(s.Programs) > 0 {
			e.shape = icon.Arrows
		}
		if label := app.HoldersLabel(s.Programs); label != "" {
			e.title += "  —  " + label
		}
		switch s.Status {
		case app.Connected:
			e.color = icon.Green
			if overall == icon.Gray {
				overall = icon.Green
			}
		case app.Connecting, app.Waiting:
			e.color, overall = icon.Orange, icon.Orange
		case app.Failed:
			e.color = icon.Red
		}
		list = append(list, e)
	}
	return list, overall
}

// toggle это щелчок по VPN в меню: управляет только «включил сам», программы не обрывает.
func (a *Agent) toggle(id string) {
	a.touch()
	if s := a.m.State(id); s.User && s.Active() {
		a.m.Unpin(id)
	} else {
		a.m.Connect(id)
	}
}

func markIcon(s icon.Shape, c color.NRGBA) []byte {
	if runtime.GOOS == "windows" {
		return icon.WrapICO(icon.Mark(s, c))
	}
	return icon.Mark(s, c)
}

// refresh перестраивает меню и значок, если изменилось то, что в них видно.
func (a *Agent) refresh() {
	list, overall := entries(a.m.Profiles(), a.m.State)
	var signature strings.Builder
	for _, e := range list {
		fmt.Fprintln(&signature, e.id, e.title, e.tooltip, e.shape, e.color)
	}
	fmt.Fprintln(&signature, overall)
	if signature.String() == a.shown {
		return
	}
	a.shown = signature.String()

	if a.menu != nil {
		close(a.menu)
	}
	done := make(chan struct{})
	a.menu = done
	on := func(item *systray.MenuItem, f func()) {
		go func() {
			for {
				select {
				case <-done:
					return
				case <-item.ClickedCh:
					go f()
				}
			}
		}()
	}
	systray.ResetMenu()
	for _, e := range list {
		item := systray.AddMenuItem(e.title, e.tooltip)
		item.SetIcon(markIcon(e.shape, e.color))
		on(item, func() { a.toggle(e.id) })
	}
	if len(list) > 0 {
		systray.AddSeparator()
	}
	on(systray.AddMenuItem("Открыть vpn2port", ""), a.Show)
	on(systray.AddMenuItem("Выход", ""), systray.Quit)
	systray.SetIcon(trayIcon(overall))
	showMenuImages()
}
