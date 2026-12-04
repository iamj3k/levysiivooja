package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"spacesweeper/internal/model"
)

func TestScanAndRemovePath(t *testing.T) {
	tmp := t.TempDir()

	// Create sample structure
	gameDir := filepath.Join(tmp, "Games", "BigGame")
	videoDir := filepath.Join(tmp, "Videos")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(videoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	pakPath := filepath.Join(gameDir, "data.pak")
	mp4Path := filepath.Join(videoDir, "clip.mp4")
	txtPath := filepath.Join(tmp, "readme.txt")

	if err := os.WriteFile(pakPath, make([]byte, 5000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mp4Path, make([]byte, 3000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(txtPath, make([]byte, 200), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Scan(context.Background(), tmp, nil)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	if res.Summary.TotalBytes != 8200 {
		t.Fatalf("expected total 8200 bytes, got %d", res.Summary.TotalBytes)
	}
	if res.Summary.FileCount != 3 {
		t.Fatalf("expected 3 files, got %d", res.Summary.FileCount)
	}

	top := res.GetTopFiles("", "", 10)
	if len(top) != 3 || top[0].Name != "data.pak" || top[0].Category != model.CatGame {
		t.Fatalf("unexpected top files: %+v", top)
	}

	tm := res.GetTreemap("", 3, 20)
	if tm == nil || tm.Size != 8200 || len(tm.Children) != 3 {
		t.Fatalf("unexpected treemap root: %+v", tm)
	}

	// Remove pakPath in memory and verify ancestor sizes & top files update
	if !res.RemovePath(pakPath) {
		t.Fatalf("RemovePath returned false")
	}
	if res.Summary.TotalBytes != 3200 {
		t.Fatalf("expected updated total 3200 bytes, got %d", res.Summary.TotalBytes)
	}
	topAfter := res.GetTopFiles("", "", 10)
	if len(topAfter) != 2 || topAfter[0].Name != "clip.mp4" {
		t.Fatalf("unexpected top files after removal: %+v", topAfter)
	}
}
