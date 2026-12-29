package ui

// Снимки окон для просмотра: V2P_SHOT=<папка> go test ./internal/ui

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/Sanickson/vpn2port/internal/app"
	"github.com/Sanickson/vpn2port/internal/update"
)

type secrets map[string]string

func (s secrets) Get(k string) (string, error) { return s[k], nil }
func (s secrets) Set(k, v string) error        { s[k] = v; return nil }
func (s secrets) Delete(k string) error        { delete(s, k); return nil }

// forced задаёт светлый или тёмный вариант для снимка.
type forced struct {
	fyne.Theme
	v fyne.ThemeVariant
}

func (f forced) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return f.Theme.Color(n, f.v)
}

func TestShots(t *testing.T) {
	a := test.NewTempApp(t)
	m, err := app.NewManager(filepath.Join(t.TempDir(), "c.json"), secrets{})
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("V2P_SHOT")
	shot := func(w fyne.Window, name string) {
		if dir == "" {
			return
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_ = png.Encode(f, w.Canvas().Capture())
	}
	u := New(a, m)
	if os.Getenv("V2P_LIGHT") != "" {
		a.Settings().SetTheme(forced{compact{theme.DefaultTheme()}, theme.VariantLight})
	} else {
		a.Settings().SetTheme(forced{compact{theme.DefaultTheme()}, theme.VariantDark})
	}
	u.Autostart = &app.Autostart{Exe: "/x", OS: "linux", Home: t.TempDir()}
	u.showAutostart(true)
	cache := filepath.Join(t.TempDir(), "u.json")
	_ = os.WriteFile(cache, []byte(`{"latest":"v0.1.5","page":"`+update.PagePrefix+`releases/tag/v0.1.5"}`), 0o600)
	u.Updates = update.New(cache, "0.1.4")
	u.showUpdate()
	shot(u.main, "empty")
	id, err := m.Save(app.Profile{Name: "Склад", Server: "vpn.example.com", User: "user", Socks: 10901,
		Forwards: []string{"13050:db.local:3050"}, Rekey: 45}, "p", "k")
	if err != nil {
		t.Fatal(err)
	}
	// порт 9 (discard) закрыт: состояние «ошибка» или «подключение» без настоящего сервера
	if _, err := m.Save(app.Profile{Name: "Офис", Server: "203.0.113.7", User: "user", Socks: 10902, Rekey: 45}, "p", "k"); err != nil {
		t.Fatal(err)
	}
	u.shown = ""
	u.refresh()
	shot(u.main, "list")
	u.edit(id)
	shot(u.editors[id], "form")
	u.editors[id].lock(true)
	shot(u.editors[id], "locked")
	u.editors[id].lock(false)
	u.edit("")
	shot(u.editors[""], "new")
	m.Connect(id) // имя vpn.example.com не разрешится в адрес: видны повтор и журнал
	for i := 0; i < 200 && m.State(id).Status == app.Connecting; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	u.refresh()
	shot(u.main, "waiting")
	u.showAbout()
	shot(u.about, "about")
	u.showLog(id)
	u.logs[id].update(u.m.Log(id))
	shot(u.logs[id].w, "log")
	f, _ := u.buildForm(id)
	p, err := f.profile(id)
	if err != nil || p.Name != "Склад" || len(p.Forwards) != 1 {
		t.Fatal(err, p)
	}
	m.Close()
}
