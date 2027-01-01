package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// compact это тема по умолчанию с меньшими отступами и шрифтом, ближе к родным окнам.
type compact struct{ fyne.Theme }

func (t compact) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameText:
		return 13
	case theme.SizeNameCaptionText:
		return 11
	case theme.SizeNamePadding:
		return 4
	case theme.SizeNameInnerPadding:
		return 7
	case theme.SizeNameInlineIcon:
		return 16
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 6
	}
	return t.Theme.Size(n)
}

func (t compact) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	light := v == theme.VariantLight
	switch n {
	case theme.ColorNamePrimary:
		return color.NRGBA{38, 112, 214, 255}
	case theme.ColorNameForegroundOnPrimary:
		return color.White
	case theme.ColorNameBackground:
		if light {
			return color.NRGBA{242, 242, 244, 255}
		}
		return color.NRGBA{30, 30, 32, 255}
	// по умолчанию в светлой теме поля и кнопки сливаются с фоном и выглядят выключенными
	case theme.ColorNameInputBackground:
		if light {
			return color.White
		}
		return color.NRGBA{48, 48, 52, 255}
	case theme.ColorNameInputBorder:
		if light {
			return color.NRGBA{196, 196, 202, 255}
		}
		return color.NRGBA{80, 80, 86, 255}
	case theme.ColorNameButton:
		if light {
			return color.NRGBA{222, 222, 227, 255}
		}
		return color.NRGBA{62, 62, 67, 255}
	case theme.ColorNameDisabled: // им же пишутся второстепенные строки: по умолчанию не прочесть
		if light {
			return color.NRGBA{108, 108, 114, 255}
		}
		return color.NRGBA{155, 155, 162, 255}
	case theme.ColorNameMenuBackground: // меню должно отличаться от карточек, над которыми всплывает
		if light {
			return color.NRGBA{232, 232, 237, 255}
		}
		return color.NRGBA{72, 72, 79, 255}
	case theme.ColorNameSeparator:
		if light {
			return color.NRGBA{196, 196, 202, 255}
		}
		return color.NRGBA{105, 105, 113, 255}
	case theme.ColorNameOverlayBackground: // карточки
		if light {
			return color.White
		}
		return color.NRGBA{44, 44, 47, 255}
	}
	return t.Theme.Color(n, v)
}
