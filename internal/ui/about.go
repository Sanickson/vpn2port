package ui

import (
	"net/url"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/Sanickson/vpn2port/internal/icon"
	"github.com/Sanickson/vpn2port/internal/version"
)

const projectURL = "https://github.com/Sanickson/vpn2port"

func (u *UI) showAbout() {
	if u.about != nil {
		u.about.Show()
		u.about.RequestFocus()
		return
	}
	w := u.app.NewWindow("О программе")
	u.about = w
	w.SetOnClosed(func() {
		u.about = nil
		u.closed()
	})
	title := widget.NewLabelWithStyle("vpn2port "+version.Version, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	text := widget.NewLabel("L2TP/IPsec без прав администратора и Docker:\n" +
		"VPN превращается в SOCKS5 и проброшенные порты.\n\n" +
		"Лицензия GPL-3.0, без каких-либо гарантий.\n" +
		"Использованы veepin, gVisor и Fyne (см. NOTICE).")
	text.Alignment = fyne.TextAlignCenter
	link, _ := url.Parse(projectURL)
	image := widget.NewIcon(resource("about", icon.Green))
	w.SetContent(container.NewPadded(container.NewVBox(
		container.NewCenter(container.NewGridWrap(fyne.NewSize(56, 56), image)),
		title, text,
		u.updateBox(),
		container.NewCenter(widget.NewHyperlink("github.com/Sanickson/vpn2port", link)),
	)))
	w.Resize(fyne.NewSize(380, w.Content().MinSize().Height))
	w.Show()
}
