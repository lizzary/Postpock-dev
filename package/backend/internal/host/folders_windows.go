package host

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

var (
	ErrNetwork = errors.New("network drives are not supported")
	ErrPath    = errors.New("invalid local path")
)

type Place struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type Places struct {
	Drives  []Place `json:"drives"`
	Folders []Place `json:"folders"`
}

func driveType(volume string) uint32 {
	p, err := windows.UTF16PtrFromString(volume + `\`)
	if err != nil {
		return windows.DRIVE_UNKNOWN
	}
	return windows.GetDriveType(p)
}

func ListPlaces() (Places, error) {
	result := Places{Drives: []Place{}, Folders: []Place{}}
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return result, fmt.Errorf("list drives: %w", err)
	}
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		letter := string(rune('A'+i)) + ":"
		switch driveType(letter) {
		case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
			result.Drives = append(result.Drives, Place{letter, letter + `\`})
		}
	}
	for _, known := range []struct {
		name string
		id   *windows.KNOWNFOLDERID
	}{
		{"home", windows.FOLDERID_Profile}, {"desktop", windows.FOLDERID_Desktop},
		{"documents", windows.FOLDERID_Documents}, {"downloads", windows.FOLDERID_Downloads},
		{"pictures", windows.FOLDERID_Pictures}, {"videos", windows.FOLDERID_Videos},
		{"music", windows.FOLDERID_Music},
	} {
		path, err := windows.KnownFolderPath(known.id, windows.KF_FLAG_DONT_VERIFY)
		if err == nil && checkVolume(path) == nil {
			result.Folders = append(result.Folders, Place{known.name, path})
		}
	}
	return result, nil
}

func checkVolume(path string) error {
	volume := filepath.VolumeName(path)
	if len(volume) > 2 {
		return ErrNetwork
	}
	if !filepath.IsAbs(path) || len(volume) != 2 || strings.ContainsAny(path[2:], ":\x00\r\n") {
		return ErrPath
	}
	if driveType(volume) == windows.DRIVE_REMOTE {
		return ErrNetwork
	}
	return nil
}

// LocalFilePath resolves the current local path of an already open handle.
func LocalFilePath(f *os.File) (string, error) {
	buf := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	if int(n) >= len(buf) {
		return "", ErrPath
	}
	actual := strings.TrimPrefix(windows.UTF16ToString(buf[:n]), `\\?\`)
	if strings.HasPrefix(actual, `UNC\`) {
		return "", ErrNetwork
	}
	if err := checkVolume(actual); err != nil {
		return "", err
	}
	return actual, nil
}

// LocalPath resolves existing ancestors too, so a junction cannot hide a
// network drive or a database containing the proposed directory.
func LocalPath(path string) (string, error) {
	if err := checkVolume(path); err != nil {
		return "", err
	}
	path = filepath.Clean(path)
	for base := path; ; base = filepath.Dir(base) {
		f, err := os.Open(base)
		if err == nil {
			defer f.Close()
			fi, err := f.Stat()
			if err != nil {
				return "", err
			}
			if !fi.IsDir() {
				return "", ErrPath
			}
			actual, err := LocalFilePath(f)
			if err != nil {
				return "", err
			}
			return filepath.Join(actual, path[len(base):]), nil
		}
		if !errors.Is(err, os.ErrNotExist) || base == filepath.Dir(base) {
			return "", err
		}
		if _, err := os.Lstat(base); err == nil {
			return "", ErrPath
		}
	}
}

type Entry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Database bool   `json:"database"`
	Models   int    `json:"models,omitempty"` // installed ones, only counted by the API when asked
}

type FileEntry struct {
	Place
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modifiedAt"`
}

type Listing struct {
	Path     string      `json:"path"`
	Parent   *string     `json:"parent"`
	Database bool        `json:"database"`
	Models   int         `json:"models,omitempty"`
	Folders  []Entry     `json:"folders"`
	Files    []FileEntry `json:"files"`
}

func IsDatabase(dir string) bool {
	fi, err := os.Lstat(filepath.Join(dir, "postpock.db"))
	return err == nil && fi.Mode().IsRegular()
}

var extension = regexp.MustCompile(`^[a-zA-Z0-9]{1,16}$`)

func ListFolders(path string, extensions []string) (Listing, error) {
	out := Listing{Folders: []Entry{}, Files: []FileEntry{}}
	wanted := make(map[string]bool)
	for _, ext := range extensions {
		ext = strings.TrimPrefix(ext, ".")
		if !extension.MatchString(ext) {
			return out, ErrPath
		}
		wanted["."+strings.ToLower(ext)] = true
	}
	dir, err := LocalPath(path)
	if err != nil {
		return out, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out, fmt.Errorf("read folder: %w", err)
	}
	out.Path = dir
	out.Database = IsDatabase(dir)
	if parent := filepath.Dir(dir); parent != dir {
		out.Parent = &parent
	}
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if e.IsDir() {
			out.Folders = append(out.Folders, Entry{Name: e.Name(), Path: full, Database: IsDatabase(full)})
		} else if e.Type().IsRegular() && wanted[strings.ToLower(filepath.Ext(e.Name()))] {
			if info, err := e.Info(); err == nil {
				out.Files = append(out.Files, FileEntry{Place{e.Name(), full}, info.Size(), info.ModTime().Local()})
			}
		}
	}
	return out, nil
}

func CreateFolder(parent, name string) (Entry, error) {
	stem, _, _ := strings.Cut(name, ".")
	if !filepath.IsLocal(name) || stem != "" && !filepath.IsLocal(strings.TrimRight(stem, " ")) || name == "." || strings.ContainsAny(name, `\/<>:"|?*`) ||
		strings.TrimRight(name, ". ") != name || strings.IndexFunc(name, func(r rune) bool { return r < 32 }) >= 0 {
		return Entry{}, ErrPath
	}
	dir, err := LocalPath(parent)
	if err != nil {
		return Entry{}, err
	}
	path := filepath.Join(dir, name)
	if err := os.Mkdir(path, 0700); err != nil {
		return Entry{}, fmt.Errorf("create folder: %w", err)
	}
	return Entry{Name: name, Path: path}, nil
}
