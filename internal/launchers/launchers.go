package launchers

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"spacesweeper/internal/model"
	"spacesweeper/internal/scanner"
)

type pendingItem struct {
	item        model.LauncherItem
	measurePath string
}

// ScanAll discovers games, hidden download leftovers, caches, and space hogs
// across Steam, Epic Games, Xbox, EA, Ubisoft, GOG, Battle.net, Riot, Rockstar, Mods, and Windows caches.
func ScanAll(ctx context.Context, driveRoots []string) model.LauncherScanResult {
	var mu sync.Mutex
	seenPaths := make(map[string]bool)
	var pending []pendingItem

	addPending := func(item model.LauncherItem, measurePath string) {
		if measurePath == "" {
			measurePath = item.Path
		}
		key := normKey(measurePath)
		mu.Lock()
		defer mu.Unlock()
		if seenPaths[key] {
			return
		}
		seenPaths[key] = true
		if item.ID == "" {
			item.ID = fmt.Sprintf("%s:%d", item.Launcher, len(pending)+1)
		}
		pending = append(pending, pendingItem{item: item, measurePath: measurePath})
	}

	programData := os.Getenv("ProgramData")
	if programData == "" && runtime.GOOS == "windows" {
		programData = `C:\ProgramData`
	}
	localAppData := os.Getenv("LocalAppData")
	appData := os.Getenv("AppData")
	userProfile := os.Getenv("USERPROFILE")
	if userProfile == "" {
		userProfile, _ = os.UserHomeDir()
	}

	// 1. STEAM (Registry + VDF libraryfolders + common + downloading + workshop + shadercache + orphans)
	scanSteam(driveRoots, addPending)

	// 2. EPIC GAMES (LauncherInstalled.dat + Manifests/*.item + .egstore + VaultCache + orphans)
	scanEpic(driveRoots, programData, addPending)

	// 3. XBOX / MICROSOFT STORE GAMES
	scanXbox(driveRoots, addPending)

	// 4. EA APP / ORIGIN
	scanEA(driveRoots, programData, localAppData, addPending)

	// 5. UBISOFT CONNECT
	scanUbisoft(driveRoots, addPending)

	// 6. GOG GALAXY
	scanGOG(driveRoots, addPending)

	// 7. BATTLE.NET (BLIZZARD)
	scanBattleNet(driveRoots, programData, addPending)

	// 8. RIOT GAMES
	scanRiot(driveRoots, programData, addPending)

	// 9. ROCKSTAR GAMES
	scanRockstar(driveRoots, addPending)

	// 10. MOD MANAGERS & OTHER LAUNCHERS (Minecraft, CurseForge, Vortex, itch.io)
	scanModsAndOther(userProfile, appData, localAppData, addPending)

	// 11. HIDDEN CACHES, SHADERS, TEMP & WSL/DOCKER VIRTUAL DISKS
	scanHiddenCachesAndSpaceHogs(driveRoots, userProfile, localAppData, addPending)

	// Measure disk sizes concurrently
	sem := make(chan struct{}, 12)
	var wg sync.WaitGroup
	measured := make([]model.LauncherItem, len(pending))

	for i, p := range pending {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, pi pendingItem) {
			defer wg.Done()
			defer func() { <-sem }()
			item := pi.item
			subCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			sz, cnt := scanner.DirSize(subCtx, pi.measurePath)
			if sz > 0 {
				item.SizeBytes = sz
				item.FileCount = cnt
			}
			measured[idx] = item
		}(i, p)
	}
	wg.Wait()

	// Filter out tiny/empty folders (< 1 MB) except explicit games with manifest size
	items := make([]model.LauncherItem, 0, len(measured))
	launcherSums := make(map[string]int64)
	var totalBytes, cleanableBytes int64

	for _, it := range measured {
		if it.SizeBytes < 1024*1024 && it.Kind != "game" {
			continue
		}
		if it.SizeBytes <= 0 {
			continue
		}
		items = append(items, it)
		totalBytes += it.SizeBytes
		launcherSums[it.Launcher] += it.SizeBytes
		if it.SafeToClean {
			cleanableBytes += it.SizeBytes
		}
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].SizeBytes != items[j].SizeBytes {
			return items[i].SizeBytes > items[j].SizeBytes
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})

	return model.LauncherScanResult{
		ScannedAt:    time.Now(),
		TotalBytes:   totalBytes,
		Cleanable:    cleanableBytes,
		Items:        items,
		LauncherSums: launcherSums,
	}
}

