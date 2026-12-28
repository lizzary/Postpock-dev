package host

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var memoryStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// AvailableMemory limits a new allocation by both physical RAM and the
// remaining system commit budget (important on machines without a page file).
func AvailableMemory() (uint64, error) {
	var status struct {
		length, load                                     uint32
		totalPhys, availPhys, totalCommit, availCommit   uint64
		totalVirtual, availVirtual, availExtendedVirtual uint64
	}
	status.length = uint32(unsafe.Sizeof(status))
	if ok, _, err := memoryStatus.Call(uintptr(unsafe.Pointer(&status))); ok == 0 {
		return 0, fmt.Errorf("query available memory: %w", err)
	}
	return min(status.availPhys, status.availCommit), nil
}
