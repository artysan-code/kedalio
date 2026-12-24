package online

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Service is the system's own way to keep a program running after the terminal closes and after a restart: a systemd
// user unit on Linux, a launch agent on macOS. Both belong to the user and need no administrator.
type Service struct {
	GOOS string
	Home string
	// ConfigHome is $XDG_CONFIG_HOME, "" for the default.
	ConfigHome string
	UID        int
	Run        Exec
}

const (
	unitName  = "kedalio-online.service"
	agentName = "com.kedalio.online"
)

// ErrNoService: this system has none this package knows, so the program has to stay open in a terminal.
var ErrNoService = errors.New("this system has no service manager Kedalio can use")

// ErrOtherMemory: the service already keeps another data folder open. There is one per user, as there is one port 443 per
// computer, and a second memory must not take the place of the first unsaid.
var ErrOtherMemory = errors.New("another memory of yours is already open from this computer")

// holds is whether the installed service is for data; free when there is none.
func (s Service) holds(data string) (ours, free bool, err error) {
	b, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return false, true, nil
	}
	if err != nil {
		return false, false, err
	}
	want := " -data " + quoteUnit(data) + "\n"
	if s.GOOS == "darwin" {
		want = "<string>" + escapeXML(data) + "</string>"
	}
	return strings.Contains(string(b), want), false, nil
}

func (s Service) path() string {
	switch s.GOOS {
	case "linux":
		base := s.ConfigHome
		if base == "" {
			base = filepath.Join(s.Home, ".config")
		}
		return filepath.Join(base, "systemd", "user", unitName)
	case "darwin":
		return filepath.Join(s.Home, "Library", "LaunchAgents", agentName+".plist")
	}
	return ""
}

// Available is nil when Start can work here.
func (s Service) Available(ctx context.Context) error {
	switch s.GOOS {
	case "linux":
		if _, err := s.Run(ctx, nil, "systemctl", "--user", "show-environment"); err != nil {
			return ErrNoService
		}
		return nil
	case "darwin":
		return nil
	}
	return ErrNoService
}

// quoteUnit quotes a path for a systemd unit and escapes its specifiers: a home folder may hold a space or a «%».
func quoteUnit(p string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(p) + `"`
}

func escapeXML(p string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(p))
	return b.String()
}

func unit(program, data string) string {
	return `[Unit]
Description=Kedalio, reachable from the web (kedalio-core online off closes it)
StartLimitIntervalSec=0

[Service]
ExecStart=` + quoteUnit(program) + ` online serve -data ` + quoteUnit(data) + `
Restart=always
RestartSec=5
NoNewPrivileges=true
UMask=0077

[Install]
WantedBy=default.target
`
}

func plist(program, data, log string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + agentName + `</string>
  <key>ProgramArguments</key>
  <array>
    <string>` + escapeXML(program) + `</string>
    <string>online</string>
    <string>serve</string>
    <string>-data</string>
    <string>` + escapeXML(data) + `</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardErrorPath</key><string>` + escapeXML(log) + `</string>
</dict>
</plist>
`
}

// Start installs the service and starts it, again when it was running: the program may be a newer one.
func (s Service) Start(ctx context.Context, program, data string) error {
	if err := s.Available(ctx); err != nil {
		return err
	}
	if ours, free, err := s.holds(data); err != nil {
		return err
	} else if !ours && !free {
		return ErrOtherMemory
	}
	p := s.path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if s.GOOS == "darwin" {
		if err := writePrivate(p, []byte(plist(program, data, filepath.Join(data, "online.log")))); err != nil {
			return err
		}
		domain := "gui/" + strconv.Itoa(s.UID)
		_, _ = s.Run(ctx, nil, "launchctl", "bootout", domain+"/"+agentName) // not loaded: nothing to take out
		_, err := s.Run(ctx, nil, "launchctl", "bootstrap", domain, p)
		return err
	}
	if err := writePrivate(p, []byte(unit(program, data))); err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", unitName}, {"restart", unitName}} {
		if _, err := s.Run(ctx, nil, "systemctl", append([]string{"--user"}, args...)...); err != nil {
			return fmt.Errorf("systemctl --user %s: %w", args[0], err)
		}
	}
	return nil
}

// Stay lets the service live when nobody is signed in to the computer, as on a server reached over ssh, where systemd
// would otherwise end it with the last session. changed is whether it was not so before.
func (s Service) Stay(ctx context.Context) (changed bool, err error) {
	if s.GOOS != "linux" {
		return false, nil
	}
	uid := strconv.Itoa(s.UID)
	if out, err := s.Run(ctx, nil, "loginctl", "show-user", uid, "-p", "Linger", "--value"); err == nil && strings.TrimSpace(out) == "yes" {
		return false, nil
	}
	_, err = s.Run(ctx, nil, "loginctl", "enable-linger", uid)
	return err == nil, err
}

// Leave undoes Stay.
func (s Service) Leave(ctx context.Context) error {
	_, err := s.Run(ctx, nil, "loginctl", "disable-linger", strconv.Itoa(s.UID))
	return err
}

// Stop stops the service of data and takes it away; nothing to do when there is none, or it is another memory's.
func (s Service) Stop(ctx context.Context, data string) error {
	p := s.path()
	if p == "" {
		return nil
	}
	if ours, _, err := s.holds(data); err != nil || !ours {
		return err
	}
	if s.GOOS == "darwin" {
		_, _ = s.Run(ctx, nil, "launchctl", "bootout", "gui/"+strconv.Itoa(s.UID)+"/"+agentName)
		return os.Remove(p)
	}
	if _, err := s.Run(ctx, nil, "systemctl", "--user", "disable", "--now", unitName); err != nil {
		return fmt.Errorf("systemctl --user disable: %w", err)
	}
	if err := os.Remove(p); err != nil {
		return err
	}
	_, err := s.Run(ctx, nil, "systemctl", "--user", "daemon-reload")
	return err
}

// Logs is the command that shows what the service says.
func (s Service) Logs(data string) string {
	if s.GOOS == "darwin" {
		return "tail " + filepath.Join(data, "online.log")
	}
	return "journalctl --user -u " + unitName + " -n 30"
}
