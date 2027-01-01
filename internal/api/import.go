package api

// Перенос VPN из другой программы. Только добавление и только с согласия пользователя: изменить
// заведённый VPN нельзя, иначе чужая программа подменила бы сервер и получила попытку входа с
// сохранённым паролем.

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Sanickson/vpn2port/internal/access"
	"github.com/Sanickson/vpn2port/internal/app"
)

const maxImport = 50

type imported struct {
	Ref      string   `json:"ref"`
	Name     string   `json:"name"`
	Server   string   `json:"server"`
	User     string   `json:"user"`
	Password string   `json:"password"`
	PSK      string   `json:"psk"`
	Socks    int      `json:"socks"`
	Forwards []string `json:"forwards"`
}

// Imported это судьба присланного VPN.
type Imported struct {
	Ref      string `json:"ref"`
	ID       string `json:"id"`
	Existing bool   `json:"existing,omitempty"`
}

type pendingImport struct {
	access.Import
	c       *conn
	call    int
	program string
	vpns    []imported
}

func (x imported) profile() app.Profile {
	return app.Profile{Name: x.Name, Server: x.Server, User: x.User, Socks: x.Socks, Forwards: x.Forwards, Rekey: 45}
}

// same ищет уже заведённый VPN с тем же сервером и пользователем.
func (s *Server) same(x imported) (id string, ok bool) {
	for _, p := range s.m.Profiles() {
		if strings.EqualFold(p.Server, x.Server) && p.User == x.User {
			return p.ID, true
		}
	}
	return "", false
}

// check проверяет весь список сразу: показывать пользователю половину незачем.
func (s *Server) check(list []imported) error {
	if len(list) == 0 || len(list) > maxImport {
		return fmt.Errorf("нужно от 1 до %d VPN", maxImport)
	}
	seen := map[string]bool{}
	for i := range list {
		x := &list[i]
		x.Name = access.CleanName(x.Name)
		x.Server, x.User = strings.TrimSpace(x.Server), strings.TrimSpace(x.User)
		if x.Ref == "" || seen[x.Ref] {
			return errors.New("у каждого VPN нужен свой ref")
		}
		seen[x.Ref] = true
		// эти строки увидит пользователь: невидимые знаки и простыни в них ни к чему
		if !plain(x.Server, 253) || !plain(x.User, 128) {
			return fmt.Errorf("%s: неверный адрес сервера или пользователь", x.Ref)
		}
		if err := x.profile().Validate(); err != nil {
			return fmt.Errorf("%s: %w", x.Ref, err)
		}
		if _, ok := s.same(*x); !ok && (x.Password == "" || x.PSK == "") {
			return fmt.Errorf("%s: нужны пароль и общий ключ", x.Ref)
		}
	}
	return nil
}

func plain(s string, max int) bool {
	return len([]rune(s)) <= max && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

func (s *Server) importVPNs(c *conn, program access.Program, q request) {
	if err := s.check(q.VPNs); err != nil {
		c.send(reply{ID: q.ID, Error: err.Error()})
		return
	}
	p := &pendingImport{Import: access.Import{ID: secret(), Program: program.Name}, c: c, call: q.ID,
		program: program.ID, vpns: q.VPNs}
	for _, x := range q.VPNs {
		_, exists := s.same(x)
		p.Items = append(p.Items, access.ImportItem{Ref: x.Ref, Name: x.Name, Server: x.Server, User: x.User, Exists: exists})
	}
	s.mu.Lock()
	if len(s.imports) >= maxPending || slices.ContainsFunc(s.imports, func(o *pendingImport) bool { return o.c == c }) {
		s.mu.Unlock()
		c.send(reply{ID: q.ID, Error: "уже есть запрос, ждущий решения"})
		return
	}
	s.imports = append(s.imports, p)
	s.mu.Unlock()
	s.requestsChanged("Программа «" + p.Program + "» предлагает добавить VPN")
}

// Imports это просьбы о переносе, ждущие решения.
func (s *Server) Imports() []access.Import {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []access.Import
	for _, p := range s.imports {
		list = append(list, p.Import)
	}
	return list
}

// freePort оставляет присланный порт, если он свободен, иначе подбирает другой.
func (s *Server) freePort(want int) int {
	used := slices.ContainsFunc(s.m.Profiles(), func(p app.Profile) bool { return p.Socks == want })
	if want > 0 && !used {
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(want)); err == nil {
			l.Close()
			return want
		}
	}
	return s.m.FreeSocksPort()
}

// DecideImport это решение пользователя: refs добавить; пустой список это отказ.
func (s *Server) DecideImport(id string, refs []string) error {
	s.mu.Lock()
	i := slices.IndexFunc(s.imports, func(p *pendingImport) bool { return p.ID == id })
	if i < 0 {
		s.mu.Unlock()
		return nil
	}
	p := s.imports[i]
	s.imports = slices.Delete(s.imports, i, i+1)
	s.mu.Unlock()
	defer s.requestsChanged("")
	if len(refs) == 0 {
		p.c.send(reply{ID: p.call, Error: "пользователь отказал"})
		return nil
	}
	var done []Imported
	var failed error
	for _, x := range p.vpns {
		if !slices.Contains(refs, x.Ref) {
			continue
		}
		vpn, exists := s.same(x)
		if !exists {
			profile := x.profile()
			profile.Socks = s.freePort(x.Socks)
			var err error
			if vpn, err = s.m.Save(profile, x.Password, x.PSK); err != nil {
				failed = fmt.Errorf("%s: %w", x.Name, err)
				continue
			}
		}
		done = append(done, Imported{Ref: x.Ref, ID: vpn, Existing: exists})
	}
	// добавленное сразу разрешено приславшей программе
	if program, ok := s.store.Get(p.program); ok {
		vpns := slices.Clone(program.VPNs)
		for _, x := range done {
			if !slices.Contains(vpns, x.ID) {
				vpns = append(vpns, x.ID)
			}
		}
		if err := s.store.SetVPNs(p.program, vpns); err != nil {
			failed = err
		}
	}
	a := reply{ID: p.call, Imported: done}
	if failed != nil {
		a.Error = failed.Error()
	}
	p.c.send(a)
	return failed
}
