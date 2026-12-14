package notify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const createNoWindow = 0x08000000

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW = user32.NewProc("MessageBoxW")
	procMessageBeep = user32.NewProc("MessageBeep")
	procFindWindowW = user32.NewProc("FindWindowW")
	procPostMessage = user32.NewProc("PostMessageW")
)

const (
	mbOK            = 0x0
	mbOKCancel      = 0x1
	mbYesNoCancel   = 0x3
	mbIconWarning   = 0x30
	mbIconInfo      = 0x40
	mbSetForeground = 0x10000
	mbTopmost       = 0x40000
	idOK, idCancel  = 1, 2
	idYes, idNo     = 6, 7
)

// Toast via the WinRT API from Windows PowerShell 5.1 (present on every Windows 10/11).
// Text arrives through environment variables and CreateTextNode, so it is never parsed as XML or code.
const toastScript = `
$ErrorActionPreference = 'Stop'
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
$x = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$t = $x.GetElementsByTagName('text')
$t.Item(0).AppendChild($x.CreateTextNode($env:NBW_TITLE)) > $null
$t.Item(1).AppendChild($x.CreateTextNode($env:NBW_BODY)) > $null
if ($env:NBW_SILENT -eq '1') { $a = $x.CreateElement('audio'); $a.SetAttribute('silent','true'); $x.DocumentElement.AppendChild($a) > $null }
$n = [Windows.UI.Notifications.ToastNotification]::new($x)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe').Show($n)
`

const promptScript = `
Add-Type -AssemblyName Microsoft.VisualBasic
$r = [Microsoft.VisualBasic.Interaction]::InputBox($env:NBW_BODY, $env:NBW_TITLE, $env:NBW_DEFAULT)
if ($r -eq '') { exit 1 }
[Console]::Out.Write($r)
`

func powershell() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
}

func runPS(timeout time.Duration, script string, env ...string) (string, int, error) {
	return runEnv(timeout, env, powershell(), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
}

func runEnv(timeout time.Duration, env []string, name string, args ...string) (string, int, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), env...)
	hideWindow(cmd)
	done := make(chan struct{})
	var out []byte
	var err error
	go func() { out, err = cmd.Output(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
	}
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code, err = ee.ExitCode(), nil
	}
	return strings.TrimSpace(string(out)), code, err
}

func banner(title, body string, sound bool) error {
	silent := "1"
	if sound {
		silent = "0"
	}
	_, _, err := runPS(30*time.Second, toastScript, "NBW_TITLE="+title, "NBW_BODY="+body, "NBW_SILENT="+silent)
	return err
}

func alert(ctx context.Context, title, body string, buttons []string, info bool) (int, error) {
	// MessageBox blocks this thread; close it from outside when ctx is cancelled
	// by posting WM_CLOSE to the dialog (class #32770) with our title.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			cls, _ := syscall.UTF16PtrFromString("#32770")
			ttl, _ := syscall.UTF16PtrFromString(title)
			for i := 0; i < 20; i++ {
				if h, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(ttl))); h != 0 {
					const wmClose = 0x0010
					procPostMessage.Call(h, wmClose, 0, 0)
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
		case <-done:
		}
	}()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	icon := uintptr(mbIconWarning)
	if info {
		icon = mbIconInfo
	} else {
		playSound()
	}

	var flags uintptr
	var hint string
	switch len(buttons) {
	case 1:
		flags = mbOK
	case 2:
		flags = mbOKCancel
		hint = "OK = " + buttons[1] + "   ·   Cancel = " + buttons[0]
	default:
		flags = mbYesNoCancel
		hint = "Yes = " + buttons[2] + "   ·   No = " + buttons[1] + "   ·   Cancel = " + buttons[0]
	}
	if hint != "" {
		body += "\n\n" + hint
	}
	t, _ := syscall.UTF16PtrFromString(title)
	b, _ := syscall.UTF16PtrFromString(body)
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), flags|icon|mbTopmost|mbSetForeground)
	switch len(buttons) {
	case 1:
		return 0, nil
	case 2:
		if r == idOK {
			return 1, nil
		}
		return 0, nil
	default:
		switch r {
		case idYes:
			return 2, nil
		case idNo:
			return 1, nil
		}
		return 0, nil
	}
}

func prompt(title, message, def string) (string, bool, error) {
	out, code, err := runPS(time.Hour, promptScript, "NBW_TITLE="+title, "NBW_BODY="+message, "NBW_DEFAULT="+def)
	if err != nil {
		return "", false, err
	}
	return out, code == 0 && out != "", nil
}

func playSound() { procMessageBeep.Call(mbIconWarning) }

func openURL(u string) error { return start("rundll32", "url.dll,FileProtocolHandler", u) }

func openFile(path string) error { return start("notepad.exe", path) }
