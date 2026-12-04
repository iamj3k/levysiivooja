//go:build windows

package apps

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"spacesweeper/internal/model"
	"spacesweeper/internal/scanner"
)

var (
	modAdvapi32           = syscall.NewLazyDLL("advapi32.dll")
	procRegEnumKeyExW     = modAdvapi32.NewProc("RegEnumKeyExW")
	modKernel32Apps       = syscall.NewLazyDLL("kernel32.dll")
	procExpandEnvStringsW = modKernel32Apps.NewProc("ExpandEnvironmentStringsW")
)

const (
	keyWow6464Key = 0x0100
	keyWow6432Key = 0x0200
)

type regRoot struct {
	hkey   syscall.Handle
	subkey string
	access uint32
	source string
}

// ListInstalledApps reads Windows Registry Uninstall entries (64-bit, 32-bit, HKCU)
// plus Microsoft Store Appx packages, and calculates real disk sizes where possible.
func ListInstalledApps(ctx context.Context) ([]model.InstalledApp, error) {
	roots := []regRoot{
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, syscall.KEY_READ | keyWow6464Key, "HKLM"},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, syscall.KEY_READ | keyWow6432Key, "HKLM32"},
		{syscall.HKEY_CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, syscall.KEY_READ, "HKCU"},
	}

	seen := make(map[string]bool)
	var apps []model.InstalledApp

	for _, r := range roots {
		if ctx.Err() != nil {
			break
		}
		found := readUninstallRoot(r)
		for _, a := range found {
			dedupKey := strings.ToLower(strings.TrimSpace(a.Name)) + "|" + strings.ToLower(strings.TrimSpace(a.Version))
			if seen[dedupKey] {
				continue
			}
			seen[dedupKey] = true
			apps = append(apps, a)
		}
	}

	// Fetch Store/UWP apps in parallel with disk-size measurement for Win32 apps
	var storeApps []model.InstalledApp
	var storeWg sync.WaitGroup
	storeWg.Add(1)
	go func() {
		defer storeWg.Done()
		storeApps = readStoreApps(ctx)
	}()

	// Measure real disk sizes for apps with valid dedicated InstallLocation folders
	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup
	for i := range apps {
		if ctx.Err() != nil {
			break
		}
		loc := apps[i].InstallLocation
		if loc == "" || !isSafeAppDir(loc) {
			continue
		}
		if fi, err := os.Stat(loc); err != nil || !fi.IsDir() {
			continue
		}

		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, dir string) {
			defer wg.Done()
			defer func() { <-sem }()
			subCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			sz, _ := scanner.DirSize(subCtx, dir)
			if sz > 0 {
				apps[idx].SizeBytes = sz
				apps[idx].SizeSource = "disk"
			}
		}(i, loc)
	}
	wg.Wait()
	storeWg.Wait()

	for _, sa := range storeApps {
		dedupKey := strings.ToLower(strings.TrimSpace(sa.Name)) + "|store"
		if !seen[dedupKey] {
			seen[dedupKey] = true
			apps = append(apps, sa)
		}
	}

	sort.Slice(apps, func(i, j int) bool {
		if apps[i].SizeBytes != apps[j].SizeBytes {
			return apps[i].SizeBytes > apps[j].SizeBytes
		}
		return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name)
	})

	return apps, nil
}

