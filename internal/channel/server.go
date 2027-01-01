package channel

import (
	"bufio"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/Sanickson/vpn2port/internal/access"
	"github.com/Sanickson/vpn2port/internal/app"
)

// Access это то, что окну нужно от сокета других программ.
type Access interface {
	Programs() []access.Program
	Requests() []access.Request
	Decide(request string, allow bool, vpns []string) error
	Imports() []access.Import
	DecideImport(request string, refs []string) error
	SetAllowed(program string, vpns []string) error
	Revoke(program string) error
}

// Server это сторона фона для одного окна.
type Server struct {
	// Access это доступ других программ; nil: его нет. Задаётся до Serve.
	Access Access

	m     *app.Manager
	ready func()

	mu  sync.Mutex // порядок сообщений: снимок берётся под ним, старый не придёт после нового
	out *json.Encoder

	changes chan struct{}
}

// NewServer; ready вызывается, когда окно показано.
func NewServer(m *app.Manager, w io.Writer, ready func()) *Server {
	return &Server{m: m, ready: ready, out: json.NewEncoder(w), changes: make(chan struct{}, 1)}
}

// Changed сообщает, что список или состояния изменились. Не ждёт: окно может не читать.
func (s *Server) Changed() {
	select {
	case s.changes <- struct{}{}:
	default:
	}
}

// Show просит окно выйти вперёд.
func (s *Server) Show() { s.send(message{Kind: kindShow}) }

func (s *Server) send(m message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.out.Encode(m)
}

func (s *Server) sendState() {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := message{Kind: kindState, Version: Version, Profiles: s.m.Profiles(), States: map[string]app.State{}}
	for _, p := range m.Profiles {
		m.States[p.ID] = s.m.State(p.ID)
	}
	if s.Access != nil {
		m.Programs, m.Requests, m.Imports = s.Access.Programs(), s.Access.Requests(), s.Access.Imports()
	}
	_ = s.out.Encode(m)
}

// Serve отвечает окну, пока оно не закроет канал.
func (s *Server) Serve(r io.Reader) {
	done := make(chan struct{})
	defer close(done)
	s.sendState()
	go func() {
		for {
			select {
			case <-done:
				return
			case <-s.changes:
				s.sendState()
				time.Sleep(100 * time.Millisecond)
			}
		}
	}()
	in := json.NewDecoder(bufio.NewReader(r))
	for {
		var q request
		if in.Decode(&q) != nil {
			return
		}
		if q.Op == opReady {
			if s.ready != nil {
				s.ready()
			}
			continue
		}
		go s.handle(q) // отключение ждёт прощания с сервером: остальное не задерживать
	}
}

func (s *Server) handle(q request) {
	a := message{Kind: kindReply, ID: q.ID}
	var err error
	switch q.Op {
	case opSave:
		if q.Profile != nil {
			a.Text, err = s.m.Save(*q.Profile, q.Password, q.PSK)
		}
	case opDelete:
		err = s.m.Delete(q.VPN)
	case opConnect:
		s.m.Connect(q.VPN)
	case opDisconnect:
		s.m.Disconnect(q.VPN)
	case opUnpin:
		s.m.Unpin(q.VPN)
	case opLog:
		a.Text = s.m.Log(q.VPN)
	case opFreePort:
		a.Port = s.m.FreeSocksPort()
	case opHasSecrets:
		a.Yes = s.m.HasSecrets(q.VPN)
	case opDecide, opImport, opAllow, opRevoke:
		if s.Access == nil {
			break
		}
		switch q.Op {
		case opDecide:
			err = s.Access.Decide(q.Target, q.Allow, q.VPNs)
		case opImport:
			err = s.Access.DecideImport(q.Target, q.VPNs)
		case opAllow:
			err = s.Access.SetAllowed(q.Target, q.VPNs)
		default:
			err = s.Access.Revoke(q.Target)
		}
	}
	if err != nil {
		a.Error = err.Error()
	}
	// сначала новое состояние, потом ответ: получив ответ, окно уже видит изменения
	if q.Op != opLog && q.Op != opFreePort && q.Op != opHasSecrets {
		s.sendState()
	}
	s.send(a)
}
