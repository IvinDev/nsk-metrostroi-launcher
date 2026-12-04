//go:build windows

// Package winutil holds the few Windows calls the launcher needs: junctions,
// a removal that never follows them, free space, processes and shell open.
package winutil

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const createNoWindow = 0x08000000

// HiddenCmd returns a command that does not flash a console window.
func HiddenCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return c
}

// FreeSpace returns the bytes available to the user on the volume of path
// (the nearest existing parent is used when path does not exist yet).
func FreeSpace(path string) (uint64, error) {
	p := path
	for {
		if _, err := os.Stat(p); err == nil {
			break
		}
		parent := filepath.Dir(p)
		if parent == p {
			return 0, fmt.Errorf("no existing parent for %s", path)
		}
		p = parent
	}
	var free, total, totalFree uint64
	u, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return 0, err
	}
	if err := windows.GetDiskFreeSpaceEx(u, &free, &total, &totalFree); err != nil {
		return 0, err
	}
	return free, nil
}

func attrs(path string) (uint32, error) {
	u, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.GetFileAttributes(u)
}

// IsReparsePoint reports whether path is a junction or symlink (not followed).
func IsReparsePoint(path string) bool {
	a, err := attrs(path)
	return err == nil && a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// CreateJunction makes link a directory junction to target. Junctions need no
// administrator rights, unlike symbolic links.
func CreateJunction(link, target string) error {
	out, err := HiddenCmd("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		return fmt.Errorf("mklink /J %s: %v: %s", link, err, strings.TrimSpace(string(out)))
	}
	if !IsReparsePoint(link) {
		return fmt.Errorf("mklink /J %s did not create a junction", link)
	}
	return nil
}

// JunctionTarget returns where a junction points.
func JunctionTarget(link string) (string, error) {
	t, err := os.Readlink(link)
	if err != nil {
		return "", err
	}
	t = strings.TrimPrefix(t, `\??\`)
	return filepath.Clean(t), nil
}

// RemoveLink removes a junction or symlink itself, never what it points to.
func RemoveLink(path string) error {
	a, err := attrs(path)
	if err != nil {
		return err
	}
	if a&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return fmt.Errorf("%s is not a link", path)
	}
	u, _ := windows.UTF16PtrFromString(path)
	if a&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return windows.RemoveDirectory(u)
	}
	return windows.DeleteFile(u)
}

// SafeRemoveAll deletes path recursively but treats every junction/symlink as
// a leaf: the link is removed, the folder it points to is never entered. The
// game copy links to the real addons, cache and content of the Steam install,
// so a plain recursive delete could wipe them.
func SafeRemoveAll(path string) error {
	a, err := attrs(path)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil
		}
		return err
	}
	if a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return RemoveLink(path)
	}
	if a&windows.FILE_ATTRIBUTE_READONLY != 0 {
		u, _ := windows.UTF16PtrFromString(path)
		windows.SetFileAttributes(u, a&^windows.FILE_ATTRIBUTE_READONLY)
	}
	if a&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return os.Remove(path)
	}
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	names, err := d.Readdirnames(-1)
	d.Close()
	if err != nil {
		return err
	}
	for _, n := range names {
		if err := SafeRemoveAll(filepath.Join(path, n)); err != nil {
			return err
		}
	}
	return os.Remove(path)
}

type Proc struct {
	PID uint32
	Exe string // full image path, "" when not readable
}

// Processes lists running processes whose executable name matches one of
// names (case-insensitive), with full image paths.
func Processes(names ...string) []Proc {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var out []Proc
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		name := windows.UTF16ToString(e.ExeFile[:])
		match := len(names) == 0
		for _, n := range names {
			if strings.EqualFold(n, name) {
				match = true
			}
		}
		if !match {
			continue
		}
		out = append(out, Proc{PID: e.ProcessID, Exe: imagePath(e.ProcessID)})
	}
	return out
}

func imagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// ShellOpen opens a folder, file or URL the way Explorer would.
func ShellOpen(target string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, t, nil, nil, windows.SW_SHOWNORMAL)
}

// AttachParentConsole lets a GUI-subsystem exe print to the console it was
// started from (used by the --cli mode).
func AttachParentConsole() bool {
	k := windows.NewLazySystemDLL("kernel32.dll")
	r, _, _ := k.NewProc("AttachConsole").Call(uintptr(^uint32(0)))
	if r == 0 {
		return false
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
	return true
}

// RegString reads a string value under HKEY_CURRENT_USER or HKEY_LOCAL_MACHINE.
func RegString(machine bool, path, name string) string {
	root := registry.CURRENT_USER
	if machine {
		root = registry.LOCAL_MACHINE
	}
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_32KEY)
	if err != nil {
		if k, err = registry.OpenKey(root, path, registry.QUERY_VALUE); err != nil {
			return ""
		}
	}
	defer k.Close()
	s, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return s
}

// RegDword reads a DWORD value under HKEY_CURRENT_USER.
func RegDword(path, name string) uint64 {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return 0
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	if err != nil {
		return 0
	}
	return v
}