func scanSteam(driveRoots []string, add func(model.LauncherItem, string)) {
	steamRoots := make(map[string]bool)
	var rootList []string
	addRoot := func(p string) {
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		k := normKey(clean)
		if steamRoots[k] {
			return
		}
		if dirExists(clean) {
			steamRoots[k] = true
			rootList = append(rootList, clean)
		}
	}

	for _, rp := range getRegistrySteamPaths() {
		addRoot(rp)
	}

	// Also check common Steam library locations on every drive
	commonSubpaths := []string{
		filepath.Join("Program Files (x86)", "Steam"),
		filepath.Join("Program Files", "Steam"),
		"Steam",
		"SteamLibrary",
		filepath.Join("Games", "Steam"),
		filepath.Join("Games", "SteamLibrary"),
		filepath.Join("Pelit", "SteamLibrary"),
	}
	for _, drv := range driveRoots {
		for _, sub := range commonSubpaths {
			addRoot(filepath.Join(drv, sub))
		}
	}

	// Parse libraryfolders.vdf from any discovered Steam root to discover all extra library drives
	for i := 0; i < len(rootList); i++ {
		vdfPath := filepath.Join(rootList[i], "steamapps", "libraryfolders.vdf")
		if data, err := os.ReadFile(vdfPath); err == nil {
			for _, lp := range ParseLibraryFoldersVDF(string(data)) {
				addRoot(lp)
			}
		}
	}

	// Track AppID -> Name across all libraries so downloading/workshop folders get real game names!
	appNames := make(map[string]string)

	for _, libRoot := range rootList {
		steamapps := filepath.Join(libRoot, "steamapps")
		if !dirExists(steamapps) {
			continue
		}

		entries, err := os.ReadDir(steamapps)
		if err != nil {
			continue
		}

		knownInstallDirs := make(map[string]bool)
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasPrefix(strings.ToLower(name), "appmanifest_") || !strings.HasSuffix(strings.ToLower(name), ".acf") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(steamapps, name))
			if err != nil {
				continue
			}
			m, ok := ParseAppManifestACF(string(data))
			if !ok {
				continue
			}
			if m.AppID != "" && m.Name != "" {
				appNames[m.AppID] = m.Name
			}
			if m.InstallDir != "" {
				knownInstallDirs[strings.ToLower(m.InstallDir)] = true
				gamePath := filepath.Join(steamapps, "common", m.InstallDir)
				if dirExists(gamePath) {
					displayName := m.Name
					if displayName == "" {
						displayName = m.InstallDir
					}
					add(model.LauncherItem{
						Launcher:    "Steam",
						Kind:        "game",
						KindLabel:   "Steam-peli",
						Name:        displayName,
						Path:        gamePath,
						SizeBytes:   m.SizeOnDisk,
						AppID:       m.AppID,
						Description: fmt.Sprintf("Kirjasto: %s (AppID %s)", libRoot, m.AppID),
						SafeToClean: false,
					}, gamePath)
				}
			}
		}

		// Detect orphaned game folders in steamapps/common not in any appmanifest_*.acf
		commonDir := filepath.Join(steamapps, "common")
		if cEntries, err := os.ReadDir(commonDir); err == nil {
			for _, ce := range cEntries {
				if !ce.IsDir() {
					continue
				}
				if knownInstallDirs[strings.ToLower(ce.Name())] {
					continue
				}
				orphanPath := filepath.Join(commonDir, ce.Name())
				add(model.LauncherItem{
					Launcher:    "Steam",
					Kind:        "orphan",
					KindLabel:   "Orpo Steam-kansio",
					Name:        ce.Name(),
					Path:        orphanPath,
					Description: "Ei näy Steamin asennuslistassa (mahdollinen vanha jäänne poistetusta pelistä)",
					SafeToClean: false,
				}, orphanPath)
			}
		}

		// Scan steamapps/downloading (notorious for leftover 30-100 GB partial downloads!)
		dlDir := filepath.Join(steamapps, "downloading")
		if dlEntries, err := os.ReadDir(dlDir); err == nil {
			for _, de := range dlEntries {
				if !de.IsDir() {
					continue
				}
				subPath := filepath.Join(dlDir, de.Name())
				label := "Steam latausjäänne (AppID " + de.Name() + ")"
				if gName, ok := appNames[de.Name()]; ok {
					label = gName + " — latauskansio (downloading)"
				}
				add(model.LauncherItem{
					Launcher:    "Steam",
					Kind:        "download",
					KindLabel:   "Latausjäänne (downloading)",
					Name:        label,
					Path:        subPath,
					AppID:       de.Name(),
					Description: "Keskeneräinen tai jumiin jäänyt Steam-lataus/päivitys",
					SafeToClean: true,
				}, subPath)
			}
		}

		// Scan steamapps/temp
		tempDir := filepath.Join(steamapps, "temp")
		if dirExists(tempDir) {
			add(model.LauncherItem{
				Launcher:    "Steam",
				Kind:        "download",
				KindLabel:   "Väliaikaiskansio (temp)",
				Name:        fmt.Sprintf("Steam temp (%s)", libRoot),
				Path:        tempDir,
				Description: "Steamin väliaikaiset lataustiedostot",
				SafeToClean: true,
			}, tempDir)
		}

		// Scan steamapps/workshop/content (Workshop mods can easily be 20-100 GB)
		wsDir := filepath.Join(steamapps, "workshop", "content")
		if wsEntries, err := os.ReadDir(wsDir); err == nil {
			for _, we := range wsEntries {
				if !we.IsDir() {
					continue
				}
				subPath := filepath.Join(wsDir, we.Name())
				label := "Workshop-modit (AppID " + we.Name() + ")"
				if gName, ok := appNames[we.Name()]; ok {
					label = gName + " — Workshop-modit"
				}
				add(model.LauncherItem{
					Launcher:    "Steam",
					Kind:        "workshop",
					KindLabel:   "Workshop-modit",
					Name:        label,
					Path:        subPath,
					AppID:       we.Name(),
					Description: "Steam Workshop -lisäosat ja modit (jäävät usein levylle pelin poiston jälkeenkin)",
					SafeToClean: false,
				}, subPath)
			}
		}

		// Scan steamapps/shadercache
		scDir := filepath.Join(steamapps, "shadercache")
		if dirExists(scDir) {
			add(model.LauncherItem{
				Launcher:    "Steam",
				Kind:        "shadercache",
				KindLabel:   "Shader-välimuisti",
				Name:        fmt.Sprintf("Steam Shader Cache (%s)", libRoot),
				Path:        scDir,
				Description: "Esikäännetyt grafiikkavarjostimet — Steam luo tarvittaessa uudelleen",
				SafeToClean: true,
			}, scDir)
		}
	}
}

