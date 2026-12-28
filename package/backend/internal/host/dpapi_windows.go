package host

import (
	"bytes"
	"errors"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Protect uses the current Windows user scope. No machine-wide key or UI.
func Protect(data []byte) ([]byte, error) { return dpapi(data, true) }

func Unprotect(data []byte) ([]byte, error) { return dpapi(data, false) }

func dpapi(data []byte, seal bool) ([]byte, error) {
	if len(data) == 0 || len(data) > math.MaxUint32 {
		return nil, errors.New("invalid DPAPI blob size")
	}
	var result windows.DataBlob
	input := windows.DataBlob{Data: &data[0], Size: uint32(len(data))}
	const flags = windows.CRYPTPROTECT_UI_FORBIDDEN
	var err error
	if seal {
		err = windows.CryptProtectData(&input, nil, nil, 0, nil, flags, &result)
	} else {
		err = windows.CryptUnprotectData(&input, nil, nil, 0, nil, flags, &result)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(result.Data)))
	buffer := unsafe.Slice(result.Data, result.Size)
	defer clear(buffer)
	return bytes.Clone(buffer), nil
}
