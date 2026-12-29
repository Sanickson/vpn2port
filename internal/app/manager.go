package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Sanickson/vpn2port/internal/proxy"
	"github.com/Sanickson/vpn2port/internal/vlog"
	"github.com/Sanickson/vpn2port/internal/vpn"
)

type Status int

const (
	Off Status = iota
	Connecting
	Connected
	Waiting // ждём повтора после обрыва
	Failed
)

type State struct {
	Status  Status
	Address string // адрес внутри VPN
	Error   string
	Since   time.Time
}

// Active: подключение запущено, даже если сейчас связи нет.
func (s State) Active() bool { return s.Status != Off && s.Status != Failed }

const logLines = 500

type conn struct {
	state  State
	log    []string
	cancel context.CancelFunc
	done   chan struct{}
}

type Manager struct {
	path    string
	secrets Secrets

	// OnChange вызывается после изменения списка, состояния или журнала, из любой горутины.
	OnChange func()

	mu       sync.Mutex
	profiles []Profile
	conns    map[string]*conn
}

func NewManager(path string, secrets Secrets) (*Manager, error) {
	list, err := load(path)
	if err != nil {
		return nil, err
	}
	return &Manager{path: path, secrets: secrets, profiles: list, conns: map[string]*conn{}}, nil
}

func (m *Manager) changed() {
	if m.OnChange != nil {
		m.OnChange()
	}
}

func (m *Manager) Profiles() []Profile {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.profiles)
}

func (m *Manager) find(id string) int {
	return slices.IndexFunc(m.profiles, func(p Profile) bool { return p.ID == id })
}

func (m *Manager) conn(id string) *conn {
	c := m.conns[id]
	if c == nil {
		c = &conn{}
		m.conns[id] = c
	}
	return c
}

func (m *Manager) State(id string) State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conn(id).state
}

func (m *Manager) Log(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.conn(id).log, "\n")
}

// FreeSocksPort это первый не занятый профилями и системой порт от 10900.
func (m *Manager) FreeSocksPort() int {
	used := map[int]bool{}
	for _, p := range m.Profiles() {
		used[p.Socks] = true
	}
	for port := 10900; port < 11900; port++ {
		if used[port] {
			continue
		}
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			l.Close()
			return port
		}
	}
	return 0
}

// HasSecrets сообщает, сохранены ли пароль и общий ключ.
func (m *Manager) HasSecrets(id string) bool {
	_, err1 := m.secrets.Get(id + "/password")
	_, err2 := m.secrets.Get(id + "/psk")
	return err1 == nil && err2 == nil
}

var errActive = errors.New("VPN включён: сначала отключите его")

// Save добавляет (пустой ID) или заменяет профиль; пустые пароль и ключ оставляют прежние.
// Настройки включённого VPN не меняются.
func (m *Manager) Save(p Profile, password, psk string) (string, error) {
	if err := p.Validate(); err != nil {
		return "", err
	}
	if p.ID == "" {
		if password == "" || psk == "" {
			return "", errors.New("не заданы пароль и общий ключ")
		}
		p.ID = newID()
	}
	if m.State(p.ID).Active() {
		return "", errActive
	}
	for _, s := range []struct{ key, value string }{{"password", password}, {"psk", psk}} {
		if s.value == "" {
			continue
		}
		if err := m.secrets.Set(p.ID+"/"+s.key, s.value); err != nil {
			return "", fmt.Errorf("связка ключей: %w", err)
		}
	}
	m.mu.Lock()
	list := slices.Clone(m.profiles)
	if i := m.find(p.ID); i >= 0 {
		list[i] = p
	} else {
		list = append(list, p)
	}
	err := save(m.path, list)
	if err == nil {
		m.profiles = list
	}
	m.mu.Unlock()
	m.changed()
	return p.ID, err
}

func (m *Manager) Delete(id string) error {
	if m.State(id).Active() {
		return errActive
	}
	m.mu.Lock()
	i := m.find(id)
	if i < 0 {
		m.mu.Unlock()
		return nil
	}
	list := slices.Delete(slices.Clone(m.profiles), i, i+1)
	err := save(m.path, list)
	if err == nil {
		m.profiles = list
		delete(m.conns, id)
	}
	m.mu.Unlock()
	if err == nil {
		_ = m.secrets.Delete(id + "/password")
		_ = m.secrets.Delete(id + "/psk")
	}
	m.changed()
	return err
}

func (m *Manager) set(id string, f func(s *State)) {
	m.mu.Lock()
	f(&m.conn(id).state)
	m.mu.Unlock()
	m.changed()
}

