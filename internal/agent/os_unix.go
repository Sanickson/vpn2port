//go:build !darwin && !windows

package agent

import "github.com/godbus/dbus/v5"

func prepare(func())        {}
func launchedAtLogin() bool { return false }
func showMenuImages()       {}
func yield(int)             {}

func send(title, text string) {
	conn, err := dbus.SessionBus() // общее соединение, не закрывать
	if err != nil {
		return
	}
	conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").Go(
		"org.freedesktop.Notifications.Notify", 0, nil,
		"vpn2port", uint32(0), "", title, text, []string{}, map[string]dbus.Variant{}, int32(-1))
}
