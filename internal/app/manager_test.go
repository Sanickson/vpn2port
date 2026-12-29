package app

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fake map[string]string

func (f fake) Get(k string) (string, error) {
	v, ok := f[k]
	if !ok {
		return "", errors.New("нет")
	}
	return v, nil
}
func (f fake) Set(k, v string) error { f[k] = v; return nil }
func (f fake) Delete(k string) error { delete(f, k); return nil }

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d", "config.json")
	sec := fake{}
	m, err := NewManager(path, sec)
	if err != nil {
		t.Fatal(err)
	}
	p := Profile{Name: "a", Server: "s", User: "u", Forwards: []string{"3050:db:3050"}}
	if _, err := m.Save(p, "", ""); err == nil {
		t.Fatal("новый профиль без паролей принят")
	}
	id, err := m.Save(p, "pass-secret", "psk-secret")
	if err != nil {
		t.Fatal(err)
	}
	p.ID, p.Name = id, "b"
	if _, err := m.Save(p, "", ""); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "secret") {
		t.Fatal("пароль попал в файл")
	}
	m2, err := NewManager(path, sec)
	if err != nil || len(m2.Profiles()) != 1 || m2.Profiles()[0].Name != "b" || !m2.HasSecrets(id) {
		t.Fatal(err, m2.Profiles())
	}
	if err := m2.Delete(id); err != nil || len(m2.Profiles()) != 0 || len(sec) != 0 {
		t.Fatal(err, sec)
	}
}

func TestValidate(t *testing.T) {
	for _, bad := range []string{"x", "3050:db", "0:db:1", "1::2", "1:db:99999"} {
		p := Profile{Name: "a", Server: "s", User: "u", Forwards: []string{bad}}
		if p.Validate() == nil {
			t.Error("принято:", bad)
		}
	}
}

func TestBusyPortFails(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port, _ := strconv.Atoi(l.Addr().String()[strings.LastIndex(l.Addr().String(), ":")+1:])
	m, _ := NewManager(filepath.Join(t.TempDir(), "c.json"), fake{})
	id, _ := m.Save(Profile{Name: "a", Server: "127.0.0.1", User: "u", Socks: port}, "p", "k")
	m.Connect(id)
	for i := 0; i < 100 && m.State(id).Status != Failed; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if s := m.State(id); s.Status != Failed || !strings.Contains(s.Error, "SOCKS5") {
		t.Fatal(s)
	}
	m.Close()
	if m.State(id).Status != Off {
		t.Fatal("состояние не сброшено")
	}
}

func TestActiveIsReadOnly(t *testing.T) {
	m, _ := NewManager(filepath.Join(t.TempDir(), "c.json"), fake{})
	// адрес из диапазона для документации: ответа нет, подключение остаётся «включённым»
	id, _ := m.Save(Profile{Name: "a", Server: "203.0.113.1", User: "u"}, "p", "k")
	m.Connect(id)
	defer m.Close()
	if _, err := m.Save(Profile{ID: id, Name: "b", Server: "x", User: "u"}, "", ""); err == nil {
		t.Fatal("включённый VPN изменён")
	}
	if err := m.Delete(id); err == nil {
		t.Fatal("включённый VPN удалён")
	}
	m.Disconnect(id)
	if err := m.Delete(id); err != nil {
		t.Fatal(err)
	}
}
