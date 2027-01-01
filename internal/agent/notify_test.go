package agent

import (
	"testing"

	"github.com/Sanickson/vpn2port/internal/app"
)

func TestLostNotice(t *testing.T) {
	// подключились, потеряли, повторяем, восстановили, отключили сами
	var got []string
	was, broken := app.Off, false
	for _, now := range []app.Status{app.Connecting, app.Connected, app.Waiting, app.Connecting, app.Waiting, app.Connected, app.Off} {
		var text string
		if text, broken = lostNotice(was, now, broken); text != "" {
			got = append(got, text)
		}
		was = now
	}
	if len(got) != 2 || got[0] != "связь потеряна, восстанавливаем" || got[1] != "связь восстановлена" {
		t.Fatal(got)
	}
}
