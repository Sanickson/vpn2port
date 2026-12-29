// Package update узнаёт номер последнего выпуска на GitHub. Ничего не скачивает и не ставит.
// Запрос один, без авторизации и без данных пользователя.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	LatestURL = "https://api.github.com/repos/Sanickson/vpn2port/releases/latest"
	// PagePrefix: открываются только страницы своего проекта.
	PagePrefix = "https://github.com/Sanickson/vpn2port/"

	maxAge = 24 * time.Hour
	// retryAfter это пауза после неудачной попытки: без сети не ждать сутки, но и не долбить
	retryAfter = time.Hour
)

type saved struct {
	Checked time.Time `json:"checked"` // последняя удачная проверка
	Latest  string    `json:"latest"`
	Page    string    `json:"page"`
}

type Checker struct {
	Path    string // файл, где помнится результат
	Current string // версия программы: "0.1.3" или "0.1.3-dev"
	URL     string

	mu      sync.Mutex
	state   saved
	tried   time.Time
	running bool
}

func New(path, current string) *Checker {
	c := &Checker{Path: path, Current: current, URL: LatestURL}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &c.state)
	}
	return c
}

// parse разбирает "v0.1.3" в числа; пометка -dev не считается. ok=false: не номер версии.
func parse(v string) (n []int, ok bool) {
	v = strings.TrimSuffix(strings.TrimPrefix(v, "v"), "-dev")
	for _, part := range strings.Split(v, ".") {
		x, err := strconv.Atoi(part)
		if err != nil || x < 0 {
			return nil, false
		}
		n = append(n, x)
	}
	return n, true
}

func newer(latest, current string) bool {
	a, ok1 := parse(latest)
	b, ok2 := parse(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := range max(len(a), len(b)) {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// Latest это номер последнего известного выпуска без "v"; пусто: ещё не узнавали.
func (c *Checker) Latest() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.TrimPrefix(c.state.Latest, "v")
}

// Available сообщает о выпуске новее программы и странице, где его скачать.
func (c *Checker) Available() (version, page string, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !newer(c.state.Latest, c.Current) || !strings.HasPrefix(c.state.Page, PagePrefix) {
		return "", "", false
	}
	return strings.TrimPrefix(c.state.Latest, "v"), c.state.Page, true
}

// Stale: пора проверить (прошло больше суток), и недавней попытки не было.
func (c *Checker) Stale(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, numbered := parse(c.Current)
	return numbered && !c.running && now.Sub(c.state.Checked) > maxAge && now.Sub(c.tried) > retryAfter
}

// Check спрашивает GitHub и запоминает ответ.
func (c *Checker) Check(ctx context.Context) error {
	c.mu.Lock()
	c.tried, c.running = time.Now(), true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.running = false
		c.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "vpn2port")
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("github: %s", res.Status)
	}
	var r struct {
		Tag  string `json:"tag_name"`
		Page string `json:"html_url"`
	}
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return err
	}
	if _, ok := parse(r.Tag); !ok {
		return fmt.Errorf("github: непонятный номер выпуска %q", r.Tag)
	}
	c.mu.Lock()
	c.state = saved{Checked: time.Now(), Latest: r.Tag, Page: r.Page}
	b, _ := json.Marshal(c.state)
	c.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(c.Path, b, 0o600)
}
