package app

import (
	"bufio"
	"io"
	"net"
	"time"
)

const (
	// InstanceAddr занят, пока программа работает.
	InstanceAddr = "127.0.0.1:47193"
	hello, reply = "vpn2port:show\n", "vpn2port:ok\n"
)

// Single не даёт запустить вторую копию. first=false: копия уже есть и показала своё окно.
// Если порт занят чужой программой, работаем без этой защиты.
func Single(addr string, show func()) (release func(), first bool) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			return func() {}, true
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(time.Second))
		_, _ = io.WriteString(c, hello)
		answer, _ := bufio.NewReader(c).ReadString('\n')
		return func() {}, answer != reply
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.SetDeadline(time.Now().Add(time.Second))
			if line, _ := bufio.NewReader(c).ReadString('\n'); line == hello {
				_, _ = io.WriteString(c, reply)
				show()
			}
			c.Close()
		}
	}()
	return func() { l.Close() }, true
}