func readUninstallRoot(r regRoot) []model.InstalledApp {
	subkeyPtr, err := syscall.UTF16PtrFromString(r.subkey)
	if err != nil {
		return nil
	}
	var rootHandle syscall.Handle
	if err := syscall.RegOpenKeyEx(r.hkey, subkeyPtr, 0, r.access, &rootHandle); err != nil {
		return nil
	}
	defer syscall.RegCloseKey(rootHandle)

	subNames := enumSubKeys(rootHandle)
	var result []model.InstalledApp

	for _, sub := range subNames {
		childPtr, err := syscall.UTF16PtrFromString(sub)
		if err != nil {
			continue
		}
		var h syscall.Handle
		if err := syscall.RegOpenKeyEx(rootHandle, childPtr, 0, r.access, &h); err != nil {
			continue
		}

		name := strings.TrimSpace(regReadString(h, "DisplayName"))
		parentKey := strings.TrimSpace(regReadString(h, "ParentKeyName"))
		releaseType := strings.TrimSpace(regReadString(h, "ReleaseType"))
		if name == "" || parentKey != "" || strings.EqualFold(releaseType, "Update") || strings.EqualFold(releaseType, "Hotfix") {
			syscall.RegCloseKey(h)
			continue
		}

		publisher := strings.TrimSpace(regReadString(h, "Publisher"))
		version := strings.TrimSpace(regReadString(h, "DisplayVersion"))
		installLoc := cleanDirPath(regReadString(h, "InstallLocation"))
		uninstallStr := strings.TrimSpace(regReadString(h, "UninstallString"))
		if uninstallStr == "" {
			uninstallStr = strings.TrimSpace(regReadString(h, "QuietUninstallString"))
		}
		displayIcon := strings.TrimSpace(regReadString(h, "DisplayIcon"))
		installDate := formatInstallDate(strings.TrimSpace(regReadString(h, "InstallDate")))
		estKB, hasEst := regReadDWORD(h, "EstimatedSize")
		sysComp, _ := regReadDWORD(h, "SystemComponent")
		syscall.RegCloseKey(h)

		// Try to infer install location from DisplayIcon or UninstallString when missing
		if installLoc == "" {
			if inferred := inferAppDir(displayIcon); inferred != "" {
				installLoc = inferred
			} else if inferred := inferAppDir(uninstallStr); inferred != "" {
				installLoc = inferred
			}
		}

		sizeBytes := int64(0)
		sizeSource := "unknown"
		if hasEst && estKB > 0 {
			sizeBytes = int64(estKB) * 1024
			sizeSource = "registry"
		}

		result = append(result, model.InstalledApp{
			ID:              r.source + ":" + sub,
			Name:            name,
			Publisher:       publisher,
			Version:         version,
			InstallLocation: installLoc,
			UninstallString: uninstallStr,
			InstallDate:     installDate,
			SizeBytes:       sizeBytes,
			SizeSource:      sizeSource,
			Source:          r.source,
			SystemComponent: sysComp == 1,
		})
	}
	return result
}

