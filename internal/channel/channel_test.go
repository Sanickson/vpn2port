package channel

import (
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sanickson/vpn2port/internal/app"
)

type secrets map[string]string

func (s secrets) Get(k string) (string, error) { return s[k], nil }
func (s secrets) Set(k, v string) error        { s[k] = v; return nil }
func (s secrets) Delete(k string) error        { delete(s, k); return nil }

func TestWindowChannel(t *testing.T) {
	store := secrets{}
	m, err := app.NewManager(filepath.Join(t.TempDir(), "c.json"), store)
	if err != nil {
		t.Fatal(err)
	}
	fromWindow, toServer := io.Pipe()
	fromServer, toWindow := io.Pipe()
	ready := make(chan struct{}, 1)
	s := NewServer(m, toWindow, func() { ready <- struct{}{} })
	m.OnChange = s.Changed
	served := make(chan struct{})
	go func() { s.Serve(fromWindow); close(served) }()

	c, listen, err := NewClient(fromServer, toServer, m.Trace)
	if err != nil {
		t.Fatal(err)
	}
	shown, closed := make(chan struct{}, 1), make(chan struct{})
	listen(func() {}, func() { shown <- struct{}{} }, func() { close(closed) })
	wait := func(ch chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("не дождались: " + what)
		}
	}

	c.Ready()
	wait(ready, "ready")
	s.Show()
	wait(shown, "show")

	if _, err := c.Save(app.Profile{Name: "x"}, "p", "k"); err == nil {
		t.Fatal("неполный профиль принят")
	}
	p := app.Profile{Name: "Склад", Server: "vpn.example.com", User: "u", Rekey: 45}
	id, err := c.Save(p, "пароль", "ключ")
	if err != nil {
		t.Fatal(err)
	}
	// сразу после ответа окно уже видит новый VPN
	if l := c.Profiles(); len(l) != 1 || l[0].ID != id || !c.HasSecrets(id) || store[id+"/password"] != "пароль" {
		t.Fatal(c.Profiles(), store)
	}
	if c.State(id).Status != app.Off || c.FreeSocksPort() == 0 {
		t.Fatal(c.State(id))
	}
	c.Connect(id) // имя не разрешится: подключение запущено и повторяется либо с ошибкой
	if c.State(id).Status == app.Off {
		t.Fatal("подключение не видно")
	}
	c.Disconnect(id)
	if c.State(id).Status != app.Off {
		t.Fatal(c.State(id))
	}
	if c.Log(id) == "" {
		t.Fatal("пустой журнал")
	}
	if err := c.Delete(id); err != nil || len(c.Profiles()) != 0 {
		t.Fatal(err, c.Profiles())
	}

	toServer.Close()
	wait(served, "конец сервера")
	toWindow.Close()
	wait(closed, "конец клиента")
	if _, err := c.Save(p, "p", "k"); err == nil {
		t.Fatal("сохранение без связи")
	}
}
