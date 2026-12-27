package host

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestProgramDirAndSpace(t *testing.T) {
	t.Chdir(t.TempDir())
	dir, err := ProgramDir()
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil || filepath.Dir(exe) != dir || !filepath.IsAbs(dir) {
		t.Fatalf("unexpected executable directory %s: %v", dir, err)
	}
	if _, err := FreeSpace(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := FreeSpace(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("reported space for missing directory")
	}
	file, err := os.CreateTemp(t.TempDir(), "log")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if IsTerminal(file) {
		t.Error("file recognized as a terminal")
	}
	if err := OpenBrowser("file:///not-http"); err == nil {
		t.Error("accepted a file path")
	}
}

func TestReplaceFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "配置.toml")
	for _, content := range []string{"first", "second"} {
		if err := ReplaceFile(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != content {
			t.Fatalf("unexpected file %q: %v", b, err)
		}
	}
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0600)
	if err := ReplaceFile(path, []byte("third")); err == nil {
		t.Fatal("replaced read-only file")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "second" {
		t.Fatalf("failed save damaged original %q: %v", b, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("unexpected temporary files: %v, %v", files, err)
	}
}

func TestAddresses(t *testing.T) {
	for _, tc := range []struct {
		typ      uint32
		flags    uint8
		expected bool
	}{
		{windows.IF_TYPE_ETHERNET_CSMACD, 1, true},
		{windows.IF_TYPE_IEEE80211, 5, true},
		{windows.IF_TYPE_ETHERNET_CSMACD, 0, false},
		{windows.IF_TYPE_TUNNEL, 1, false},
		{windows.IF_TYPE_SOFTWARE_LOOPBACK, 1, false},
	} {
		row := windows.MibIfRow2{Type: tc.typ, InterfaceAndOperStatusFlags: tc.flags}
		if physicalLAN(&row) != tc.expected {
			t.Errorf("wrong classification for type %d, flags %d", tc.typ, tc.flags)
		}
	}
	ips, err := LocalIPs()
	if err != nil {
		t.Fatal(err)
	}
	var loopback bool
	for _, ip := range ips {
		loopback = loopback || ip.IsLoopback()
	}
	if !loopback {
		t.Error("missing local loopback address")
	}
	addrs, err := Addresses()
	if err != nil || addrs == nil {
		t.Fatalf("list LAN addresses: %v", err)
	}
	for _, addr := range addrs {
		if ip, err := netip.ParseAddr(addr.IP); err != nil || !ip.IsGlobalUnicast() || addr.Name == "" {
			t.Error("invalid LAN address")
		}
	}
}