func (m *Manager) append(id, line string) {
	m.mu.Lock()
	c := m.conn(id)
	c.log = append(c.log, line)
	if n := len(c.log) - logLines; n > 0 {
		c.log = slices.Delete(c.log, 0, n)
	}
	m.mu.Unlock()
	m.changed()
}

// Trace пишет строку о работе самой программы в app.log рядом с настройками (без паролей).
func (m *Manager) Trace(format string, args ...any) {
	f, err := os.OpenFile(filepath.Join(filepath.Dir(m.path), "app.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, time.Now().Format("2006-01-02 15:04:05.000 ")+format+"\n", args...)
}

// journal принимает строки slog в журнал подключения.
type journal struct {
	m  *Manager
	id string
}

func (j journal) Write(p []byte) (int, error) {
	j.m.append(j.id, time.Now().Format("15:04:05 ")+strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// Connect запускает подключение; ошибки до старта (порт занят, нет пароля) видны в состоянии.
func (m *Manager) Connect(id string) {
	m.mu.Lock()
	i := m.find(id)
	if i < 0 || m.conn(id).cancel != nil {
		m.mu.Unlock()
		return
	}
	p := m.profiles[i]
	c := m.conn(id)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	c.cancel, c.done = cancel, done
	c.state = State{Status: Connecting, Since: time.Now()}
	m.mu.Unlock()
	m.changed()
	go m.run(ctx, p, done)
}

func (m *Manager) run(ctx context.Context, p Profile, done chan struct{}) {
	log := vlog.SlogPlain(journal{m, p.ID})
	err := m.serve(ctx, p, log)
	m.mu.Lock()
	c := m.conn(p.ID)
	c.cancel()
	c.cancel = nil
	if err != nil {
		c.state = State{Status: Failed, Error: err.Error(), Since: time.Now()}
	} else {
		c.state = State{}
	}
	m.mu.Unlock()
	close(done)
	if err != nil {
		log.Info("ошибка: " + err.Error())
	} else {
		log.Info("отключено")
	}
}

func (m *Manager) serve(ctx context.Context, p Profile, log *slog.Logger) error {
	password, err := m.secrets.Get(p.ID + "/password")
	if err != nil {
		return fmt.Errorf("пароль из связки ключей: %w", err)
	}
	psk, err := m.secrets.Get(p.ID + "/psk")
	if err != nil {
		return fmt.Errorf("общий ключ из связки ключей: %w", err)
	}
	t := vpn.New(vpn.Config{
		Server: p.Server, User: p.User, Password: password, PSK: psk,
		Rekey: time.Duration(p.Rekey) * time.Minute, Persist: true,
	}, log)
	t.OnEvent = func(e vpn.Event) {
		m.set(p.ID, func(s *State) {
			switch e.Event {
			case "connecting":
				*s = State{Status: Connecting, Since: time.Now(), Error: s.Error}
			case "connected":
				*s = State{Status: Connected, Address: e.Address, Since: time.Now()}
			case "lost":
				*s = State{Status: Waiting, Error: e.Error, Since: time.Now()}
			}
		})
	}
	if p.Socks != 0 {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p.Socks))
		if err != nil {
			return fmt.Errorf("SOCKS5: %w", err)
		}
		defer l.Close()
		go proxy.Socks5(l, t.Dial, log)
	}
	for _, f := range p.Forwards {
		l, err := proxy.ListenForward(f, t.Dial, log)
		if err != nil {
			return err
		}
		defer l.Close()
	}
	return t.Run(ctx)
}

// Disconnect отключает и ждёт прощания с сервером. Для подключения с ошибкой сбрасывает её.
func (m *Manager) Disconnect(id string) {
	m.mu.Lock()
	c := m.conn(id)
	cancel, done := c.cancel, c.done
	if cancel == nil {
		c.state = State{}
	}
	m.mu.Unlock()
	if cancel == nil {
		m.changed()
		return
	}
	cancel()
	<-done
	m.changed()
}

// Close отключает всё (при выходе).
func (m *Manager) Close() {
	var wg sync.WaitGroup
	for _, p := range m.Profiles() {
		wg.Go(func() { m.Disconnect(p.ID) })
	}
	wg.Wait()
}

// ConnectAuto подключает профили с отметкой «при запуске».
func (m *Manager) ConnectAuto() {
	for _, p := range m.Profiles() {
		if p.Auto {
			m.Connect(p.ID)
		}
	}
}