type epicLauncherInstalled struct {
	InstallationList []struct {
		InstallLocation string `json:"InstallLocation"`
		AppName         string `json:"AppName"`
		AppVersion      string `json:"AppVersion"`
	} `json:"InstallationList"`
}

type epicManifestItem struct {
	DisplayName     string `json:"DisplayName"`
	InstallLocation string `json:"InstallLocation"`
	InstallSize     int64  `json:"InstallSize"`
	AppName         string `json:"AppName"`
}

func scanEpic(driveRoots []string, programData string, add func(model.LauncherItem, string)) {
	knownDirs := make(map[string]bool)

	// 1. Parse Epic Manifests/*.item (has exact human-readable DisplayName)
	if programData != "" {
		manifestDir := filepath.Join(programData, "Epic", "EpicGamesLauncher", "Data", "Manifests")
		if entries, err := os.ReadDir(manifestDir); err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".item") {
					continue
				}
				data, err := os.ReadFile(filepath.Join(manifestDir, e.Name()))
				if err != nil {
					continue
				}
				var item epicManifestItem
				if err := json.Unmarshal(data, &item); err != nil || item.InstallLocation == "" {
					continue
				}
				clean := filepath.Clean(item.InstallLocation)
				if !dirExists(clean) {
					continue
				}
				knownDirs[normKey(clean)] = true
				name := item.DisplayName
				if name == "" {
					name = filepath.Base(clean)
				}
				add(model.LauncherItem{
					Launcher:    "Epic Games",
					Kind:        "game",
					KindLabel:   "Epic Games -peli",
					Name:        name,
					Path:        clean,
					SizeBytes:   item.InstallSize,
					AppID:       item.AppName,
					Description: "Epic Games Launcherin asentama peli",
					SafeToClean: false,
				}, clean)

				// Check for hidden .egstore/Pending or .egstore/bps staging leftovers!
				checkEpicEgstore(name, clean, add)
			}
		}

		// 2. Parse LauncherInstalled.dat as backup
		datPath := filepath.Join(programData, "Epic", "UnrealEngineLauncher", "LauncherInstalled.dat")
		if data, err := os.ReadFile(datPath); err == nil {
			var installed epicLauncherInstalled
			if err := json.Unmarshal(data, &installed); err == nil {
				for _, entry := range installed.InstallationList {
					if entry.InstallLocation == "" {
						continue
					}
					clean := filepath.Clean(entry.InstallLocation)
					if knownDirs[normKey(clean)] || !dirExists(clean) {
						continue
					}
					knownDirs[normKey(clean)] = true
					name := filepath.Base(clean)
					add(model.LauncherItem{
						Launcher:    "Epic Games",
						Kind:        "game",
						KindLabel:   "Epic Games -peli",
						Name:        name,
						Path:        clean,
						AppID:       entry.AppName,
						Description: "Epic Games LauncherInstalled.dat",
						SafeToClean: false,
					}, clean)
					checkEpicEgstore(name, clean, add)
				}
			}
		}

		// 3. Epic / Unreal Engine VaultCache (often tens of GB!)
		vaultCache := filepath.Join(programData, "Epic", "EpicGamesLauncher", "VaultCache")
		if dirExists(vaultCache) {
			add(model.LauncherItem{
				Launcher:    "Epic Games",
				Kind:        "cache",
				KindLabel:   "VaultCache-välimuisti",
				Name:        "Epic / Unreal VaultCache",
				Path:        vaultCache,
				Description: "Unreal Engine / Epic -pakettien ladattu välimuisti",
				SafeToClean: true,
			}, vaultCache)
		}
	}

	// 4. Scan all drives for orphaned Epic Games folders
	epicSubpaths := []string{
		filepath.Join("Program Files", "Epic Games"),
		filepath.Join("Program Files (x86)", "Epic Games"),
		"Epic Games",
		filepath.Join("Games", "Epic Games"),
		filepath.Join("Pelit", "Epic Games"),
	}
	for _, drv := range driveRoots {
		for _, sub := range epicSubpaths {
			base := filepath.Join(drv, sub)
			entries, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() || strings.EqualFold(e.Name(), "Launcher") || strings.EqualFold(e.Name(), "DirectXRedist") {
					continue
				}
				full := filepath.Join(base, e.Name())
				if knownDirs[normKey(full)] {
					continue
				}
				add(model.LauncherItem{
					Launcher:    "Epic Games",
					Kind:        "orphan",
					KindLabel:   "Orpo Epic-kansio",
					Name:        e.Name(),
					Path:        full,
					Description: "Löytyi Epic Games -kansiosta ilman manifestia (jäänne tai siirretty asennus)",
					SafeToClean: false,
				}, full)
				checkEpicEgstore(e.Name(), full, add)
			}
		}
	}
}

