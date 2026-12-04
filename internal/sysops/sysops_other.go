//go:build !windows

package sysops

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	"spacesweeper/internal/model"
)

// ListDrives returns mounted root/home filesystem stats on non-Windows systems.
func ListDrives() ([]model.DriveInfo, error) {
	paths := []struct {
		path  string
		label string
	}{
		{"/", "Root"},
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		paths = append(paths, struct {
			path  string
			label string
		}{home, "Home"})
	}

	var drives []model.DriveInfo
	for _, item := range paths {
		var st syscall.Statfs_t
		if err := syscall.Statfs(item.path, &st); err != nil {
			continue
		}
		total := st.Blocks * uint64(st.Bsize)
		free := st.Bavail * uint64(st.Bsize)
		used := uint64(0)
		if total >= free {
			used = total - free
		}
		pct := 0.0
		if total > 0 {
			pct = (float64(used) / float64(total)) * 100.0
		}
		drives = append(drives, model.DriveInfo{
			Path:        item.path,
			Label:       item.label,
			DriveType:   "Kiintolevy",
			TotalBytes:  total,
			FreeBytes:   free,
			UsedBytes:   used,
			UsedPercent: pct,
		})
	}
	return drives, nil
}

// MoveToRecycleBin uses trash-put if available, or returns a helpful message on non-Windows.
func MoveToRecycleBin(targetPath string) error {
	if err := ValidateDeletePath(targetPath); err != nil {
		return err
	}
	clean := filepath.Clean(targetPath)
	if _, err := os.Lstat(clean); err != nil {
		return fmt.Errorf("kohdetta ei löydy: %w", err)
	}
	if trashPut, err := exec.LookPath("trash-put"); err == nil {
		return exec.Command(trashPut, clean).Run()
	}
	return errors.New("roskakoriin siirto vaatii Windowsin tai trash-cli:n — käytä pysyvää poistoa")
}

// DeletePermanently removes a file or folder permanently after safety validation.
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

// OpenInExplorer opens the path in the OS file manager on macOS/Linux.
func OpenInExplorer(targetPath string) error {
	clean := filepath.Clean(targetPath)
	info, err := os.Stat(clean)
	if err != nil {
		return err
	}
	dir := clean
	if !info.IsDir() {
		dir = filepath.Dir(clean)
	}
	if runtime.GOOS == "darwin" {
		return exec.Command("open", "-R", clean).Start()
	}
	return exec.Command("xdg-open", dir).Start()
}

// RunUninstaller is only supported on Windows.
func RunUninstaller(uninstallCmd string) error {
	return errors.New("poisto-ohjelman käynnistys on käytettävissä vain Windowsissa")
}

// OpenAppWindow opens the browser on macOS/Linux.
func OpenAppWindow(url string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", url).Start()
	}
	if _, err := exec.LookPath("xdg-open"); err == nil {
		return exec.Command("xdg-open", url).Start()
	}
	return nil
}
