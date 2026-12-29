package app

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestSingle(t *testing.T) {
	shown := make(chan struct{}, 1)
	release, first := Single("127.0.0.1:47291", func() { shown <- struct{}{} })
	defer release()
	if !first {
		t.Fatal("первая копия не первая")
	}
	if _, second := Single("127.0.0.1:47291", func() {}); second {
		t.Fatal("вторая копия запустилась")
	}
	select {
	case <-shown:
	case <-time.After(time.Second):
		t.Fatal("первая не показала окно")
	}
}

func TestAutostart(t *testing.T) {
	for _, system := range []string{"darwin", "linux"} {
		a := Autostart{Exe: `/opt/a & "b"/vpn2port-app`, OS: system, Home: t.TempDir()}
		if a.Enabled() {
			t.Fatal("включён сразу")
		}
		if err := a.Set(true); err != nil || !a.Enabled() {
			t.Fatal(system, err)
		}
		path, _ := a.file()
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), "--hidden") || strings.Contains(string(b), `a & "b"`) {
			t.Fatal(system, "путь не экранирован:", string(b))
		}
		if err := a.Set(false); err != nil || a.Enabled() {
			t.Fatal(system, err)
		}
		if err := a.Set(false); err != nil {
			t.Fatal("повторное выключение:", err)
		}
	}
}