func checkEpicEgstore(gameName, gameDir string, add func(model.LauncherItem, string)) {
	for _, sub := range []string{filepath.Join(".egstore", "Pending"), filepath.Join(".egstore", "bps")} {
		p := filepath.Join(gameDir, sub)
		if dirExists(p) {
			add(model.LauncherItem{
				Launcher:    "Epic Games",
				Kind:        "download",
				KindLabel:   "Piilotettu latausjäänne (.egstore)",
				Name:        fmt.Sprintf("%s — %s", gameName, sub),
				Path:        p,
				Description: "Epic Gamesin piilotettu päivitys-/latauskansio pelin sisällä",
				SafeToClean: true,
			}, p)
		}
	}
}

func scanXbox(driveRoots []string, add func(model.LauncherItem, string)) {
	for _, drv := range driveRoots {
		for _, sub := range []string{"XboxGames", filepath.Join("Program Files", "ModifiableWindowsApps")} {
			base := filepath.Join(drv, sub)
			entries, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				full := filepath.Join(base, e.Name())
				add(model.LauncherItem{
					Launcher:    "Xbox / MS Store",
					Kind:        "game",
					KindLabel:   "Xbox / Store -peli",
					Name:        e.Name(),
					Path:        full,
					Description: "Xbox App / Microsoft Store -asennus (" + sub + ")",
					SafeToClean: false,
				}, full)
			}
		}
	}
}

