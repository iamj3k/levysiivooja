//go:build windows

package sysops

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"spacesweeper/internal/model"
)

var (
	modKernel32              = syscall.NewLazyDLL("kernel32.dll")
	procGetLogicalDriveStrsW = modKernel32.NewProc("GetLogicalDriveStringsW")
	procGetDriveTypeW        = modKernel32.NewProc("GetDriveTypeW")
	procGetDiskFreeSpaceExW  = modKernel32.NewProc("GetDiskFreeSpaceExW")
	procGetVolumeInfoW       = modKernel32.NewProc("GetVolumeInformationW")

	modShell32           = syscall.NewLazyDLL("shell32.dll")
	procSHFileOperationW = modShell32.NewProc("SHFileOperationW")
)

const (
	driveRemovable = 2
	driveFixed     = 3
	driveRemote    = 4

	foDelete           = 0x0003
	fofSilent          = 0x0004
	fofNoConfirmation  = 0x0010
	fofAllowUndo       = 0x0040
	fofNoErrorUI       = 0x0400
)

// shFileOpStructW matches Win32 SHFILEOPSTRUCTW on 64-bit Windows (amd64/arm64).
type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

// ListDrives enumerates mounted Windows drives with space stats and volume labels.
func ListDrives() ([]model.DriveInfo, error) {
	buf := make([]uint16, 256)
	n, _, err := procGetLogicalDriveStrsW.Call(
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if n == 0 {
		return nil, fmt.Errorf("GetLogicalDriveStringsW failed: %w", err)
	}

	var drives []model.DriveInfo
	start := 0
	for i := 0; i < int(n); i++ {
		if buf[i] != 0 {
			continue
		}
		if i == start {
			break
		}
		root := syscall.UTF16ToString(buf[start:i])
		start = i + 1

		rootPtr, err := syscall.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		dtype, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
		if dtype != driveFixed && dtype != driveRemovable && dtype != driveRemote {
			continue
		}

		var freeAvail, totalBytes, totalFree uint64
		r, _, _ := procGetDiskFreeSpaceExW.Call(
			uintptr(unsafe.Pointer(rootPtr)),
			uintptr(unsafe.Pointer(&freeAvail)),
			uintptr(unsafe.Pointer(&totalBytes)),
			uintptr(unsafe.Pointer(&totalFree)),
		)
		if r == 0 || totalBytes == 0 {
			continue
		}

		volBuf := make([]uint16, 261)
		procGetVolumeInfoW.Call(
			uintptr(unsafe.Pointer(rootPtr)),
			uintptr(unsafe.Pointer(&volBuf[0])),
			uintptr(len(volBuf)),
			0, 0, 0, 0, 0,
		)
		label := strings.TrimSpace(syscall.UTF16ToString(volBuf))
		if label == "" {
			switch dtype {
			case driveFixed:
				label = "Paikallinen levy"
			case driveRemovable:
				label = "Siirrettävä levy"
			case driveRemote:
				label = "Verkkoasema"
			}
		}

		driveTypeStr := "Kiintolevy"
		if dtype == driveRemovable {
			driveTypeStr = "USB / Siirrettävä"
		} else if dtype == driveRemote {
			driveTypeStr = "Verkkoasema"
		}

		used := uint64(0)
		if totalBytes >= totalFree {
			used = totalBytes - totalFree
		}
		pct := (float64(used) / float64(totalBytes)) * 100.0

		drives = append(drives, model.DriveInfo{
			Path:        root,
			Label:       label,
			DriveType:   driveTypeStr,
			TotalBytes:  totalBytes,
			FreeBytes:   totalFree,
			UsedBytes:   used,
			UsedPercent: pct,
		})
	}

	return drives, nil
}

// MoveToRecycleBin sends a file or folder safely to the Windows Recycle Bin.
func MoveToRecycleBin(targetPath string) error {
	if err := ValidateDeletePath(targetPath); err != nil {
		return err
	}
	clean := filepath.Clean(targetPath)
	if _, err := os.Lstat(clean); err != nil {
		return fmt.Errorf("kohdetta ei löydy: %w", err)
	}

	// pFrom must be double-null-terminated UTF-16
	encoded := utf16.Encode([]rune(clean))
	encoded = append(encoded, 0, 0)

	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  &encoded[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofNoErrorUI | fofSilent,
	}

	ret, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
	if ret != 0 {
		return fmt.Errorf("roskakoriin siirto epäonnistui (Win32 koodi 0x%x) — tiedosto voi olla lukittu tai liian suuri roskakoriin", ret)
	}
	if op.fAnyOperationsAborted != 0 {
		return errors.New("poisto keskeytettiin")
	}
	return nil
}

// DeletePermanently deletes a file or folder permanently after safety validation.
func DeletePermanently(targetPath string) error {
	if err := ValidateDeletePath(targetPath); err != nil {
		return err
	}
	clean := filepath.Clean(targetPath)
	if _, err := os.Lstat(clean); err != nil {
		return fmt.Errorf("kohdetta ei löydy: %w", err)
	}
	return os.RemoveAll(clean)
}

// OpenInExplorer opens the folder or selects the file in Windows Explorer.
func OpenInExplorer(targetPath string) error {
	clean := filepath.Clean(targetPath)
	info, err := os.Stat(clean)
	if err != nil {
		// Try parent directory if file no longer exists
		parent := filepath.Dir(clean)
		if _, pErr := os.Stat(parent); pErr == nil {
			cmd := exec.Command("explorer.exe", parent)
			return cmd.Start()
		}
		return fmt.Errorf("polkua ei löydy: %w", err)
	}

	if info.IsDir() {
		cmd := exec.Command("explorer.exe", clean)
		return cmd.Start()
	}

	// Use raw CmdLine so explorer.exe parses /select,"path with spaces" accurately
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: fmt.Sprintf(`explorer.exe /select,"%s"`, clean),
	}
	return cmd.Start()
}

// RunUninstaller launches a Windows UninstallString command.
func RunUninstaller(uninstallCmd string) error {
	trimmed := strings.TrimSpace(uninstallCmd)
	if trimmed == "" {
		return errors.New("poistokomentoa ei ole määritetty")
	}

	// If it's MsiExec /I{GUID}, switch /I to /X so it uninstalls instead of repairing
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "msiexec") {
		trimmed = strings.Replace(trimmed, "/I", "/X", 1)
		trimmed = strings.Replace(trimmed, "/i", "/X", 1)
	}

	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true,
		CmdLine:    fmt.Sprintf(`cmd.exe /C start "" %s`, trimmed),
	}
	return cmd.Start()
}

// OpenAppWindow opens the UI in a clean desktop window using Edge/Chrome --app mode,
// falling back to the default browser.
func OpenAppWindow(url string) error {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
	}

	for _, exe := range candidates {
		if exe == "" {
			continue
		}
		if _, err := os.Stat(exe); err == nil {
			cmd := exec.Command(exe,
				"--app="+url,
				"--window-size=1420,900",
				"--new-window",
			)
			if err := cmd.Start(); err == nil {
				return nil
			}
		}
	}

	// Fallback: default Windows browser
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	return cmd.Start()
}
