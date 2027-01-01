// Package access помнит, каким программам пользователь разрешил пользоваться VPN. Ключ получает
// программа, здесь хранится только его хеш.
package access

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Program это программа с доступом.
type Program struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Hash    string    `json:"hash,omitempty"`
	VPNs    []string  `json:"vpns"`
	Created time.Time `json:"created"`
}

// Allowed сообщает, разрешён ли программе этот VPN.
func (p Program) Allowed(vpn string) bool { return slices.Contains(p.VPNs, vpn) }

// Request это ждущая решения просьба о доступе.
type Request struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"` // тот же код показывает программа
}

// Import это ждущая решения просьба добавить VPN. Паролей здесь нет: они остаются в фоне.
type Import struct {
	ID      string       `json:"id"`
	Program string       `json:"program"`
	Items   []ImportItem `json:"items"`
}

// ImportItem это один присланный VPN.
type ImportItem struct {
	Ref    string `json:"ref"` // как его зовёт приславшая программа
	Name   string `json:"name"`
	Server string `json:"server"`
	User   string `json:"user"`
	Exists bool   `json:"exists,omitempty"` // такой уже есть: не добавится, только даст доступ
}

// CleanName делает из присланного названия строку, пригодную для окна.
func CleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	r := []rune(strings.TrimSpace(s))
	return string(r[:min(len(r), 40)])
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hash(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// Store это файл access.json рядом с настройками.
type Store struct {
	path string
	mu   sync.Mutex
	list []Program
}

func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return s, json.Unmarshal(b, &s.list)
}

func (s *Store) save(list []Program) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	s.list = list
	return nil
}

// List это программы с доступом без хешей.
func (s *Store) List() []Program {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.Clone(s.list)
	for i := range list {
		list[i].Hash, list[i].VPNs = "", slices.Clone(list[i].VPNs)
	}
	return list
}

// Add выдаёт новой программе ключ.
func (s *Store) Add(name string, vpns []string) (Program, string, error) {
	key := random(32)
	p := Program{ID: random(8), Name: CleanName(name), Hash: hash(key), VPNs: vpns, Created: time.Now()}
	s.mu.Lock()
	defer s.mu.Unlock()
	return p, key, s.save(append(slices.Clone(s.list), p))
}

// Check находит программу по ключу.
func (s *Store) Check(key string) (Program, bool) {
	h := hash(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		if p.Hash == h {
			return p, true
		}
	}
	return Program{}, false
}

// Get это программа по ID: права могли измениться после входа.
func (s *Store) Get(id string) (Program, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		if p.ID == id {
			return p, true
		}
	}
	return Program{}, false
}

// SetVPNs меняет список разрешённых VPN.
func (s *Store) SetVPNs(id string, vpns []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.Clone(s.list)
	for i := range list {
		if list[i].ID == id {
			list[i].VPNs = vpns
		}
	}
	return s.save(list)
}

// Revoke отзывает доступ.
func (s *Store) Revoke(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(slices.DeleteFunc(slices.Clone(s.list), func(p Program) bool { return p.ID == id }))
}
