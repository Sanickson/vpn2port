package app

import (
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Autostart это запуск программы при входе в систему, без окна (--hidden).
type Autostart struct {
	Exe  string
	OS   string // runtime.GOOS
	Home string
}

func NewAutostart() (Autostart, error) {
	exe, err := os.Executable()
	if err != nil {
		return Autostart{}, err
	}
	home, err := os.UserHomeDir()
	return Autostart{Exe: exe, OS: runtime.GOOS, Home: home}, err
}

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

func (a Autostart) file() (path, content string) {
	switch a.OS {
	case "darwin":
		var exe strings.Builder
		_ = xml.EscapeText(&exe, []byte(a.Exe))
		return filepath.Join(a.Home, "Library", "LaunchAgents", "app.vpn2port.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>app.vpn2port</string>
  <key>ProgramArguments</key><array><string>` + exe.String() + `</string><string>--hidden</string></array>
  <key>RunAtLoad</key><true/>
</dict></plist>
`
	default:
		quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`).Replace(a.Exe)
		return filepath.Join(a.Home, ".config", "autostart", "vpn2port.desktop"),
			"[Desktop Entry]\nType=Application\nName=vpn2port\nExec=\"" + quoted + "\" --hidden\nTerminal=false\n"
	}
}

func (a Autostart) Enabled() bool {
	if a.OS == "windows" {
		return exec.Command("reg", "query", runKey, "/v", "vpn2port").Run() == nil
	}
	path, _ := a.file()
	_, err := os.Stat(path)
	return err == nil
}

// Set включает или выключает автозапуск; повторное включение обновляет путь к программе.
func (a Autostart) Set(on bool) error {
	if a.OS == "windows" {
		if on {
			return exec.Command("reg", "add", runKey, "/v", "vpn2port", "/t", "REG_SZ", "/d", `"`+a.Exe+`" --hidden`, "/f").Run()
		}
		if !a.Enabled() {
			return nil
		}
		return exec.Command("reg", "delete", runKey, "/v", "vpn2port", "/f").Run()
	}
	path, content := a.file()
	if !on {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o600)
}
