package server

import (
	"path/filepath"
	"sort"
	"time"

	"spacesweeper/internal/model"
	"spacesweeper/internal/scanner"
)

const gb = int64(1024 * 1024 * 1024)
const mb = int64(1024 * 1024)

func demoDrives() []model.DriveInfo {
	return []model.DriveInfo{
		{
			Path:        `C:\`,
			Label:       "Windows SSD",
			DriveType:   "Kiintolevy",
			TotalBytes:  1000 * uint64(gb),
			UsedBytes:   862 * uint64(gb),
			FreeBytes:   138 * uint64(gb),
			UsedPercent: 86.2,
		},
		{
			Path:        `D:\`,
			Label:       "Pelilevy NVMe",
			DriveType:   "Kiintolevy",
			TotalBytes:  2000 * uint64(gb),
			UsedBytes:   1640 * uint64(gb),
			FreeBytes:   360 * uint64(gb),
			UsedPercent: 82.0,
		},
	}
}

func demoApps() []model.InstalledApp {
	return []model.InstalledApp{
		{ID: "demo:1", Name: "Adobe Premiere Pro 2025", Publisher: "Adobe Inc.", Version: "25.1.0", InstallLocation: `C:\Program Files\Adobe\Adobe Premiere Pro 2025`, UninstallString: `C:\Program Files\Adobe\Uninstall.exe`, InstallDate: "2025-09-14", SizeBytes: 11*gb + 400*mb, SizeSource: "disk", Source: "HKLM"},
		{ID: "demo:2", Name: "Visual Studio Community 2022", Publisher: "Microsoft Corporation", Version: "17.12.4", InstallLocation: `C:\Program Files\Microsoft Visual Studio\2022\Community`, UninstallString: `C:\Program Files (x86)\Microsoft Visual Studio\Installer\vs_installer.exe`, InstallDate: "2025-06-02", SizeBytes: 18*gb + 700*mb, SizeSource: "disk", Source: "HKLM"},
		{ID: "demo:3", Name: "Unity 6000.0.28f1", Publisher: "Unity Technologies", Version: "6000.0.28f1", InstallLocation: `C:\Program Files\Unity\Hub\Editor\6000.0.28f1`, UninstallString: `C:\Program Files\Unity\Hub\Editor\6000.0.28f1\Uninstall.exe`, InstallDate: "2026-01-19", SizeBytes: 14*gb + 200*mb, SizeSource: "disk", Source: "HKLM"},
		{ID: "demo:4", Name: "Docker Desktop", Publisher: "Docker Inc.", Version: "4.38.0", InstallLocation: `C:\Program Files\Docker\Docker`, UninstallString: `C:\Program Files\Docker\Docker\Docker Desktop Installer.exe uninstall`, InstallDate: "2025-11-05", SizeBytes: 3*gb + 100*mb, SizeSource: "disk", Source: "HKLM"},
		{ID: "demo:5", Name: "Blender 4.3", Publisher: "Blender Foundation", Version: "4.3.2", InstallLocation: `C:\Program Files\Blender Foundation\Blender 4.3`, UninstallString: `MsiExec.exe /X{BLENDER-432}`, InstallDate: "2026-02-01", SizeBytes: 1*gb + 350*mb, SizeSource: "disk", Source: "HKLM"},
		{ID: "demo:6", Name: "DaVinci Resolve", Publisher: "Blackmagic Design", Version: "19.1", InstallLocation: `C:\Program Files\Blackmagic Design\DaVinci Resolve`, UninstallString: `MsiExec.exe /X{RESOLVE-191}`, InstallDate: "2025-10-12", SizeBytes: 5*gb + 800*mb, SizeSource: "disk", Source: "HKLM"},
		{ID: "demo:7", Name: "Discord", Publisher: "Discord Inc.", Version: "1.0.9178", InstallLocation: `C:\Users\User\AppData\Local\Discord`, UninstallString: `C:\Users\User\AppData\Local\Discord\Update.exe --uninstall`, InstallDate: "2024-03-20", SizeBytes: 790 * mb, SizeSource: "disk", Source: "HKCU"},
		{ID: "demo:8", Name: "Spotify", Publisher: "Spotify AB", Version: "1.2.52", InstallLocation: `C:\Users\User\AppData\Roaming\Spotify`, UninstallString: `C:\Users\User\AppData\Roaming\Spotify\Spotify.exe /UNINSTALL`, InstallDate: "2024-07-11", SizeBytes: 420 * mb, SizeSource: "disk", Source: "Store"},
	}
}

func demoLaunchers() model.LauncherScanResult {
	items := []model.LauncherItem{
		{ID: "l:1", Launcher: "Steam", Kind: "game", KindLabel: "Steam-peli", Name: "Cyberpunk 2077", Path: `D:\SteamLibrary\steamapps\common\Cyberpunk 2077`, SizeBytes: 84 * gb, FileCount: 1420, AppID: "1091500", Description: `Kirjasto: D:\SteamLibrary (AppID 1091500)`},
		{ID: "l:2", Launcher: "Steam", Kind: "download", KindLabel: "Latausjäänne (downloading)", Name: "Baldur's Gate 3 — latauskansio (downloading)", Path: `D:\SteamLibrary\steamapps\downloading\1086940`, SizeBytes: 47 * gb, FileCount: 890, AppID: "1086940", Description: "Keskeneräinen tai jumiin jäänyt Steam-lataus/päivitys", SafeToClean: true},
		{ID: "l:3", Launcher: "Steam", Kind: "workshop", KindLabel: "Workshop-modit", Name: "Cities: Skylines — Workshop-modit", Path: `D:\SteamLibrary\steamapps\workshop\content\255710`, SizeBytes: 23 * gb, FileCount: 6410, AppID: "255710", Description: "Steam Workshop -lisäosat ja modit"},
		{ID: "l:4", Launcher: "Steam", Kind: "orphan", KindLabel: "Orpo Steam-kansio", Name: "ARK Survival Evolved", Path: `C:\Program Files (x86)\Steam\steamapps\common\ARK`, SizeBytes: 112 * gb, FileCount: 9800, Description: "Ei näy Steamin asennuslistassa (mahdollinen vanha jäänne poistetusta pelistä)"},
		{ID: "l:5", Launcher: "Epic Games", Kind: "game", KindLabel: "Epic Games -peli", Name: "Fortnite", Path: `D:\Epic Games\Fortnite`, SizeBytes: 76 * gb, FileCount: 2340, Description: "Epic Games Launcherin asentama peli"},
		{ID: "l:6", Launcher: "Epic Games", Kind: "download", KindLabel: "Piilotettu latausjäänne (.egstore)", Name: "Fortnite — .egstore\\Pending", Path: `D:\Epic Games\Fortnite\.egstore\Pending`, SizeBytes: 19 * gb, FileCount: 410, Description: "Epic Gamesin piilotettu päivitys-/latauskansio pelin sisällä", SafeToClean: true},
		{ID: "l:7", Launcher: "Epic Games", Kind: "cache", KindLabel: "VaultCache-välimuisti", Name: "Epic / Unreal VaultCache", Path: `C:\ProgramData\Epic\EpicGamesLauncher\VaultCache`, SizeBytes: 31 * gb, FileCount: 1120, Description: "Unreal Engine / Epic -pakettien ladattu välimuisti", SafeToClean: true},
		{ID: "l:8", Launcher: "Battle.net", Kind: "game", KindLabel: "Battle.net -peli", Name: "Call of Duty", Path: `D:\Games\Call of Duty`, SizeBytes: 148 * gb, FileCount: 4120, Description: "Blizzard / Battle.net -pelikansio"},
		{ID: "l:9", Launcher: "Xbox / MS Store", Kind: "game", KindLabel: "Xbox / Store -peli", Name: "Forza Horizon 5", Path: `D:\XboxGames\Forza Horizon 5`, SizeBytes: 134 * gb, FileCount: 3100, Description: "Xbox App / Microsoft Store -asennus (XboxGames)"},
		{ID: "l:10", Launcher: "EA / Origin", Kind: "game", KindLabel: "EA / Origin -peli", Name: "Battlefield 2042", Path: `D:\EA Games\Battlefield 2042`, SizeBytes: 89 * gb, FileCount: 1680, Description: "EA App / Origin -peliasennus"},
		{ID: "l:11", Launcher: "Riot Games", Kind: "game", KindLabel: "Riot Games -peli", Name: "VALORANT", Path: `C:\Riot Games\VALORANT`, SizeBytes: 44 * gb, FileCount: 950, Description: "Riot Games -asennus"},
		{ID: "l:12", Launcher: "Välimuistit & Piilotetut", Kind: "vm_disk", KindLabel: "Virtuaalilevy (VHDX)", Name: "Docker Desktop WSL-levy", Path: `C:\Users\User\AppData\Local\Docker\wsl`, SizeBytes: 62 * gb, FileCount: 3, Description: "Dockerin virtuaalilevy — voi kasvaa kymmeniin gigatavuihin"},
		{ID: "l:13", Launcher: "Välimuistit & Piilotetut", Kind: "shadercache", KindLabel: "Shader-välimuisti", Name: "NVIDIA DXCache", Path: `C:\Users\User\AppData\Local\NVIDIA\DXCache`, SizeBytes: 8 * gb, FileCount: 1520, Description: "NVIDIA DirectX -varjostinvälimuisti (luodaan uudelleen)", SafeToClean: true},
		{ID: "l:14", Launcher: "Välimuistit & Piilotetut", Kind: "cache", KindLabel: "Päivitysvälimuisti", Name: "Windows Update -latausvälimuisti", Path: `C:\Windows\SoftwareDistribution\Download`, SizeBytes: 6 * gb, FileCount: 840, Description: "Vanhojen Windows-päivitysten asennuspaketit", SafeToClean: true},
	}

	sort.Slice(items, func(i, j int) bool { return items[i].SizeBytes > items[j].SizeBytes })
	sums := map[string]int64{}
	var total, cleanable int64
	for _, it := range items {
		total += it.SizeBytes
		sums[it.Launcher] += it.SizeBytes
		if it.SafeToClean {
			cleanable += it.SizeBytes
		}
	}
	return model.LauncherScanResult{
		ScannedAt:    time.Now(),
		TotalBytes:   total,
		Cleanable:    cleanable,
		Items:        items,
		LauncherSums: sums,
	}
}

func demoScanResult(rootPath string) *scanner.ScanResult {
	if rootPath == "" {
		rootPath = `C:\`
	}
	mkFile := func(parent, name string, size int64, ext string) *model.FileNode {
		return &model.FileNode{
			Name:       name,
			Path:       parent + `\` + name,
			Size:       size,
			IsDir:      false,
			FileCount:  1,
			Category:   scanner.CategorizeExt(ext),
			Ext:        ext,
			ModTime:    time.Now().Add(-72 * time.Hour).Unix(),
			ParentPath: parent,
		}
	}
	mkDir := func(parent, name string, children ...*model.FileNode) *model.FileNode {
		p := name
		if parent != "" {
			if parent[len(parent)-1] == '\\' {
				p = parent + name
			} else {
				p = parent + `\` + name
			}
		}
		d := &model.FileNode{
			Name:        name,
			Path:        p,
			IsDir:       true,
			Category:    model.CatDir,
			ParentPath:  parent,
			Children:    children,
			HasChildren: len(children) > 0,
		}
		for _, ch := range children {
			ch.ParentPath = p
			d.Size += ch.Size
			d.FileCount += ch.FileCount
			if ch.IsDir {
				d.DirCount += ch.DirCount + 1
			}
		}
		sort.Slice(d.Children, func(i, j int) bool { return d.Children[i].Size > d.Children[j].Size })
		return d
	}

	steam := mkDir(`C:\Program Files (x86)`, "Steam",
		mkDir(`C:\Program Files (x86)\Steam`, "steamapps",
			mkDir(`C:\Program Files (x86)\Steam\steamapps`, "common",
				mkDir(`C:\Program Files (x86)\Steam\steamapps\common`, "ARK",
					mkFile(`C:\Program Files (x86)\Steam\steamapps\common\ARK`, "SeekFreeContent.pak", 68*gb, ".pak"),
					mkFile(`C:\Program Files (x86)\Steam\steamapps\common\ARK`, "Genesis.pak", 44*gb, ".pak"),
				),
				mkDir(`C:\Program Files (x86)\Steam\steamapps\common`, "Counter-Strike 2",
					mkFile(`C:\Program Files (x86)\Steam\steamapps\common\Counter-Strike 2`, "pak01_dir.vpk", 38*gb, ".vpk"),
				),
			),
			mkDir(`C:\Program Files (x86)\Steam\steamapps`, "downloading",
				mkFile(`C:\Program Files (x86)\Steam\steamapps\downloading`, "1086940_chunk.tmp", 47*gb, ".tmp"),
			),
		),
	)

	users := mkDir(`C:\`, "Users",
		mkDir(`C:\Users`, "User",
			mkDir(`C:\Users\User`, "Videos",
				mkFile(`C:\Users\User\Videos`, "OBS_Recording_2026_4K.mkv", 34*gb, ".mkv"),
				mkFile(`C:\Users\User\Videos`, "ShadowPlay_Highlight_Compilation.mp4", 19*gb, ".mp4"),
			),
			mkDir(`C:\Users\User`, "Downloads",
				mkFile(`C:\Users\User\Downloads`, "Win11_24H2_English_x64.iso", 6*gb+300*mb, ".iso"),
				mkFile(`C:\Users\User\Downloads`, "UnrealEngine_Assets_Pack.zip", 14*gb, ".zip"),
				mkFile(`C:\Users\User\Downloads`, "NVIDIA_Driver_566.exe", 780*mb, ".exe"),
			),
			mkDir(`C:\Users\User`, "AppData",
				mkDir(`C:\Users\User\AppData`, "Local",
					mkDir(`C:\Users\User\AppData\Local`, "Docker",
						mkFile(`C:\Users\User\AppData\Local\Docker`, "ext4.vhdx", 62*gb, ".vhdx"),
					),
					mkDir(`C:\Users\User\AppData\Local`, "NVIDIA",
						mkFile(`C:\Users\User\AppData\Local\NVIDIA`, "dx_shader_cache.cache", 8*gb, ".cache"),
					),
				),
			),
		),
	)

	progData := mkDir(`C:\`, "ProgramData",
		mkDir(`C:\ProgramData`, "Epic",
			mkFile(`C:\ProgramData\Epic`, "VaultCache_Metahuman.pak", 31*gb, ".pak"),
		),
	)

	progFiles := mkDir(`C:\`, "Program Files",
		mkDir(`C:\Program Files`, "Microsoft Visual Studio",
			mkFile(`C:\Program Files\Microsoft Visual Studio`, "vc_tools.lib", 18*gb, ".lib"),
		),
		mkDir(`C:\Program Files`, "Adobe",
			mkFile(`C:\Program Files\Adobe`, "PremiereCore.dll", 11*gb, ".dll"),
		),
	)

	progFilesX86 := mkDir(`C:\`, "Program Files (x86)", steam)
	riot := mkDir(`C:\`, "Riot Games",
		mkFile(`C:\Riot Games`, "VALORANT_Live.pak", 44*gb, ".pak"),
	)

	root := mkDir("", rootPath, progFilesX86, users, riot, progData, progFiles)
	root.Path = rootPath
	root.Name = rootPath

	byPath := map[string]*model.FileNode{}
	var topFiles []model.LargeFileEntry
	catBytes := map[model.FileCategory]int64{}
	catCounts := map[model.FileCategory]int64{}

	var walk func(n *model.FileNode)
	walk = func(n *model.FileNode) {
		byPath[filepath.Clean(n.Path)] = n
		if !n.IsDir {
			topFiles = append(topFiles, model.LargeFileEntry{
				Name:     n.Name,
				Path:     n.Path,
				Dir:      n.ParentPath,
				Size:     n.Size,
				Ext:      n.Ext,
				Category: n.Category,
				ModTime:  n.ModTime,
			})
			catBytes[n.Category] += n.Size
			catCounts[n.Category]++
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)

	sort.Slice(topFiles, func(i, j int) bool { return topFiles[i].Size > topFiles[j].Size })
	cats := make([]model.CategoryStat, 0, len(catBytes))
	for c, b := range catBytes {
		cats = append(cats, model.CategoryStat{Category: c, Bytes: b, Count: catCounts[c]})
	}
	sort.Slice(cats, func(i, j int) bool { return cats[i].Bytes > cats[j].Bytes })

	return &scanner.ScanResult{
		Root:     root,
		ByPath:   byPath,
		TopFiles: topFiles,
		Summary: model.ScanSummary{
			RootPath:    rootPath,
			TotalBytes:  root.Size,
			FileCount:   root.FileCount,
			DirCount:    root.DirCount,
			ElapsedMs:   420,
			CompletedAt: time.Now(),
			Categories:  cats,
		},
	}
}