func scanEA(driveRoots []string, programData, localAppData string, add func(model.LauncherItem, string)) {
	eaSubpaths := []string{
		filepath.Join("Program Files", "EA Games"),
		filepath.Join("Program Files (x86)", "Origin Games"),
		"EA Games",
		"Origin Games",
		filepath.Join("Games", "EA Games"),
		filepath.Join("Games", "Origin Games"),
	}
	for _, drv := range driveRoots {
		for _, sub := range eaSubpaths {
			base := filepath.Join(drv, sub)
			entries, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				full := filepath.Join(base, e.Name())
				add(model.LauncherItem{
					Launcher:    "EA / Origin",
					Kind:        "game",
					KindLabel:   "EA / Origin -peli",
					Name:        e.Name(),
					Path:        full,
					Description: "EA App / Origin -peliasennus",
					SafeToClean: false,
				}, full)
			}
		}
	}

	if programData != "" {
		eaCache := filepath.Join(programData, "EA Desktop", "InstallData")
		if dirExists(eaCache) {
			add(model.LauncherItem{
				Launcher:    "EA / Origin",
				Kind:        "cache",
				KindLabel:   "EA-asennusvälimuisti",
				Name:        "EA Desktop InstallData",
				Path:        eaCache,
				Description: "EA Appin väliaikaiset asennustiedot",
				SafeToClean: true,
			}, eaCache)
		}
	}
	if localAppData != "" {
		originCache := filepath.Join(localAppData, "Origin", "Origin")
		if dirExists(originCache) {
			add(model.LauncherItem{
				Launcher:    "EA / Origin",
				Kind:        "cache",
				KindLabel:   "Origin-välimuisti",
				Name:        "Origin Cache",
				Path:        originCache,
				Description: "Vanhan Origin-launcherin välimuisti",
				SafeToClean: true,
			}, originCache)
		}
	}
}

func scanUbisoft(driveRoots []string, add func(model.LauncherItem, string)) {
	for _, rg := range getRegistryUbisoftGames() {
		if dirExists(rg.Path) {
			add(model.LauncherItem{
				Launcher:    "Ubisoft Connect",
				Kind:        "game",
				KindLabel:   "Ubisoft-peli",
				Name:        rg.Name,
				Path:        rg.Path,
				AppID:       rg.ID,
				Description: "Ubisoft Connect -peliasennus (rekisteri)",
				SafeToClean: false,
			}, rg.Path)
		}
	}

	ubiSubpaths := []string{
		filepath.Join("Program Files (x86)", "Ubisoft", "Ubisoft Game Launcher", "games"),
		filepath.Join("Program Files", "Ubisoft", "Ubisoft Game Launcher", "games"),
		filepath.Join("Ubisoft", "Ubisoft Game Launcher", "games"),
		filepath.Join("Games", "Ubisoft"),
	}
	for _, drv := range driveRoots {
		for _, sub := range ubiSubpaths {
			base := filepath.Join(drv, sub)
			entries, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				full := filepath.Join(base, e.Name())
				add(model.LauncherItem{
					Launcher:    "Ubisoft Connect",
					Kind:        "game",
					KindLabel:   "Ubisoft-peli",
					Name:        e.Name(),
					Path:        full,
					Description: "Ubisoft Game Launcher -kansio",
					SafeToClean: false,
				}, full)
			}
		}
		// Ubisoft download cache
		cachePath := filepath.Join(drv, "Program Files (x86)", "Ubisoft", "Ubisoft Game Launcher", "cache")
		if dirExists(cachePath) {
			add(model.LauncherItem{
				Launcher:    "Ubisoft Connect",
				Kind:        "cache",
				KindLabel:   "Ubisoft-välimuisti",
				Name:        "Ubisoft Launcher Cache",
				Path:        cachePath,
				Description: "Ubisoft Connectin lataus- ja kuvavälimuisti",
				SafeToClean: true,
			}, cachePath)
		}
	}
}

