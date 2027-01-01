package api

// Сквозная проверка на тестовом сервере (docs/TESTING.md): настоящий VPN, временный SOCKS5 и запрос
// через него. V2P_SERVER=<сервер> V2P_TARGET=<ip:порт веб-сервера за ним>.

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/net/proxy"

	"github.com/Sanickson/vpn2port/internal/access"
	"github.com/Sanickson/vpn2port/internal/app"
)

func TestServer(t *testing.T) {
	server, target := os.Getenv("V2P_SERVER"), os.Getenv("V2P_TARGET")
	if server == "" {
		t.Skip("нужен тестовый сервер")
	}
	dir := t.TempDir()
	m, _ := app.NewManager(filepath.Join(dir, "c.json"), secrets{})
	m.Linger = 2 * time.Second
	defer m.Close()
	id, err := m.Save(app.Profile{Name: "Тест", Server: server, User: "tester", Rekey: 45},
		"testpass-1234567890", "testkey-1234567890")
	if err != nil {
		t.Fatal(err)
	}
	store, _ := access.Open(filepath.Join(dir, "access.json"))
	s := New(m, store, "test", slog.New(slog.NewTextHandler(os.Stderr, nil)))
	m.OnChange = s.Changed
	path := filepath.Join(dir, "s")
	if err := s.Listen(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	c := dial(t, path)
	c.call("pair", map[string]any{"name": "e2e"})
	if err := s.Decide(s.Requests()[0].ID, true, []string{id}); err != nil {
		t.Fatal(err)
	}
	c.read()
	got := c.call("acquire", map[string]any{"vpn": id})
	if got.Error != "" {
		t.Fatal(got.Error)
	}
	state := func(want string) {
		t.Helper()
		_ = c.c.SetReadDeadline(time.Now().Add(2 * time.Minute))
		for {
			r := nextLine(t, c.in)
			if r.Event == "state" {
				t.Log("состояние:", r.VPN.Status, r.VPN.Error)
				if r.VPN.Status == want {
					return
				}
				if r.VPN.Status == "failed" {
					t.Fatal(r.VPN.Error)
				}
			}
		}
	}
	state("connected")

	get := func() (string, error) {
		d, err := proxy.SOCKS5("tcp", got.Socks, &proxy.Auth{User: got.User, Password: got.Password}, proxy.Direct)
		if err != nil {
			return "", err
		}
		h := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{
			Dial: func(n, a string) (net.Conn, error) { return d.Dial(n, a) }, DisableKeepAlives: true}}
		r, err := h.Get("http://" + target + "/")
		if err != nil {
			return "", err
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		return string(b), err
	}
	for i := range 5 {
		body, err := get()
		if err != nil {
			t.Fatal(i, err)
		}
		if i == 0 {
			t.Logf("ответ через VPN: %d байт, %.60q", len(body), body)
		}
	}

	// пользователь отключил: программа получает off; новый acquire включает снова на том же порту
	go m.Disconnect(id)
	state("off")
	if _, err := get(); err == nil {
		t.Fatal("запрос прошёл при отключённом VPN")
	}
	c.send("acquire", map[string]any{"vpn": id})
	state("connected")
	if _, err := get(); err != nil {
		t.Fatal("после повторного включения: ", err)
	}

	// release: через задержку VPN отключается
	c.send("release", map[string]any{"vpn": id})
	for i := 0; i < 100 && m.State(id).Active(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if m.State(id).Active() {
		t.Fatal("VPN не отпущен")
	}
	t.Log("после release отключён")
}

func nextLine(t *testing.T, in *bufio.Reader) (r reply) {
	t.Helper()
	line, err := in.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(line, &r); err != nil {
		t.Fatal(err)
	}
	return r
}
