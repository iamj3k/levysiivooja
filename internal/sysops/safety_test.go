package sysops

import "testing"

func TestValidateDeletePath(t *testing.T) {
	blocked := []string{
		"",
		"/",
		"C:",
		`C:\`,
		`D:\`,
		`C:\Windows`,
		`c:\windows\`,
		`C:\Windows\System32`,
		`C:\Windows\System32\cmd.exe`,
		`C:\Windows\SysWOW64\kernel32.dll`,
		`C:\Program Files`,
		`C:\Program Files (x86)`,
		`C:\Users`,
		`C:\Users\Jake`,
		`\\server\share`,
	}
	for _, p := range blocked {
		if err := ValidateDeletePath(p); err == nil {
			t.Errorf("expected path %q to be blocked, but was allowed", p)
		}
	}

	allowed := []string{
		`C:\Windows\Temp\old.tmp`,
		`C:\Windows\SoftwareDistribution\Download\abc`,
		`C:\Program Files (x86)\Steam\steamapps\downloading\12345`,
		`C:\Users\Jake\Downloads\big_installer.exe`,
		`D:\Games\Cyberpunk 2077`,
		`/tmp/testfile.bin`,
	}
	for _, p := range allowed {
		if err := ValidateDeletePath(p); err != nil {
			t.Errorf("expected path %q to be allowed, got error: %v", p, err)
		}
	}
}