func scanGOG(driveRoots []string, add func(model.LauncherItem, string)) {
	for _, rg := range getRegistryGOGGames() {
		if dirExists(rg.Path) {
			add(model.LauncherItem{
				Launcher:    "GOG Galaxy",
				Kind:        "game",
				KindLabel:   "GOG-peli",
				Name:        rg.Name,
				Path:        rg.Path,
				AppID:       rg.ID,
				Description: "GOG Galaxy -peliasennus",
				SafeToClean: false,
			}, rg.Path)
		}
	}

	gogSubpaths := []string{
		filepath.Join("Program Files (x86)", "GOG Galaxy", "Games"),
		filepath.Join("GOG Games"),
		filepath.Join("Games", "GOG Galaxy", "Games"),
		filepath.Join("Games", "GOG Games"),
	}
	for _, drv := range driveRoots {
		for _, sub := range gogSubpaths {
			base := filepath.Join(drv, sub)
			entries, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				full := filepath.Join(base, e.Name())
				if strings.EqualFold(e.Name(), "!Downloads") {
					add(model.LauncherItem{
						Launcher:    "GOG Galaxy",
						Kind:        "download",
						KindLabel:   "Latausjäänne (!Downloads)",
						Name:        "GOG !Downloads",
						Path:        full,
						Description: "GOG Galaxyn latausvälimuisti",
						SafeToClean: true,
					}, full)
					continue
				}
				add(model.LauncherItem{
					Launcher:    "GOG Galaxy",
					Kind:        "game",
					KindLabel:   "GOG-peli",
					Name:        e.Name(),
					Path:        full,
					Description: "GOG-pelikansio",
					SafeToClean: false,
				}, full)
			}
		}
	}
}

func scanBattleNet(driveRoots []string, programData string, add func(model.LauncherItem, string)) {
	blizzTitles := []string{
		"World of Warcraft",
		"Call of Duty",
		"Call of Duty Modern Warfare",
		"Call of Duty Black Ops Cold War",
		"Diablo IV",
		"Diablo III",
		"Diablo II Resurrected",
		"Overwatch",
		"Hearthstone",
		"StarCraft II",
		"Heroes of the Storm",
		"Warcraft III",
	}

	for _, drv := range driveRoots {
		// Check Battle.net / Blizzard parent folders
		for _, parent := range []string{"Battle.net", "Blizzard", filepath.Join("Games", "Battle.net"), filepath.Join("Program Files (x86)", "Battle.net")} {
			base := filepath.Join(drv, parent)
			if entries, err := os.ReadDir(base); err == nil {
				for _, e := range entries {
					if !e.IsDir() || strings.HasPrefix(e.Name(), "Battle.net.") {
						continue
					}
					full := filepath.Join(base, e.Name())
					add(model.LauncherItem{
						Launcher:    "Battle.net",
						Kind:        "game",
						KindLabel:   "Battle.net -peli",
						Name:        e.Name(),
						Path:        full,
						Description: "Blizzard / Battle.net -asennus",
						SafeToClean: false,
					}, full)
				}
			}
		}

		// Battle.net often installs games directly into C:\Program Files (x86)\<Game> or D:\<Game>
		for _, rootSub := range []string{"", "Program Files (x86)", "Program Files", "Games"} {
			for _, title := range blizzTitles {
				p := filepath.Join(drv, rootSub, title)
				if dirExists(p) {
					add(model.LauncherItem{
						Launcher:    "Battle.net",
						Kind:        "game",
						KindLabel:   "Battle.net -peli",
						Name:        title,
						Path:        p,
						Description: "Blizzard / Battle.net -pelikansio",
						SafeToClean: false,
					}, p)
				}
			}
		}
	}

	if programData != "" {
		bnetData := filepath.Join(programData, "Battle.net", "Agent", "data")
		if dirExists(bnetData) {
			add(model.LauncherItem{
				Launcher:    "Battle.net",
				Kind:        "cache",
				KindLabel:   "Battle.net -välimuisti",
				Name:        "Battle.net Agent Data",
				Path:        bnetData,
				Description: "Battle.netin taustaprosessin välimuisti",
				SafeToClean: true,
			}, bnetData)
		}
	}
}

