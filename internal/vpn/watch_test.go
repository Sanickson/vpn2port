package vpn

import (
	"errors"
	"net"
	"testing"
	"time"
)

func TestChanged(t *testing.T) {
	now := time.Now()
	a, b := net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2)
	for _, c := range []struct {
		name  string
		after time.Duration
		is    net.IP
		route error
		want  error
	}{
		{"спокойно", watchEvery, a, nil, nil},
		{"сон", time.Hour, a, nil, errSlept},
		{"другая сеть", watchEvery, b, nil, errNetwork},
		{"сети нет", watchEvery, nil, errors.New("no route"), errNetwork},
	} {
		if got := changed(now, now.Add(c.after), a, c.is, c.route); got != c.want {
			t.Error(c.name, got)
		}
	}
}

func TestRetryDelay(t *testing.T) {
	if _, ok := retryDelay(len(delays), false); ok {
		t.Error("без persist после быстрых попыток надо сдаваться")
	}
	if d, ok := retryDelay(100, true); !ok || d != persistDelay {
		t.Error("с persist повторяем всегда", d, ok)
	}
}
