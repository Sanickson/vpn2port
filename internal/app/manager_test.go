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

func TestHolders(t *testing.T) {
	m, _ := NewManager(filepath.Join(t.TempDir(), "c.json"), fake{})
	m.Linger = 50 * time.Millisecond
	// адрес из диапазона для документации: подключение остаётся «включённым»
	id, _ := m.Save(Profile{Name: "a", Server: "203.0.113.1", User: "u"}, "p", "k")
	defer m.Close()
	active := func(want bool, what string) {
		t.Helper()
		for i := 0; i < 200 && m.State(id).Active() != want; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if m.State(id).Active() != want {
			t.Fatal(what, m.State(id))
		}
	}
	acquire := func() *Lease {
		t.Helper()
		l, err := m.Acquire(id, "p")
		if err != nil {
			t.Fatal(err)
		}
		return l
	}

	a, b := acquire(), acquire()
	active(true, "не включился")
	a.Release()
	a.Release()
	time.Sleep(150 * time.Millisecond)
	active(true, "отключён, пока держит вторая программа")
	b.Release()
	if left := time.Until(m.State(id).LeavingAt); left <= 0 || left > m.Linger {
		t.Fatal("не назначено время отключения", left)
	}
	active(false, "не отключился после последней")

	// пользователь включил сам: уход программы не отключает
	a = acquire()
	m.Connect(id)
	a.Release()
	time.Sleep(150 * time.Millisecond)
	active(true, "отключён у пользователя")

	// «отключить» сильнее всех, а старое право потом ничего не ломает
	a = acquire()
	m.Disconnect(id)
	active(false, "не отключён пользователем")
	b = acquire()
	a.Release()
	time.Sleep(150 * time.Millisecond)
	active(true, "старое право отключило новое")

	// вернулись до конца задержки
	b.Release()
	b = acquire()
	time.Sleep(150 * time.Millisecond)
	active(true, "отключён несмотря на возвращение")
	if _, err := m.Acquire("нет", "p"); err == nil {
		t.Fatal("несуществующий VPN")
	}
}

func TestUnpinAndNames(t *testing.T) {
	m, _ := NewManager(filepath.Join(t.TempDir(), "c.json"), fake{})
	id, _ := m.Save(Profile{Name: "a", Server: "203.0.113.1", User: "u"}, "p", "k")
	defer m.Close()
	m.Connect(id)
	a, _ := m.Acquire(id, "B")
	_, _ = m.Acquire(id, "A")
	_, _ = m.Acquire(id, "A")
	if s := m.State(id); !s.User || strings.Join(s.Programs, ",") != "A,B" {
		t.Fatal(s)
	}
	m.Unpin(id) // программы держат: остаётся
	if s := m.State(id); s.User || !s.Active() {
		t.Fatal(s)
	}
	a.Release()
	m.Disconnect(id)
	m.Connect(id)
	m.Unpin(id) // больше никого: отключается
	if s := m.State(id); s.Active() || len(s.Programs) != 0 {
		t.Fatal(s)
	}
	for n, want := range map[int]string{1: "x", 2: "2 программы", 5: "5 программ", 11: "11 программ", 21: "21 программа"} {
		list := make([]string, n)
		list[0] = "x"
		if got := HoldersLabel(list); got != want {
			t.Error(n, got)
		}
	}
}

// В журнале видно, кто включал и отпускал VPN; повторные запросы одной программы не дублируются.
func TestHolderJournal(t *testing.T) {
	m, _ := NewManager(filepath.Join(t.TempDir(), "c.json"), fake{})
	id, _ := m.Save(Profile{Name: "a", Server: "203.0.113.1", User: "u"}, "p", "k")
	a, _ := m.Acquire(id, "AvianFire")
	b, _ := m.Acquire(id, "AvianFire")
	m.Connect(id)
	m.Unpin(id)
	a.Release()
	b.Release()
	m.Close()
	log := m.Log(id)
	for _, line := range []string{"программа «AvianFire» пользуется VPN", "программа «AvianFire» отпустила VPN",
		"включён вручную", "вам больше не нужен", "выход из vpn2port"} {
		if n := strings.Count(log, line); n != 1 {
			t.Error(line, n, log)
		}
	}
}
