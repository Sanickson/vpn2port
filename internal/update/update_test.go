package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		latest, current string
		want            bool
	}{
		{"v0.1.3", "0.1", true}, {"v0.1", "0.1.3", false}, {"v0.1.10", "0.1.9", true},
		{"v0.2", "0.1.9", true}, {"v0.1.3", "0.1.3", false}, {"v0.1.4", "0.1.3-dev", true},
		{"v0.1.4", "dev", false}, {"мусор", "0.1", false},
	} {
		if got := newer(c.latest, c.current); got != c.want {
			t.Error(c.latest, c.current, got)
		}
	}
}

func TestCheck(t *testing.T) {
	page := PagePrefix + "releases/tag/v0.1.4"
	answer := fmt.Sprintf(`{"tag_name":"v0.1.4","html_url":%q}`, page)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "vpn2port" {
			t.Error("User-Agent", r.Header.Get("User-Agent"))
		}
		fmt.Fprint(w, answer)
	}))
	defer s.Close()
	path := filepath.Join(t.TempDir(), "u.json")
	c := New(path, "0.1.3")
	c.URL = s.URL
	if !c.Stale(time.Now()) {
		t.Fatal("первый раз проверять пора")
	}
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v, p, ok := c.Available(); !ok || v != "0.1.4" || p != page {
		t.Fatal(v, p, ok)
	}
	// результат помнится, раньше чем через сутки не проверяем
	again := New(path, "0.1.3")
	if _, _, ok := again.Available(); !ok || again.Stale(time.Now().Add(23*time.Hour)) || !again.Stale(time.Now().Add(25*time.Hour)) {
		t.Fatal("сутки не соблюдены")
	}
	// чужую страницу не предлагаем
	answer = `{"tag_name":"v9.0","html_url":"https://example.com/x"}`
	_ = c.Check(context.Background())
	if _, _, ok := c.Available(); ok {
		t.Fatal("чужая ссылка принята")
	}
}
