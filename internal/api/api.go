// Package api это сокет для других программ: попросить доступ, увидеть разрешённые VPN, подключить
// и отпустить. Настройки и пароли через него не передаются. Протокол: readme/APP.md.
package api

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/big"
	"net"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/Sanickson/vpn2port/internal/access"
	"github.com/Sanickson/vpn2port/internal/app"
	"github.com/Sanickson/vpn2port/internal/proxy"
)

// Version это версия протокола.
const Version = 1

const (
	maxPending = 3
	maxLine    = 64 << 10
	writeWait  = 5 * time.Second
)

type request struct {
	ID      int    `json:"id"`
	Op      string `json:"op"`
	Name    string `json:"name,omitempty"`
	Key     string `json:"key,omitempty"`
	VPN     string `json:"vpn,omitempty"`
	Version int    `json:"version,omitempty"`

	VPNs []imported `json:"vpns,omitempty"` // import
}

type VPN struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type reply struct {
	ID    int    `json:"id,omitempty"`
	Event string `json:"event,omitempty"` // pairing, state
	Error string `json:"error,omitempty"`

	Version int    `json:"version,omitempty"`
	App     string `json:"app,omitempty"`
	Code    string `json:"code,omitempty"`
	Key     string `json:"key,omitempty"`
	VPNs    []VPN  `json:"vpns,omitempty"`
	VPN     *VPN   `json:"vpn,omitempty"`

	Socks    string `json:"socks,omitempty"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`

	Imported []Imported `json:"imported,omitempty"`
}

var statuses = map[app.Status]string{
	app.Off: "off", app.Connecting: "connecting", app.Connected: "connected",
	app.Waiting: "waiting", app.Failed: "failed",
}

type held struct {
	lease *app.Lease
	socks net.Listener
	addr  string
	user  string
	pass  string
	sent  VPN // последнее отправленное состояние
}

type conn struct {
	c  net.Conn
	wr sync.Mutex

	// под Server.mu
	program string // ID после входа
	held    map[string]*held
}

func (c *conn) send(r reply) {
	c.wr.Lock()
	defer c.wr.Unlock()
	b, _ := json.Marshal(r)
	_ = c.c.SetWriteDeadline(time.Now().Add(writeWait))
	if _, err := c.c.Write(append(b, '\n')); err != nil {
		c.c.Close() // не читает: отключаем, чтобы не задерживать остальных
	}
}

type pending struct {
	access.Request
	c    *conn
	call int
}

type Server struct {
	m       *app.Manager
	store   *access.Store
	log     *slog.Logger
	appName string

	// OnRequest вызывается, когда появилась или пропала просьба или изменились права; notice это
	// текст уведомления о новой просьбе.
	OnRequest func(notice string)
	// Show открывает окно по просьбе программы.
	Show func()

	mu      sync.Mutex
	conns   map[*conn]bool
	pending []*pending
	imports []*pendingImport
	l       net.Listener
	changes chan struct{}
	done    chan struct{}
}

func New(m *app.Manager, store *access.Store, version string, log *slog.Logger) *Server {
	return &Server{m: m, store: store, log: log, appName: version, conns: map[*conn]bool{},
		changes: make(chan struct{}, 1), done: make(chan struct{})}
}

// Listen открывает сокет; оставшийся от упавшей программы файл убирается, занятый живой нет.
func (s *Server) Listen(path string) error {
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return errors.New("сокет занят другой копией программы")
	}
	if fi, err := os.Lstat(path); err == nil {
		// убираем только сокет: не файл, случайно оказавшийся на этом месте (Windows видит его иначе)
		if fi.Mode().IsRegular() && fi.Size() > 0 {
			return fmt.Errorf("%s занят обычным файлом", path)
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return err
	}
	s.l = l
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	go func() {
		for {
			select {
			case <-s.done:
				return
			case <-s.changes:
				s.push()
				time.Sleep(100 * time.Millisecond)
			}
		}
	}()
	return nil
}

// Close закрывает сокет и отпускает всё, что держали программы.
func (s *Server) Close() {
	if s.l == nil {
		return
	}
	close(s.done)
	s.l.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		c.c.Close()
	}
}

// Changed сообщает, что состояния VPN изменились; не ждёт.
func (s *Server) Changed() {
	select {
	case s.changes <- struct{}{}:
	default:
	}
}

// Busy сообщает, что программа держит VPN или ждёт решения о доступе.
func (s *Server) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) > 0 || len(s.imports) > 0 {
		return true
	}
	for c := range s.conns {
		if len(c.held) > 0 {
			return true
		}
	}
	return false
}

