package launchers

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScanAllSteamAndEpicLayout(t *testing.T) {
	tmp := t.TempDir()

	// Create fake Steam library
	steamRoot := filepath.Join(tmp, "SteamLibrary")
	steamapps := filepath.Join(steamRoot, "steamapps")
	gameDir := filepath.Join(steamapps, "common", "Cyberpunk 2077")
	orphanDir := filepath.Join(steamapps, "common", "OldDeletedGame")
	dlDir := filepath.Join(steamapps, "downloading", "1091500")
	wsDir := filepath.Join(steamapps, "workshop", "content", "1091500")

	for _, d := range []string{gameDir, orphanDir, dlDir, wsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	acf := `"AppState" { "appid" "1091500" "name" "Cyberpunk 2077" "installdir" "Cyberpunk 2077" "SizeOnDisk" "5000000" }`
	if err := os.WriteFile(filepath.Join(steamapps, "appmanifest_1091500.acf"), []byte(acf), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gameDir, "game.pak"), make([]byte, 2*1024*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphanDir, "leftover.bin"), make([]byte, 2*1024*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dlDir, "chunk.tmp"), make([]byte, 3*1024*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "mod.pak"), make([]byte, 2*1024*1024), 0o644); err != nil {
		t.Fatal(err)
	}

	// Create fake Epic Games orphan + hidden .egstore/Pending
	epicGame := filepath.Join(tmp, "Epic Games", "Fortnite")
	egPending := filepath.Join(epicGame, ".egstore", "Pending")
	if err := os.MkdirAll(egPending, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(epicGame, "pak0.pak"), make([]byte, 2*1024*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(egPending, "update.chunk"), make([]byte, 2*1024*1024), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ScanAll(context.Background(), []string{tmp})

	foundKinds := map[string]bool{}
	for _, it := range res.Items {
		foundKinds[it.Launcher+":"+it.Kind] = true
	}

	expected := []string{
		"Steam:game",
		"Steam:orphan",
		"Steam:download",
		"Steam:workshop",
		"Epic Games:orphan",
		"Epic Games:download",
	}
	for _, exp := range expected {
		if !foundKinds[exp] {
			t.Errorf("expected launcher item %q to be detected; found: %+v", exp, foundKinds)
		}
	}
}
