package agent

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

var allowForeground = syscall.NewLazyDLL("user32.dll").NewProc("AllowSetForegroundWindow")

func prepare(func())        {}
func launchedAtLogin() bool { return false }
func showMenuImages()       {}

// yield разрешает процессу окна выйти вперёд: право есть у того, по чьему меню щёлкнули.
func yield(pid int) { _, _, _ = allowForeground.Call(uintptr(pid)) }

// quote это строка PowerShell в одинарных кавычках; кавычки всех видов удваиваются.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		switch r {
		case '\'', '\u2018', '\u2019', '\u201a', '\u201b':
			b.WriteRune(r)
		case 0:
			continue
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

// send показывает уведомление через PowerShell, как это делает Fyne.
func send(title, text string) {
	script := fmt.Sprintf(`$null = [Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime]
$t = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$n = $t.GetElementsByTagName("text")
$null = $n[0].AppendChild($t.CreateTextNode(%s))
$null = $n[1].AppendChild($t.CreateTextNode(%s))
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('app.vpn2port').Show([Windows.UI.Notifications.ToastNotification]::new($t))`,
		quote(title), quote(text))
	// скрипт идёт в stdin: без временного файла
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "[Console]::InputEncoding=[Text.Encoding]::UTF8; Invoke-Expression ([Console]::In.ReadToEnd())")
	cmd.Stdin, cmd.Stderr = strings.NewReader(script), os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	go func() { _ = cmd.Run() }()
}