func (s *Server) vpn(p app.Profile) VPN {
	st := s.m.State(p.ID)
	return VPN{ID: p.ID, Name: p.Name, Status: statuses[st.Status], Error: st.Error}
}

// push шлёт программам изменения состояния тех VPN, что они держат.
func (s *Server) push() {
	type out struct {
		c *conn
		r reply
	}
	var list []out
	profiles := s.m.Profiles()
	s.mu.Lock()
	for c := range s.conns {
		for _, p := range profiles {
			h := c.held[p.ID]
			if h == nil {
				continue
			}
			if v := s.vpn(p); v != h.sent {
				h.sent = v
				list = append(list, out{c, reply{Event: "state", VPN: &v}})
			}
		}
	}
	s.mu.Unlock()
	for _, o := range list {
		o.c.send(o.r)
	}
}

func (s *Server) serve(nc net.Conn) {
	c := &conn{c: nc, held: map[string]*held{}}
	s.mu.Lock()
	s.conns[c] = true
	s.mu.Unlock()
	defer s.drop(c)
	in := bufio.NewScanner(nc)
	in.Buffer(make([]byte, 4096), maxLine)
	for in.Scan() {
		var q request
		if json.Unmarshal(in.Bytes(), &q) != nil {
			return
		}
		s.handle(c, q)
	}
}

// drop отпускает всё, что держало закрывшееся соединение.
func (s *Server) drop(c *conn) {
	nc := c.c
	nc.Close()
	s.mu.Lock()
	delete(s.conns, c)
	var gone []*held
	for _, h := range c.held {
		gone = append(gone, h)
	}
	clear(c.held)
	n := len(s.pending) + len(s.imports)
	s.pending = slices.DeleteFunc(s.pending, func(p *pending) bool { return p.c == c })
	s.imports = slices.DeleteFunc(s.imports, func(p *pendingImport) bool { return p.c == c })
	asked := n != len(s.pending)+len(s.imports)
	s.mu.Unlock()
	for _, h := range gone {
		h.close()
	}
	if asked {
		s.requestsChanged("")
	}
}

func (h *held) close() {
	h.socks.Close()
	h.lease.Release()
}

func (s *Server) requestsChanged(notice string) {
	if s.OnRequest != nil {
		s.OnRequest(notice)
	}
}

// program это вошедшая программа с нынешними правами.
func (s *Server) program(c *conn) (access.Program, bool) {
	s.mu.Lock()
	id := c.program
	s.mu.Unlock()
	return s.store.Get(id)
}

func (s *Server) handle(c *conn, q request) {
	a := reply{ID: q.ID}
	fail := func(text string) { a.Error = text; c.send(a) }
	switch q.Op {
	case "hello":
		a.Version, a.App = Version, s.appName
	case "show":
		if s.Show != nil {
			s.Show()
		}
	case "pair":
		s.pair(c, q) // ответ придёт после решения пользователя
		return
	case "auth":
		p, ok := s.store.Check(q.Key)
		if !ok {
			fail("ключ не принят")
			return
		}
		s.mu.Lock()
		c.program = p.ID
		s.mu.Unlock()
	case "list", "acquire", "release", "import":
		p, ok := s.program(c)
		if !ok {
			fail("нет доступа")
			return
		}
		if q.Op == "import" {
			s.importVPNs(c, p, q) // ответ придёт после решения пользователя
			return
		}
		if q.Op == "list" {
			a.VPNs = []VPN{}
			for _, x := range s.m.Profiles() {
				if p.Allowed(x.ID) {
					a.VPNs = append(a.VPNs, s.vpn(x))
				}
			}
			break
		}
		if q.Op == "release" {
			s.release(c, q.VPN)
			break
		}
		if !p.Allowed(q.VPN) {
			fail("этот VPN не разрешён")
			return
		}
		h, err := s.acquire(c, q.VPN, p.Name)
		if err != nil {
			fail(err.Error())
			return
		}
		a.Socks, a.User, a.Password = h.addr, h.user, h.pass
		c.send(a)
		s.mu.Lock()
		h.sent = VPN{} // прислать нынешнее состояние, даже если оно уже отправлялось
		s.mu.Unlock()
		s.Changed()
		return
	default:
		fail("неизвестная команда")
		return
	}
	c.send(a)
}

