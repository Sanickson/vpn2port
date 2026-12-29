// Package app это список VPN приложения с окнами: хранение и управление подключениями.
package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"

	"github.com/Sanickson/vpn2port/internal/proxy"
)

// Profile это настройки одного VPN. Паролей здесь нет: они в связке ключей.
type Profile struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Server   string   `json:"server"`
	User     string   `json:"user"`
	Socks    int      `json:"socks"`              // порт SOCKS5; 0: не открывать
	Forwards []string `json:"forwards,omitempty"` // "порт:хост:порт"
	Rekey    int      `json:"rekey"`              // минуты; 0: не перевыпускать
	Auto     bool     `json:"auto,omitempty"`     // подключать при запуске
}

func (p Profile) Validate() error {
	switch {
	case p.Name == "":
		return errors.New("не задано название")
	case p.Server == "":
		return errors.New("не задан сервер")
	case p.User == "":
		return errors.New("не задан пользователь")
	case p.Socks < 0 || p.Socks > 65535:
		return errors.New("порт SOCKS5 вне диапазона 0–65535")
	case p.Rekey < 0:
		return errors.New("период перевыпуска ключей не может быть отрицательным")
	}
	for _, f := range p.Forwards {
		if _, _, _, err := proxy.ParseForward(f); err != nil {
			return err
		}
	}
	return nil
}

// Secrets хранит пароли и общие ключи.
type Secrets interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// Keychain это связка ключей ОС.
type Keychain struct{}

const service = "vpn2port"

func (Keychain) Get(k string) (string, error) { return keyring.Get(service, k) }
func (Keychain) Set(k, v string) error        { return keyring.Set(service, k, v) }
func (Keychain) Delete(k string) error        { return keyring.Delete(service, k) }

// DefaultPath это файл настроек в папке настроек пользователя.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "vpn2port", "config.json"), nil
}

type config struct {
	Profiles []Profile `json:"profiles"`
}

func load(path string) ([]Profile, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c.Profiles, nil
}

// save пишет через временный файл, чтобы обрыв записи не оставил половину настроек.
func save(path string, list []Profile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(config{Profiles: list}, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
