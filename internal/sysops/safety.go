package sysops

import (
	"errors"
	"path/filepath"
	"strings"
)

// ValidateDeletePath blocks deleting root drives, core Windows system directories,
// and top-level system directories to prevent catastrophic accidents.
func ValidateDeletePath(rawPath string) error {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return errors.New("tyhjä polku")
	}

	// Normalize separators for consistent cross-platform checks
	norm := strings.ReplaceAll(trimmed, "/", `\`)
	// Trim trailing slashes except for root like C:\
	normTrimmed := strings.TrimRight(norm, `\`)

	// Check POSIX roots
	if trimmed == "/" || filepath.Clean(trimmed) == "/" {
		return errors.New("juurihakemistoa ei voi poistaa")
	}

	// Check Windows drive roots like "C:", "C:\", "D:\"
	if len(normTrimmed) == 2 && normTrimmed[1] == ':' {
		return errors.New("koko aseman juurta ei voi poistaa")
	}

	// Check UNC roots like \\server\share
	if strings.HasPrefix(normTrimmed, `\\`) {
		parts := strings.Split(strings.TrimPrefix(normTrimmed, `\\`), `\`)
		if len(parts) <= 2 {
			return errors.New("verkkojaon juurta ei voi poistaa")
		}
	}

	lower := strings.ToLower(normTrimmed)
	// Strip drive prefix if present (e.g. "c:\windows" -> "\windows")
	rel := lower
	if len(lower) >= 2 && lower[1] == ':' {
		rel = lower[2:]
	}

	protectedExact := map[string]bool{
		`\windows`:                    true,
		`\windows\system32`:           true,
		`\windows\syswow64`:           true,
		`\windows\winsxs`:             true,
		`\windows\boot`:               true,
		`\program files`:              true,
		`\program files (x86)`:        true,
		`\programdata`:                true,
		`\users`:                      true,
		`\system volume information`:  true,
		`\recovery`:                   true,
		`\boot`:                       true,
		`\efi`:                        true,
		`/etc`:                        true,
		`/usr`:                        true,
		`/bin`:                        true,
		`/sbin`:                       true,
		`/lib`:                        true,
		`/boot`:                       true,
		`/home`:                       true,
		`/root`:                       true,
		`/var`:                        true,
	}

	if protectedExact[rel] || protectedExact[strings.ToLower(filepath.Clean(trimmed))] {
		return errors.New("järjestelmäkansiota ei saa poistaa tästä työkalusta")
	}

	// Protect anything directly inside System32 or SysWOW64
	if strings.HasPrefix(rel, `\windows\system32\`) || strings.HasPrefix(rel, `\windows\syswow64\`) || strings.HasPrefix(rel, `\windows\winsxs\`) {
		return errors.New("Windowsin kriittisiä järjestelmätiedostoja ei saa poistaa")
	}

	// Protect direct user profile root like C:\Users\Username
	if strings.HasPrefix(rel, `\users\`) {
		rest := strings.TrimPrefix(rel, `\users\`)
		if !strings.Contains(rest, `\`) {
			return errors.New("käyttäjäprofiilin juurikansiota ei voi poistaa")
		}
	}

	return nil
}