func secret() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// acquire включает VPN и открывает для этой программы свой SOCKS5 с паролем.
func (s *Server) acquire(c *conn, id, program string) (*held, error) {
	s.mu.Lock()
	h := c.held[id]
	s.mu.Unlock()
	if h != nil {
		// повторная просьба: VPN могли отключить, берём право заново
		lease, err := s.m.Acquire(id, program)
		if err != nil {
			return nil, err
		}
		h.lease.Release()
		h.lease = lease
		return h, nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	lease, err := s.m.Acquire(id, program)
	if err != nil {
		l.Close()
		return nil, err
	}
	h = &held{lease: lease, socks: l, addr: l.Addr().String(), user: "v2p", pass: secret()}
	go proxy.Socks5Auth(l, h.user, h.pass, s.dialer(id), s.log)
	s.mu.Lock()
	c.held[id] = h
	s.mu.Unlock()
	return h, nil
}

func (s *Server) release(c *conn, id string) {
	s.mu.Lock()
	h := c.held[id]
	delete(c.held, id)
	s.mu.Unlock()
	if h != nil {
		h.close()
	}
}

func code() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(10000))
	return fmt.Sprintf("%04d", n)
}

func (s *Server) pair(c *conn, q request) {
	name := access.CleanName(q.Name)
	p := &pending{Request: access.Request{ID: secret(), Name: name, Code: code()}, c: c, call: q.ID}
	s.mu.Lock()
	switch {
	case name == "":
		s.mu.Unlock()
		c.send(reply{ID: q.ID, Error: "не задано название программы"})
		return
	case len(s.pending) >= maxPending || slices.ContainsFunc(s.pending, func(x *pending) bool { return x.c == c }):
		s.mu.Unlock()
		c.send(reply{ID: q.ID, Error: "уже есть запрос, ждущий решения"})
		return
	}
	s.pending = append(s.pending, p)
	s.mu.Unlock()
	c.send(reply{ID: q.ID, Event: "pairing", Code: p.Code})
	s.requestsChanged("Программа «" + p.Name + "» просит доступ к VPN")
}

// Requests это просьбы, ждущие решения.
func (s *Server) Requests() []access.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []access.Request
	for _, p := range s.pending {
		list = append(list, p.Request)
	}
	return list
}

// Programs это программы с доступом.
func (s *Server) Programs() []access.Program { return s.store.List() }

// Decide это решение пользователя. Доступ можно дать и без единого VPN: программа предложит свои.
func (s *Server) Decide(id string, allow bool, vpns []string) error {
	s.mu.Lock()
	i := slices.IndexFunc(s.pending, func(p *pending) bool { return p.ID == id })
	if i < 0 {
		s.mu.Unlock()
		return nil
	}
	p := s.pending[i]
	s.pending = slices.Delete(s.pending, i, i+1)
	s.mu.Unlock()
	defer s.requestsChanged("")
	if !allow {
		p.c.send(reply{ID: p.call, Error: "пользователь отказал"})
		return nil
	}
	program, key, err := s.store.Add(p.Name, vpns)
	if err != nil {
		p.c.send(reply{ID: p.call, Error: "не удалось сохранить доступ"})
		return err
	}
	s.mu.Lock()
	p.c.program = program.ID
	s.mu.Unlock()
	p.c.send(reply{ID: p.call, Key: key})
	return nil
}

// SetAllowed меняет разрешённые программе VPN и отпускает те, что больше не разрешены.
func (s *Server) SetAllowed(program string, vpns []string) error {
	if err := s.store.SetVPNs(program, vpns); err != nil {
		return err
	}
	s.mu.Lock()
	var gone []*held
	for c := range s.conns {
		if c.program != program {
			continue
		}
		for id, h := range c.held {
			if !slices.Contains(vpns, id) {
				gone = append(gone, h)
				delete(c.held, id)
			}
		}
	}
	s.mu.Unlock()
	for _, h := range gone {
		h.close()
	}
	s.requestsChanged("")
	return nil
}

// Revoke отзывает доступ и рвёт соединения программы.
func (s *Server) Revoke(program string) error {
	if err := s.store.Revoke(program); err != nil {
		return err
	}
	s.mu.Lock()
	for c := range s.conns {
		if c.program == program {
			c.c.Close() // drop отпустит всё
		}
	}
	s.mu.Unlock()
	s.requestsChanged("")
	return nil
}

func (s *Server) dialer(id string) proxy.Dialer {
	return func(ctx context.Context, host string, port uint16) (net.Conn, error) {
		return s.m.Dial(ctx, id, host, port)
	}
}