func scanRiot(driveRoots []string, programData string, add func(model.LauncherItem, string)) {
	for _, drv := range driveRoots {
		for _, sub := range []string{"Riot Games", filepath.Join("Games", "Riot Games")} {
			base := filepath.Join(drv, sub)
			entries, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				full := filepath.Join(base, e.Name())
				add(model.LauncherItem{
					Launcher:    "Riot Games",
					Kind:        "game",
					KindLabel:   "Riot Games -peli",
					Name:        e.Name(),
					Path:        full,
					Description: "Riot Games -asennus (Valorant, League of Legends jne.)",
					SafeToClean: false,
				}, full)
			}
		}
	}
	_ = programData
}

func scanRockstar(driveRoots []string, add func(model.LauncherItem, string)) {
	for _, rg := range getRegistryRockstarGames() {
		if dirExists(rg.Path) {
			add(model.LauncherItem{
				Launcher:    "Rockstar Games",
				Kind:        "game",
				KindLabel:   "Rockstar-peli",
				Name:        rg.Name,
				Path:        rg.Path,
				Description: "Rockstar Games Launcher -asennus",
				SafeToClean: false,
			}, rg.Path)
		}
	}

	for _, drv := range driveRoots {
		for _, sub := range []string{filepath.Join("Program Files", "Rockstar Games"), "Rockstar Games", filepath.Join("Games", "Rockstar Games")} {
			base := filepath.Join(drv, sub)
			entries, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() || strings.EqualFold(e.Name(), "Launcher") || strings.EqualFold(e.Name(), "Social Club") {
					continue
				}
				full := filepath.Join(base, e.Name())
				add(model.LauncherItem{
					Launcher:    "Rockstar Games",
					Kind:        "game",
					KindLabel:   "Rockstar-peli",
					Name:        e.Name(),
					Path:        full,
					Description: "Rockstar Games -pelikansio",
					SafeToClean: false,
				}, full)
			}
		}
	}
}

func scanModsAndOther(userProfile, appData, localAppData string, add func(model.LauncherItem, string)) {
	candidates := []struct {
		name string
		path string
		desc string
	}{
		{"Minecraft (.minecraft)", filepath.Join(appData, ".minecraft"), "Minecraft-asennukset, maailmat ja modit"},
		{"CurseForge Modpacks", filepath.Join(userProfile, "curseforge", "minecraft", "Instances"), "CurseForge-modipaketit (voivat viedä kymmeniä gigatavuja)"},
		{"Vortex Mod Manager", filepath.Join(appData, "Vortex"), "Nexus Mods / Vortex -lataukset ja modit"},
		{"itch.io Apps", filepath.Join(appData, "itch", "apps"), "itch.io-launcherin asentamat pelit"},
		{"Mod Organizer 2", filepath.Join(localAppData, "ModOrganizer"), "Mod Organizer -instanssit ja modit"},
	}

	for _, c := range candidates {
		if c.path == "" || !dirExists(c.path) {
			continue
		}
		add(model.LauncherItem{
			Launcher:    "Modit & Muut",
			Kind:        "workshop",
			KindLabel:   "Modit / Launcher",
			Name:        c.name,
			Path:        c.path,
			Description: c.desc,
			SafeToClean: false,
		}, c.path)
	}
}

