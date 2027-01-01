package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// confirm спрашивает перед действием, которое не отменить. Стандартное окно с «Да» и «Нет» рисует
// на фоне огромный знак вопроса; здесь без него, а кнопка называет само действие.
func confirm(title, text, action string, w fyne.Window, do func()) {
	label := widget.NewLabel(text)
	label.Alignment = fyne.TextAlignCenter
	label.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm(title, action, "Отмена", label, func(yes bool) {
		if yes {
			do()
		}
	}, w)
	d.SetConfirmImportance(widget.DangerImportance)
	d.Resize(fyne.NewSize(360, d.MinSize().Height))
	d.Show()
}
