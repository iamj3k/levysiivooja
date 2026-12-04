//go:build windows

package launchers

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modAdvapi32L       = syscall.NewLazyDLL("advapi32.dll")
	procRegEnumKeyExWL = modAdvapi32L.NewProc("RegEnumKeyExW")
)

const (
	lKeyWow6464 = 0x0100
	lKeyWow6432 = 0x0200
)

type regGameEntry struct {
	Name string
	Path string
	ID   string
}

func getRegistrySteamPaths() []string {
	var out []string
	if p := readRegStr(syscall.HKEY_CURRENT_USER, `Software\Valve\Steam`, "SteamPath", syscall.KEY_READ); p != "" {
		out = append(out, filepath.Clean(strings.ReplaceAll(p, "/", `\`)))
	}
	if p := readRegStr(syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath", syscall.KEY_READ|lKeyWow6432); p != "" {
		out = append(out, filepath.Clean(p))
	}
	if p := readRegStr(syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath", syscall.KEY_READ|lKeyWow6464); p != "" {
		out = append(out, filepath.Clean(p))
	}
	return out
}

func getRegistryGOGGames() []regGameEntry {
	var out []regGameEntry
	subkey := `SOFTWARE\GOG.com\Games`
	for _, access := range []uint32{syscall.KEY_READ | lKeyWow6432, syscall.KEY_READ | lKeyWow6464} {
		for _, sub := range listRegSubKeys(syscall.HKEY_LOCAL_MACHINE, subkey, access) {
			fullKey := subkey + `\` + sub
			name := readRegStr(syscall.HKEY_LOCAL_MACHINE, fullKey, "gameName", access)
			path := readRegStr(syscall.HKEY_LOCAL_MACHINE, fullKey, "path", access)
			if path != "" {
				if name == "" {
					name = filepath.Base(path)
				}
				out = append(out, regGameEntry{Name: name, Path: filepath.Clean(path), ID: sub})
			}
		}
	}
	return out
}

func getRegistryUbisoftGames() []regGameEntry {
	var out []regGameEntry
	subkey := `SOFTWARE\Ubisoft\Launcher\Installs`
	for _, access := range []uint32{syscall.KEY_READ | lKeyWow6432, syscall.KEY_READ | lKeyWow6464} {
		for _, sub := range listRegSubKeys(syscall.HKEY_LOCAL_MACHINE, subkey, access) {
			fullKey := subkey + `\` + sub
			path := readRegStr(syscall.HKEY_LOCAL_MACHINE, fullKey, "InstallDir", access)
			if path != "" {
				clean := filepath.Clean(strings.ReplaceAll(path, "/", `\`))
				out = append(out, regGameEntry{Name: filepath.Base(clean), Path: clean, ID: sub})
			}
		}
	}
	return out
}

func getRegistryRockstarGames() []regGameEntry {
	var out []regGameEntry
	subkey := `SOFTWARE\Rockstar Games`
	for _, access := range []uint32{syscall.KEY_READ | lKeyWow6432, syscall.KEY_READ | lKeyWow6464} {
		for _, sub := range listRegSubKeys(syscall.HKEY_LOCAL_MACHINE, subkey, access) {
			fullKey := subkey + `\` + sub
			path := readRegStr(syscall.HKEY_LOCAL_MACHINE, fullKey, "InstallFolder", access)
			if path == "" {
				path = readRegStr(syscall.HKEY_LOCAL_MACHINE, fullKey, "InstallFolderEpic", access)
			}
			if path != "" {
				out = append(out, regGameEntry{Name: sub, Path: filepath.Clean(path), ID: sub})
			}
		}
	}
	return out
}

func readRegStr(root syscall.Handle, subkey, valName string, access uint32) string {
	sp, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return ""
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(root, sp, 0, access, &h); err != nil {
		return ""
	}
	defer syscall.RegCloseKey(h)

	vp, err := syscall.UTF16PtrFromString(valName)
	if err != nil {
		return ""
	}
	var typ uint32
	var n uint32
	if err := syscall.RegQueryValueEx(h, vp, nil, &typ, nil, &n); err != nil || n == 0 {
		return ""
	}
	if typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
		return ""
	}
	buf := make([]uint16, (n+1)/2)
	if err := syscall.RegQueryValueEx(h, vp, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n); err != nil {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

func listRegSubKeys(root syscall.Handle, subkey string, access uint32) []string {
	sp, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return nil
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(root, sp, 0, access, &h); err != nil {
		return nil
	}
	defer syscall.RegCloseKey(h)

	var names []string
	buf := make([]uint16, 256)
	for idx := uint32(0); ; idx++ {
		n := uint32(len(buf))
		r, _, _ := procRegEnumKeyExWL.Call(
			uintptr(h),
			uintptr(idx),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&n)),
			0, 0, 0, 0,
		)
		if r != 0 {
			break
		}
		names = append(names, syscall.UTF16ToString(buf[:n]))
	}
	return names
}
