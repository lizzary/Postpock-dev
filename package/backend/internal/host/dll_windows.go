package host

import "golang.org/x/sys/windows"

// PreloadDLL resolves native dependencies adjacent to a bundled DLL before
// its Go binding uses LoadLibrary. It never searches the working directory.
func PreloadDLL(path string) (*windows.DLL, error) {
	const flags = windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | windows.LOAD_LIBRARY_SEARCH_SYSTEM32 | windows.LOAD_LIBRARY_SEARCH_USER_DIRS
	h, err := windows.LoadLibraryEx(path, 0, flags)
	if err != nil {
		return nil, err
	}
	return &windows.DLL{Name: path, Handle: h}, nil
}

// AddDLLDirectory is for child processes only. The GPU package needs the
// VC runtime shipped in its parent directory alongside the CPU package.
func AddDLLDirectory(dir string) (func(), error) {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil, err
	}
	cookie, err := windows.AddDllDirectory(path)
	if err != nil {
		return nil, err
	}
	return func() { _ = windows.RemoveDllDirectory(cookie) }, nil
}
