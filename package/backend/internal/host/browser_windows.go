package host

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// DefaultBrowser returns a supported HTTPS handler, or "" for the fallback order.
func DefaultBrowser() string {
	key, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	id, _, _ := key.GetStringValue("ProgId")
	id = strings.ToLower(id)
	switch {
	case strings.HasPrefix(id, "msedge"):
		return "msedge"
	case strings.HasPrefix(id, "chromehtml"):
		return "chrome"
	}
	return ""
}

// RegisteredBrowser supports installations outside the standard program folders.
func RegisteredBrowser(name string) string {
	for _, scope := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		key, err := registry.OpenKey(scope, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		path, _, err := key.GetStringValue("")
		key.Close()
		path = strings.Trim(path, `"`)
		if err == nil && filepath.IsAbs(path) && strings.EqualFold(filepath.Base(path), name) {
			return path
		}
	}
	return ""
}

var postMessage = windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")

type closeTarget struct {
	pid  uint32
	sent bool
}

var requestClose = windows.NewCallback(func(hwnd windows.HWND, target *closeTarget) uintptr {
	var owner uint32
	_, err := windows.GetWindowThreadProcessId(hwnd, &owner)
	if err == nil && owner == target.pid && windows.IsWindowVisible(hwnd) {
		var name [128]uint16
		if _, err := windows.GetClassName(hwnd, &name[0], int32(len(name))); err == nil &&
			windows.UTF16ToString(name[:]) == "Chrome_WidgetWin_1" {
			const wmClose = 0x0010
			if ok, _, _ := postMessage.Call(uintptr(hwnd), wmClose, 0, 0); ok != 0 {
				target.sent = true
			}
		}
	}
	return 1
})

// CloseBrowserWindows asks just the login process to flush its profile and exit.
// The caller waits for process exit separately, including any confirmation dialog.
func CloseBrowserWindows(process *os.Process) bool {
	target := closeTarget{pid: uint32(process.Pid)}
	// Keep the handle while enumerating to prevent PID reuse during a racing exit.
	_ = process.WithHandle(func(uintptr) {
		_ = windows.EnumWindows(requestClose, unsafe.Pointer(&target))
	})
	return target.sent
}
