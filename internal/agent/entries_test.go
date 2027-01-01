package agent

import (
	"testing"

	"github.com/Sanickson/vpn2port/internal/app"
	"github.com/Sanickson/vpn2port/internal/icon"
)

func TestEntries(t *testing.T) {
	for _, c := range []struct {
		state app.State
		title string
		shape icon.Shape
	}{
		{app.State{}, "a", icon.Dot},
		{app.State{Status: app.Connected, User: true}, "a", icon.Dot},
		{app.State{Status: app.Connected, User: true, Programs: []string{"X", "Y"}}, "a  —  2 программы", icon.Dot},
		{app.State{Status: app.Connected, Programs: []string{"X"}}, "a  —  X", icon.Arrows},
	} {
		list, _ := entries([]app.Profile{{ID: "1", Name: "a"}}, func(string) app.State { return c.state })
		if list[0].title != c.title || list[0].shape != c.shape {
			t.Error(c.state, list[0])
		}
	}
}
