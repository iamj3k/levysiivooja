package launchers

import "testing"

func TestParseLibraryFoldersVDF(t *testing.T) {
	vdf := `
"libraryfolders"
{
	"0"
	{
		"path"		"C:\\Program Files (x86)\\Steam"
		"label"		""
		"apps"
		{
			"730"		"35000000000"
		}
	}
	"1"
	{
		"path"		"D:\\SteamLibrary"
		"label"		"Games"
	}
}
`
	paths := ParseLibraryFoldersVDF(vdf)
	if len(paths) != 2 {
		t.Fatalf("expected 2 library paths, got %d: %v", len(paths), paths)
	}
	foundC, foundD := false, false
	for _, p := range paths {
		if p == `C:\Program Files (x86)\Steam` {
			foundC = true
		}
		if p == `D:\SteamLibrary` {
			foundD = true
		}
	}
	if !foundC || !foundD {
		t.Fatalf("missing expected library paths: %v", paths)
	}
}

func TestParseAppManifestACF(t *testing.T) {
	acf := `
"AppState"
{
	"appid"		"1091500"
	"Universe"	"1"
	"name"		"Cyberpunk 2077"
	"installdir"	"Cyberpunk 2077"
	"SizeOnDisk"	"84215045120"
}
`
	m, ok := ParseAppManifestACF(acf)
	if !ok {
		t.Fatal("ParseAppManifestACF returned false")
	}
	if m.AppID != "1091500" || m.Name != "Cyberpunk 2077" || m.InstallDir != "Cyberpunk 2077" || m.SizeOnDisk != 84215045120 {
		t.Fatalf("unexpected manifest: %+v", m)
	}
}