func enumSubKeys(hkey syscall.Handle) []string {
	var names []string
	buf := make([]uint16, 256)
	for idx := uint32(0); ; idx++ {
		n := uint32(len(buf))
		r, _, _ := procRegEnumKeyExW.Call(
			uintptr(hkey),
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

func regReadString(hkey syscall.Handle, valName string) string {
	ptr, err := syscall.UTF16PtrFromString(valName)
	if err != nil {
		return ""
	}
	var typ uint32
	var n uint32
	if err := syscall.RegQueryValueEx(hkey, ptr, nil, &typ, nil, &n); err != nil || n == 0 {
		return ""
	}
	if typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
		return ""
	}
	buf := make([]uint16, (n+1)/2)
	if err := syscall.RegQueryValueEx(hkey, ptr, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n); err != nil {
		return ""
	}
	s := syscall.UTF16ToString(buf)
	if typ == syscall.REG_EXPAND_SZ && strings.Contains(s, "%") {
		s = expandEnvWindows(s)
	}
	return s
}

func regReadDWORD(hkey syscall.Handle, valName string) (uint32, bool) {
	ptr, err := syscall.UTF16PtrFromString(valName)
	if err != nil {
		return 0, false
	}
	var typ uint32
	var data uint32
	n := uint32(4)
	if err := syscall.RegQueryValueEx(hkey, ptr, nil, &typ, (*byte)(unsafe.Pointer(&data)), &n); err != nil {
		return 0, false
	}
	if typ != syscall.REG_DWORD {
		return 0, false
	}
	return data, true
}

func expandEnvWindows(s string) string {
	inPtr, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return s
	}
	buf := make([]uint16, 1024)
	n, _, _ := procExpandEnvStringsW.Call(
		uintptr(unsafe.Pointer(inPtr)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if n == 0 || int(n) > len(buf) {
		return s
	}
	return syscall.UTF16ToString(buf[:n])
}

func cleanDirPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, `"`)
	if p == "" {
		return ""
	}
	return filepath.Clean(p)
}

func inferAppDir(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.Contains(lower, "msiexec") || strings.Contains(lower, "rundll32") {
		return ""
	}
	var exePath string
	if strings.HasPrefix(s, `"`) {
		if end := strings.Index(s[1:], `"`); end > 0 {
			exePath = s[1 : end+1]
		}
	} else {
		if idx := strings.Index(s, ","); idx > 0 {
			exePath = strings.TrimSpace(s[:idx])
		} else if idx := strings.Index(strings.ToLower(s), ".exe"); idx > 0 {
			exePath = strings.TrimSpace(s[:idx+4])
		}
	}
	if exePath == "" {
		return ""
	}
	dir := filepath.Dir(filepath.Clean(exePath))
	if !isSafeAppDir(dir) {
		return ""
	}
	return dir
}

// isSafeAppDir prevents attributing shared system folders like C:\Program Files or C:\Windows to a single app.
func isSafeAppDir(dir string) bool {
	clean := strings.ToLower(strings.TrimRight(filepath.Clean(dir), `\`))
	if len(clean) <= 3 {
		return false
	}
	blocked := []string{
		`\windows`,
		`\program files`,
		`\program files (x86)`,
		`\program files\common files`,
		`\program files (x86)\common files`,
		`\programdata`,
		`\users`,
	}
	rel := clean
	if len(clean) >= 2 && clean[1] == ':' {
		rel = clean[2:]
	}
	for _, b := range blocked {
		if rel == b || strings.HasPrefix(rel, `\windows\`) {
			return false
		}
	}
	// Require at least 2 path segments below drive root (e.g. C:\Program Files\MyApp)
	parts := strings.Split(strings.TrimPrefix(rel, `\`), `\`)
	if len(parts) < 2 {
		return false
	}
	return true
}

func formatInstallDate(raw string) string {
	if len(raw) == 8 {
		return fmt.Sprintf("%s-%s-%s", raw[0:4], raw[4:6], raw[6:8])
	}
	return raw
}

type appxEntry struct {
	Name            string `json:"Name"`
	Publisher       string `json:"Publisher"`
	Version         string `json:"Version"`
	InstallLocation string `json:"InstallLocation"`
	PackageFullName string `json:"PackageFullName"`
}

func readStoreApps(ctx context.Context) []model.InstalledApp {
	subCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	psScript := `Get-AppxPackage | Where-Object { -not $_.IsFramework -and -not $_.NonRemovable -and $_.InstallLocation } | Select-Object Name, Publisher, Version, InstallLocation, PackageFullName | ConvertTo-Json -Compress`
	cmd := exec.CommandContext(subCtx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil
	}

	raw := bytes.TrimSpace(out.Bytes())
	if len(raw) == 0 {
		return nil
	}

	var entries []appxEntry
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil
		}
	} else if raw[0] == '{' {
		var single appxEntry
		if err := json.Unmarshal(raw, &single); err != nil {
			return nil
		}
		entries = []appxEntry{single}
	}

	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	results := make([]model.InstalledApp, len(entries))

	for i, e := range entries {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, item appxEntry) {
			defer wg.Done()
			defer func() { <-sem }()
			var sz int64
			src := "unknown"
			if item.InstallLocation != "" {
				c, cancel := context.WithTimeout(subCtx, 2*time.Second)
				sz, _ = scanner.DirSize(c, item.InstallLocation)
				cancel()
				if sz > 0 {
					src = "disk"
				}
			}
			// Clean display name (strip reverse-DNS prefixes like "Microsoft." if friendly)
			name := item.Name
			results[idx] = model.InstalledApp{
				ID:              "Store:" + item.PackageFullName,
				Name:            name,
				Publisher:       item.Publisher,
				Version:         item.Version,
				InstallLocation: item.InstallLocation,
				UninstallString: fmt.Sprintf(`powershell.exe -NoProfile -Command "Remove-AppxPackage -Package '%s'"`, item.PackageFullName),
				SizeBytes:       sz,
				SizeSource:      src,
				Source:          "Store",
			}
		}(i, e)
	}
	wg.Wait()

	filtered := make([]model.InstalledApp, 0, len(results))
	for _, r := range results {
		if r.Name != "" && r.SizeBytes >= 5*1024*1024 { // Only show meaningful Store apps (>= 5 MB)
			filtered = append(filtered, r)
		}
	}
	return filtered
}
