package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sanickson/vpn2port/internal/access"
	"github.com/Sanickson/vpn2port/internal/app"
)

type secrets map[string]string

func (s secrets) Get(k string) (string, error) { return s[k], nil }
func (s secrets) Set(k, v string) error        { s[k] = v; return nil }
func (s secrets) Delete(k string) error        { delete(s, k); return nil }

type client struct {
	t  *testing.T
	c  net.Conn
	in *bufio.Reader
	n  int
}

func dial(t *testing.T, path string) *client {
	t.Helper()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &client{t: t, c: c, in: bufio.NewReader(c)}
}

func (c *client) send(op string, extra map[string]any) {
	c.n++
	m := map[string]any{"id": c.n, "op": op}
	for k, v := range extra {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	_, _ = c.c.Write(append(b, '\n'))
}

// read это следующий ответ, события state пропускаются.
func (c *client) read() reply {
	c.t.Helper()
	for {
		_ = c.c.SetReadDeadline(time.Now().Add(5 * time.Second))
		line, err := c.in.ReadBytes('\n')
		if err != nil {
			c.t.Fatal(err)
		}
		var r reply
		if err := json.Unmarshal(line, &r); err != nil {
			c.t.Fatal(err)
		}
		if r.Event != "state" {
			return r
		}
	}
}

func (c *client) call(op string, extra map[string]any) reply {
	c.t.Helper()
	c.send(op, extra)
	return c.read()
}

func TestAccessAndHolders(t *testing.T) {
	// короткий путь: у сокета предел около 100 знаков
	dir, err := os.MkdirTemp("", "v2p")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	m, _ := app.NewManager(filepath.Join(dir, "c.json"), secrets{})
	m.Linger = 50 * time.Millisecond
	defer m.Close()
	a, _ := m.Save(app.Profile{Name: "a", Server: "203.0.113.1", User: "u"}, "p", "k")
	b, _ := m.Save(app.Profile{Name: "b", Server: "203.0.113.2", User: "u"}, "p", "k")
	store, err := access.Open(filepath.Join(dir, "access.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := New(m, store, "test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	path := filepath.Join(dir, "api.sock")
	if err := s.Listen(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if New(m, store, "test", s.log).Listen(path) == nil {
		t.Fatal("занятый сокет отобран")
	}
	wait := func(ok func() bool, what string) {
		t.Helper()
		for i := 0; i < 300 && !ok(); i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if !ok() {
			t.Fatal(what)
		}
	}

	c := dial(t, path)
	if r := c.call("hello", nil); r.Version != Version {
		t.Fatal(r)
	}
	for _, op := range []string{"list", "acquire", "release"} {
		if r := c.call(op, map[string]any{"vpn": a}); r.Error == "" {
			t.Fatal("без ключа прошло: " + op)
		}
	}
	if r := c.call("auth", map[string]any{"key": "чужой"}); r.Error == "" {
		t.Fatal("чужой ключ")
	}

	// отказ
	r := c.call("pair", map[string]any{"name": "AvianFire"})
	if r.Event != "pairing" || len(r.Code) != 4 || len(s.Requests()) != 1 || s.Requests()[0].Code != r.Code {
		t.Fatal(r, s.Requests())
	}
	_ = s.Decide(s.Requests()[0].ID, false, nil)
	if r := c.read(); r.Error == "" || r.Key != "" {
		t.Fatal(r)
	}

	// согласие только на a
	c.call("pair", map[string]any{"name": "Avian\nFire"})
	if err := s.Decide(s.Requests()[0].ID, true, []string{a}); err != nil {
		t.Fatal(err)
	}
	key := c.read().Key
	if key == "" || s.Programs()[0].Name != "AvianFire" || s.Programs()[0].Hash != "" {
		t.Fatal(key, s.Programs())
	}
	if f, _ := os.ReadFile(filepath.Join(dir, "access.json")); len(f) == 0 || contains(f, key) {
		t.Fatal("ключ в файле")
	}
	if r := c.call("list", nil); len(r.VPNs) != 1 || r.VPNs[0].ID != a || r.VPNs[0].Status != "off" {
		t.Fatal(r)
	}
	if r := c.call("acquire", map[string]any{"vpn": b}); r.Error == "" {
		t.Fatal("неразрешённый VPN")
	}
	got := c.call("acquire", map[string]any{"vpn": a})
	if got.Error != "" || got.Password == "" || !m.State(a).Active() || !s.Busy() {
		t.Fatal(got, m.State(a))
	}

	// SOCKS5 без пароля не пускает, с паролем пускает до самого VPN (которого нет: отказ 1)
	greet := func(methods byte) (net.Conn, byte) {
		p, err := net.Dial("tcp", got.Socks)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = p.Write([]byte{5, 1, methods})
		h := make([]byte, 2)
		_, _ = io.ReadFull(p, h)
		return p, h[1]
	}
	p, method := greet(0)
	p.Close()
	if method != 0xff {
		t.Fatal("пустил без пароля", method)
	}
	p, _ = greet(2)
	defer p.Close()
	auth := append([]byte{1, byte(len(got.User))}, got.User...)
	auth = append(append(auth, byte(len(got.Password))), got.Password...)
	_, _ = p.Write(auth)
	status := make([]byte, 2)
	_, _ = io.ReadFull(p, status)
	if status[1] != 0 {
		t.Fatal("пароль не принят")
	}

	// обрыв соединения отпускает VPN и закрывает порт
	c.c.Close()
	wait(func() bool { return !m.State(a).Active() }, "VPN не отпущен")
	if _, err := net.DialTimeout("tcp", got.Socks, time.Second); err == nil {
		t.Fatal("порт остался открыт")
	}

	// с тем же ключом без запроса; отзыв рвёт соединение
	c = dial(t, path)
	if r := c.call("auth", map[string]any{"key": key}); r.Error != "" {
		t.Fatal(r)
	}
	c.call("acquire", map[string]any{"vpn": a})
	if err := s.Revoke(s.Programs()[0].ID); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return !m.State(a).Active() && !s.Busy() }, "отзыв не отпустил")
	if r := dial(t, path).call("auth", map[string]any{"key": key}); r.Error == "" {
		t.Fatal("отозванный ключ принят")
	}
}

func contains(b []byte, s string) bool { return bytes.Contains(b, []byte(s)) }

func TestImport(t *testing.T) {
	dir, err := os.MkdirTemp("", "v2p")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	store := secrets{}
	m, _ := app.NewManager(filepath.Join(dir, "c.json"), store)
	old, _ := m.Save(app.Profile{Name: "мой", Server: "vpn.example.com", User: "u", Socks: 10950}, "мой-пароль", "k")
	keys, _ := access.Open(filepath.Join(dir, "access.json"))
	s := New(m, keys, "test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	path := filepath.Join(dir, "api.sock")
	if err := s.Listen(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c := dial(t, path)
	item := func(ref, server string, socks int) map[string]any {
		return map[string]any{"ref": ref, "name": ref, "server": server, "user": "u", "password": "p-" + ref, "psk": "k", "socks": socks}
	}
	list := map[string]any{"vpns": []any{item("same", "VPN.example.com", 0), item("new", "a.example.com", 10950), item("skip", "b.example.com", 0)}}
	if r := c.call("import", list); r.Error == "" {
		t.Fatal("перенос без доступа")
	}
	c.call("pair", map[string]any{"name": "AvianFire"})
	// доступ без единого VPN: переносить можно и в пустую программу
	if err := s.Decide(s.Requests()[0].ID, true, nil); err != nil || c.read().Key == "" {
		t.Fatal(err)
	}
	if r := c.call("import", map[string]any{"vpns": []any{map[string]any{"ref": "x", "name": "x", "server": "c", "user": "u"}}}); r.Error == "" {
		t.Fatal("новый VPN без пароля")
	}
	if r := c.call("import", map[string]any{"vpns": []any{item("x", "a.example.com\nложная строка", 0)}}); r.Error == "" {
		t.Fatal("перевод строки в адресе")
	}

	wait := func() access.Import {
		for i := 0; i < 300 && len(s.Imports()) == 0; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if len(s.Imports()) != 1 {
			t.Fatal("нет запроса")
		}
		return s.Imports()[0]
	}
	c.send("import", list)
	q := wait()
	if !q.Items[0].Exists || q.Items[1].Exists || len(m.Profiles()) != 1 || !s.Busy() {
		t.Fatal(q, m.Profiles())
	}
	_ = s.DecideImport(q.ID, nil)
	if r := c.read(); r.Error == "" || len(m.Profiles()) != 1 {
		t.Fatal(r)
	}
	c.send("import", list)
	if err := s.DecideImport(wait().ID, []string{"same", "new"}); err != nil {
		t.Fatal(err)
	}
	r := c.read()
	if len(r.Imported) != 2 || r.Imported[0].ID != old || !r.Imported[0].Existing || r.Imported[1].Existing {
		t.Fatal(r)
	}
	all := m.Profiles()
	if len(all) != 2 || all[0].Server != "vpn.example.com" || store[old+"/password"] != "мой-пароль" {
		t.Fatal("имеющийся VPN изменён", all)
	}
	added := all[1]
	if added.Socks == 10950 || added.Socks == 0 || store[added.ID+"/password"] != "p-new" {
		t.Fatal(added, store)
	}
	if got := c.call("list", nil); len(got.VPNs) != 2 {
		t.Fatal("перенесённые не разрешены", got)
	}
}
