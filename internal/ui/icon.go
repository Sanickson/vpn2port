package ui

import (
	"image/color"

	"fyne.io/fyne/v2"

	"github.com/Sanickson/vpn2port/internal/icon"
)

func resource(name string, c color.NRGBA) fyne.Resource {
	return fyne.NewStaticResource(name+".png", icon.PNG(c))
}
