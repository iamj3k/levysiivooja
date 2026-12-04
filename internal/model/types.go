package model

import "time"

// DriveInfo represents a mounted filesystem / Windows drive letter.
type DriveInfo struct {
	Path        string  `json:"path"`
	Label       string  `json:"label"`
	DriveType   string  `json:"driveType"`
	TotalBytes  uint64  `json:"totalBytes"`
	FreeBytes   uint64  `json:"freeBytes"`
	UsedBytes   uint64  `json:"usedBytes"`
	UsedPercent float64 `json:"usedPercent"`
}

// FileCategory classifies files for WinDirStat-style treemap coloring and filtering.
type FileCategory string

const (
	CatGame      FileCategory = "game"
	CatVideo     FileCategory = "video"
	CatArchive   FileCategory = "archive"
	CatBinary    FileCategory = "binary"
	CatAudio     FileCategory = "audio"
	CatImage     FileCategory = "image"
	CatDocument  FileCategory = "document"
	CatCode      FileCategory = "code"
	CatDiskImage FileCategory = "disk_image"
	CatCache     FileCategory = "cache"
	CatOther     FileCategory = "other"
	CatDir       FileCategory = "dir"
)

// FileNode represents a directory or file in the scanned filesystem tree.
type FileNode struct {
	Name        string       `json:"name"`
	Path        string       `json:"path"`
	Size        int64        `json:"size"`
	IsDir       bool         `json:"isDir"`
	FileCount   int64        `json:"fileCount"`
	DirCount    int64        `json:"dirCount"`
	Category    FileCategory `json:"category"`
	Ext         string       `json:"ext,omitempty"`
	ModTime     int64        `json:"modTime,omitempty"`
	Children    []*FileNode  `json:"children,omitempty"`
	HasChildren bool         `json:"hasChildren,omitempty"`
	ParentPath  string       `json:"parentPath,omitempty"`
}

// LargeFileEntry represents an individual large file for the Top Largest Files view.
type LargeFileEntry struct {
	Name     string       `json:"name"`
	Path     string       `json:"path"`
	Dir      string       `json:"dir"`
	Size     int64        `json:"size"`
	Ext      string       `json:"ext"`
	Category FileCategory `json:"category"`
	ModTime  int64        `json:"modTime"`
}

// CategoryStat summarizes space usage per file category.
type CategoryStat struct {
	Category FileCategory `json:"category"`
	Bytes    int64        `json:"bytes"`
	Count    int64        `json:"count"`
}

// ScanProgress tracks real-time progress of a disk scan.
type ScanProgress struct {
	Scanning      bool   `json:"scanning"`
	Done          bool   `json:"done"`
	Canceled      bool   `json:"canceled"`
	RootPath      string `json:"rootPath"`
	CurrentPath   string `json:"currentPath"`
	FilesScanned  int64  `json:"filesScanned"`
	DirsScanned   int64  `json:"dirsScanned"`
	BytesScanned  int64  `json:"bytesScanned"`
	ErrorsSkipped int64  `json:"errorsSkipped"`
	ElapsedMs     int64  `json:"elapsedMs"`
	Error         string `json:"error,omitempty"`
}

// ScanSummary gives high-level results of a completed scan.
type ScanSummary struct {
	RootPath      string          `json:"rootPath"`
	TotalBytes    int64           `json:"totalBytes"`
	FileCount     int64           `json:"fileCount"`
	DirCount      int64           `json:"dirCount"`
	ErrorsSkipped int64           `json:"errorsSkipped"`
	ElapsedMs     int64           `json:"elapsedMs"`
	CompletedAt   time.Time       `json:"completedAt"`
	Categories    []CategoryStat  `json:"categories"`
}

// InstalledApp represents a Windows installed program (Registry Uninstall or Store/Appx).
type InstalledApp struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Publisher       string `json:"publisher"`
	Version         string `json:"version"`
	InstallLocation string `json:"installLocation"`
	UninstallString string `json:"uninstallString"`
	InstallDate     string `json:"installDate"`
	SizeBytes       int64  `json:"sizeBytes"`
	SizeSource      string `json:"sizeSource"` // "disk", "registry", "unknown"
	Source          string `json:"source"`     // "HKLM", "HKLM32", "HKCU", "Store"
	SystemComponent bool   `json:"systemComponent"`
}

// LauncherItem represents a game, hidden download cache, workshop folder, orphan install, or system bloat item.
type LauncherItem struct {
	ID          string `json:"id"`
	Launcher    string `json:"launcher"`    // "Steam", "Epic Games", "Xbox", "EA / Origin", "Ubisoft", "GOG", "Battle.net", "Riot Games", "Rockstar", "Modit", "Välimuistit"
	Kind        string `json:"kind"`        // "game", "download", "workshop", "shadercache", "orphan", "cache", "vm_disk", "junk"
	KindLabel   string `json:"kindLabel"`   // Finnish label
	Name        string `json:"name"`
	Path        string `json:"path"`
	SizeBytes   int64  `json:"sizeBytes"`
	FileCount   int64  `json:"fileCount"`
	AppID       string `json:"appId,omitempty"`
	Description string `json:"description,omitempty"`
	SafeToClean bool   `json:"safeToClean"` // True for leftover downloads, caches, temp files
}

// LauncherScanResult holds all discovered launcher games and hidden space hogs.
type LauncherScanResult struct {
	ScannedAt    time.Time      `json:"scannedAt"`
	TotalBytes   int64          `json:"totalBytes"`
	Cleanable    int64          `json:"cleanableBytes"`
	Items        []LauncherItem `json:"items"`
	LauncherSums map[string]int64 `json:"launcherSums"`
}