func scanHiddenCachesAndSpaceHogs(driveRoots []string, userProfile, localAppData string, add func(model.LauncherItem, string)) {
	type cacheTarget struct {
		name        string
		path        string
		kind        string
		kindLabel   string
		desc        string
		safeToClean bool
	}

	var targets []cacheTarget
	if localAppData != "" {
		targets = append(targets,
			cacheTarget{"Käyttäjän Temp-kansio", filepath.Join(localAppData, "Temp"), "cache", "Väliaikaistiedostot", "Ohjelmien jättämät väliaikaistiedostot", true},
			cacheTarget{"NVIDIA DXCache", filepath.Join(localAppData, "NVIDIA", "DXCache"), "shadercache", "Shader-välimuisti", "NVIDIA DirectX -varjostinvälimuisti (luodaan uudelleen)", true},
			cacheTarget{"NVIDIA GLCache", filepath.Join(localAppData, "NVIDIA", "GLCache"), "shadercache", "Shader-välimuisti", "NVIDIA OpenGL -varjostinvälimuisti", true},
			cacheTarget{"AMD DxCache", filepath.Join(localAppData, "AMD", "DxCache"), "shadercache", "Shader-välimuisti", "AMD DirectX -varjostinvälimuisti", true},
			cacheTarget{"DirectX Shader Cache", filepath.Join(localAppData, "D3DSCache"), "shadercache", "Shader-välimuisti", "Windowsin Direct3D-varjostinvälimuisti", true},
			cacheTarget{"Windows CrashDumps", filepath.Join(localAppData, "CrashDumps"), "junk", "Kaatumisvedokset", "Sovellusten kaatumislokit (.dmp) — turvallinen poistaa", true},
			cacheTarget{"Docker Desktop WSL-levy", filepath.Join(localAppData, "Docker", "wsl"), "vm_disk", "Virtuaalilevy (VHDX)", "Dockerin virtuaalilevy — voi kasvaa kymmeniin gigatavuihin", false},
		)

		// Find WSL2 ext4.vhdx virtual disks hidden inside LocalAppData\Packages\*\LocalState
		pkgsDir := filepath.Join(localAppData, "Packages")
		if entries, err := os.ReadDir(pkgsDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				vhdx := filepath.Join(pkgsDir, e.Name(), "LocalState", "ext4.vhdx")
				if _, err := os.Stat(vhdx); err == nil {
					add(model.LauncherItem{
						Launcher:    "Välimuistit & Piilotetut",
						Kind:        "vm_disk",
						KindLabel:   "WSL2-virtuaalilevy",
						Name:        "WSL2 Levy (" + e.Name() + ")",
						Path:        vhdx,
						Description: "Piilotettu WSL2 Linux -virtuaalilevy — tiivistettävissä tai poistettavissa jos WSL ei ole käytössä",
						SafeToClean: false,
					}, vhdx)
				}
			}
		}
	}

	if userProfile != "" {
		dl := filepath.Join(userProfile, "Downloads")
		if dirExists(dl) {
			targets = append(targets, cacheTarget{
				"Ladatut tiedostot (Downloads)",
				dl,
				"junk",
				"Latauskansio",
				"Vanhat asennustiedostot, ZIP-paketit ja videot kertyvät usein tänne",
				false,
			})
		}
	}

	if runtime.GOOS == "windows" {
		winDir := os.Getenv("SystemRoot")
		if winDir == "" {
			winDir = `C:\Windows`
		}
		targets = append(targets,
			cacheTarget{"Windows Temp", filepath.Join(winDir, "Temp"), "cache", "Väliaikaistiedostot", "Windowsin väliaikaistiedostot", true},
			cacheTarget{"Windows Update -latausvälimuisti", filepath.Join(winDir, "SoftwareDistribution", "Download"), "cache", "Päivitysvälimuisti", "Vanhojen Windows-päivitysten asennuspaketit", true},
		)
	}

	for _, t := range targets {
		if t.path == "" || !dirExists(t.path) {
			continue
		}
		add(model.LauncherItem{
			Launcher:    "Välimuistit & Piilotetut",
			Kind:        t.kind,
			KindLabel:   t.kindLabel,
			Name:        t.name,
			Path:        t.path,
			Description: t.desc,
			SafeToClean: t.safeToClean,
		}, t.path)
	}
	_ = driveRoots
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func normKey(p string) string {
	clean := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}
