// Package channel это закрытый канал между фоном и окном: строки JSON по stdin и stdout процесса
// окна. Фон отвечает на просьбы и присылает список VPN с состояниями; пароли идут только к фону.
package channel

import (
	"github.com/Sanickson/vpn2port/internal/access"
	"github.com/Sanickson/vpn2port/internal/app"
)

// Version это версия протокола; окно и фон из одной программы, различаться не должны.
const Version = 1

const (
	opReady      = "ready" // окно показано: фон может отдать ему передний план
	opSave       = "save"
	opDelete     = "delete"
	opConnect    = "connect"
	opDisconnect = "disconnect"
	opUnpin      = "unpin" // снять «включил сам»
	opLog        = "log"
	opFreePort   = "freeport"
	opHasSecrets = "hassecrets"
	opDecide     = "decide" // решение по просьбе о доступе; пустой список это отказ
	opAllow      = "allow"
	opRevoke     = "revoke"
	opImport     = "import" // решение о переносе: ref того, что добавить
)

type request struct {
	ID       int          `json:"id"`
	Op       string       `json:"op"`
	VPN      string       `json:"vpn,omitempty"`
	Profile  *app.Profile `json:"profile,omitempty"`
	Password string       `json:"password,omitempty"`
	PSK      string       `json:"psk,omitempty"`
	Target   string       `json:"target,omitempty"` // ID просьбы или программы
	VPNs     []string     `json:"vpns,omitempty"`
	Allow    bool         `json:"allow,omitempty"`
}

const (
	kindState = "state"
	kindReply = "reply"
	kindShow  = "show"
)

type message struct {
	Kind     string               `json:"kind"`
	Version  int                  `json:"version,omitempty"`
	Profiles []app.Profile        `json:"profiles,omitempty"`
	States   map[string]app.State `json:"states,omitempty"`

	Programs []access.Program `json:"programs,omitempty"`
	Requests []access.Request `json:"requests,omitempty"`
	Imports  []access.Import  `json:"imports,omitempty"`

	ID    int    `json:"id,omitempty"`
	Text  string `json:"text,omitempty"`
	Port  int    `json:"port,omitempty"`
	Yes   bool   `json:"yes,omitempty"`
	Error string `json:"error,omitempty"`
}
