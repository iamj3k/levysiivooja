package scanner

import (
	"container/heap"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"spacesweeper/internal/model"
)

const maxTopFiles = 500

// CategorizeExt maps a lowercase file extension (including dot) to a FileCategory.
func CategorizeExt(ext string) model.FileCategory {
	switch strings.ToLower(ext) {
	case ".pak", ".vpk", ".bsa", ".ba2", ".forge", ".rpf", ".cas", ".sb", ".toc",
		".uasset", ".umap", ".utoc", ".ucas", ".upk", ".gcf", ".ncf", ".wad",
		".mpq", ".pck", ".assets", ".resource", ".resS", ".bundle", ".obb",
		".nsp", ".xci", ".cia", ".rom", ".gba", ".nds", ".n64", ".z64":
		return model.CatGame
	case ".mp4", ".mkv", ".avi", ".mov", ".wmv", ".flv", ".webm", ".m4v", ".mpg", ".mpeg", ".m2ts":
		return model.CatVideo
	case ".zip", ".rar", ".7z", ".tar", ".gz", ".bz2", ".xz", ".zst", ".cab", ".lz4":
		return model.CatArchive
	case ".iso", ".img", ".vhd", ".vhdx", ".vmdk", ".vdi", ".qcow2", ".dmg", ".wim", ".esd":
		return model.CatDiskImage
	case ".exe", ".msi", ".msix", ".appx", ".dll", ".sys", ".ocx", ".drv", ".so", ".dylib", ".bin", ".pdb", ".lib":
		return model.CatBinary
	case ".mp3", ".wav", ".flac", ".ogg", ".aac", ".m4a", ".wma", ".opus", ".aiff", ".bank", ".wem":
		return model.CatAudio
	case ".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp", ".tiff", ".tif", ".psd", ".svg", ".ico", ".dds", ".tga", ".raw", ".cr2", ".nef", ".heic":
		return model.CatImage
	case ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".odt", ".ods", ".txt", ".rtf", ".csv", ".md", ".epub":
		return model.CatDocument
	case ".go", ".js", ".ts", ".jsx", ".tsx", ".py", ".cs", ".cpp", ".c", ".h", ".hpp", ".rs", ".java", ".kt", ".html", ".css", ".scss", ".json", ".xml", ".yaml", ".yml", ".toml", ".sql", ".sh", ".ps1", ".bat":
		return model.CatCode
	case ".tmp", ".temp", ".log", ".dmp", ".bak", ".old", ".cache", ".chk", ".etl", ".part", ".crdownload", ".download":
		return model.CatCache
	default:
		return model.CatOther
	}
}

// ScanResult holds the full in-memory result of a completed disk scan.
type ScanResult struct {
	mu          sync.RWMutex
	Root        *model.FileNode
	ByPath      map[string]*model.FileNode
	TopFiles    []model.LargeFileEntry
	Summary     model.ScanSummary
}

// RemovePath updates the in-memory tree after a file or folder is deleted so the UI updates immediately.
func (r *ScanResult) RemovePath(targetPath string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	key := normalizePathKey(targetPath)
	node, ok := r.ByPath[key]
	if !ok || node == nil || node == r.Root {
		return false
	}

	removedSize := node.Size
	removedFiles := node.FileCount
	removedDirs := node.DirCount
	if !node.IsDir {
		removedFiles = 1
	} else {
		removedDirs++
	}

	// Unlink from parent
	parentKey := normalizePathKey(node.ParentPath)
	if parent, pOk := r.ByPath[parentKey]; pOk && parent != nil {
		filtered := parent.Children[:0]
		for _, ch := range parent.Children {
			if ch != node {
				filtered = append(filtered, ch)
			}
		}
		parent.Children = filtered
		parent.HasChildren = len(parent.Children) > 0
	}

	// Subtract sizes up the ancestor chain
	currKey := parentKey
	for currKey != "" {
		anc, aOk := r.ByPath[currKey]
		if !aOk || anc == nil {
			break
		}
		anc.Size -= removedSize
		if anc.Size < 0 {
			anc.Size = 0
		}
		anc.FileCount -= removedFiles
		if anc.FileCount < 0 {
			anc.FileCount = 0
		}
		anc.DirCount -= removedDirs
		if anc.DirCount < 0 {
			anc.DirCount = 0
		}
		sort.Slice(anc.Children, func(i, j int) bool {
			return anc.Children[i].Size > anc.Children[j].Size
		})
		if anc.ParentPath == "" || anc == r.Root {
			break
		}
		currKey = normalizePathKey(anc.ParentPath)
	}

	// Remove subtree from ByPath
	var purge func(n *model.FileNode)
	purge = func(n *model.FileNode) {
		delete(r.ByPath, normalizePathKey(n.Path))
		for _, ch := range n.Children {
			purge(ch)
		}
	}
	purge(node)

	// Filter TopFiles
	prefix := key
	if !strings.HasSuffix(prefix, string(filepath.Separator)) && !strings.HasSuffix(prefix, "/") && !strings.HasSuffix(prefix, `\`) {
		prefix += string(filepath.Separator)
	}
	newTop := make([]model.LargeFileEntry, 0, len(r.TopFiles))
	for _, f := range r.TopFiles {
		fk := normalizePathKey(f.Path)
		if fk == key || strings.HasPrefix(fk, prefix) {
			continue
		}
		newTop = append(newTop, f)
	}
	r.TopFiles = newTop
	r.Summary.TotalBytes = r.Root.Size
	r.Summary.FileCount = r.Root.FileCount
	r.Summary.DirCount = r.Root.DirCount

	return true
}

// GetChildren returns direct children of the given directory path (sorted by size).
func (r *ScanResult) GetChildren(dirPath string, limit int) (*model.FileNode, []*model.FileNode) {
	if r == nil {
		return nil, nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	var node *model.FileNode
	if dirPath == "" {
		node = r.Root
	} else {
		node = r.ByPath[normalizePathKey(dirPath)]
	}
	if node == nil {
		return nil, nil
	}
	if limit <= 0 || limit > len(node.Children) {
		limit = len(node.Children)
	}
	out := make([]*model.FileNode, 0, limit)
	for i := 0; i < limit; i++ {
		ch := node.Children[i]
		out = append(out, &model.FileNode{
			Name:        ch.Name,
			Path:        ch.Path,
			Size:        ch.Size,
			IsDir:       ch.IsDir,
			FileCount:   ch.FileCount,
			DirCount:    ch.DirCount,
			Category:    ch.Category,
			Ext:         ch.Ext,
			ModTime:     ch.ModTime,
			HasChildren: len(ch.Children) > 0,
			ParentPath:  ch.ParentPath,
		})
	}
	header := &model.FileNode{
		Name:        node.Name,
		Path:        node.Path,
		Size:        node.Size,
		IsDir:       node.IsDir,
		FileCount:   node.FileCount,
		DirCount:    node.DirCount,
		Category:    node.Category,
		HasChildren: len(node.Children) > 0,
		ParentPath:  node.ParentPath,
	}
	return header, out
}

// GetTreemap returns a pruned subtree suitable for crisp interactive canvas treemap rendering.
func (r *ScanResult) GetTreemap(dirPath string, maxDepth int, maxNodesPerLevel int) *model.FileNode {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	if maxDepth <= 0 {
		maxDepth = 3
	}
	if maxNodesPerLevel <= 0 {
		maxNodesPerLevel = 45
	}

	var start *model.FileNode
	if dirPath == "" {
		start = r.Root
	} else {
		start = r.ByPath[normalizePathKey(dirPath)]
	}
	if start == nil {
		return nil
	}

	totalSize := start.Size
	if totalSize <= 0 {
		totalSize = 1
	}

	var build func(n *model.FileNode, depth int) *model.FileNode
	build = func(n *model.FileNode, depth int) *model.FileNode {
		cp := &model.FileNode{
			Name:        n.Name,
			Path:        n.Path,
			Size:        n.Size,
			IsDir:       n.IsDir,
			FileCount:   n.FileCount,
			DirCount:    n.DirCount,
			Category:    n.Category,
			Ext:         n.Ext,
			HasChildren: len(n.Children) > 0,
			ParentPath:  n.ParentPath,
		}
		if !n.IsDir || depth >= maxDepth || len(n.Children) == 0 {
			return cp
		}

		// Minimum visible size threshold (0.08% of current root) to keep treemap readable and fast
		minVisible := totalSize / 1250
		if minVisible < 1 {
			minVisible = 1
		}

		var otherSize int64
		var otherFiles int64
		var otherDirs int64
		kept := 0
		for _, ch := range n.Children {
			if ch.Size <= 0 {
				continue
			}
			if kept < maxNodesPerLevel && (kept < 8 || ch.Size >= minVisible) {
				cp.Children = append(cp.Children, build(ch, depth+1))
				kept++
			} else {
				otherSize += ch.Size
				if ch.IsDir {
					otherDirs += ch.DirCount + 1
					otherFiles += ch.FileCount
				} else {
					otherFiles++
				}
			}
		}
		if otherSize > 0 {
			cp.Children = append(cp.Children, &model.FileNode{
				Name:       "Muut pienet kohteet",
				Path:       n.Path,
				Size:       otherSize,
				IsDir:      false,
				FileCount:  otherFiles,
				DirCount:   otherDirs,
				Category:   model.CatOther,
				ParentPath: n.Path,
			})
		}
		return cp
	}

	return build(start, 0)
}

// GetTopFiles returns the top largest files optionally filtered by category or search text.
func (r *ScanResult) GetTopFiles(category string, query string, limit int) []model.LargeFileEntry {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	if limit <= 0 || limit > maxTopFiles {
		limit = 200
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]model.LargeFileEntry, 0, limit)
	for _, f := range r.TopFiles {
		if category != "" && category != "all" && string(f.Category) != category {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(f.Name), q) && !strings.Contains(strings.ToLower(f.Path), q) {
			continue
		}
		out = append(out, f)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// GetSummary returns a snapshot of the scan summary.
func (r *ScanResult) GetSummary() model.ScanSummary {
	if r == nil {
		return model.ScanSummary{}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.Summary
}

// minHeap keeps the largest N files in O(log N) per file without sorting millions of entries.
type fileMinHeap []model.LargeFileEntry

func (h fileMinHeap) Len() int           { return len(h) }
func (h fileMinHeap) Less(i, j int) bool { return h[i].Size < h[j].Size }
func (h fileMinHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *fileMinHeap) Push(x any)        { *h = append(*h, x.(model.LargeFileEntry)) }
func (h *fileMinHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

type scanCounters struct {
	filesScanned  atomic.Int64
	dirsScanned   atomic.Int64
	bytesScanned  atomic.Int64
	errorsSkipped atomic.Int64
	currentPath   atomic.Value

	mu       sync.Mutex
	topHeap  fileMinHeap
	catBytes map[model.FileCategory]int64
	catCount map[model.FileCategory]int64
}

func (c *scanCounters) recordFile(entry model.LargeFileEntry) {
	c.filesScanned.Add(1)
	c.bytesScanned.Add(entry.Size)

	c.mu.Lock()
	c.catBytes[entry.Category] += entry.Size
	c.catCount[entry.Category]++
	if len(c.topHeap) < maxTopFiles {
		heap.Push(&c.topHeap, entry)
	} else if entry.Size > c.topHeap[0].Size {
		c.topHeap[0] = entry
		heap.Fix(&c.topHeap, 0)
	}
	c.mu.Unlock()
}

// Scan walks rootPath concurrently, building the full size tree, top files, and category stats.
func Scan(ctx context.Context, rootPath string, onProgress func(model.ScanProgress)) (*ScanResult, error) {
	startTime := time.Now()
	cleanRoot := filepath.Clean(rootPath)
	// Preserve Windows drive root trailing backslash (e.g. "C:\")
	if len(cleanRoot) == 2 && cleanRoot[1] == ':' {
		cleanRoot += `\`
	}

	info, err := os.Stat(cleanRoot)
	if err != nil {
		return nil, err
	}

	counters := &scanCounters{
		catBytes: make(map[model.FileCategory]int64),
		catCount: make(map[model.FileCategory]int64),
	}
	counters.currentPath.Store(cleanRoot)
	heap.Init(&counters.topHeap)

	// Periodic progress reporter
	progressDone := make(chan struct{})
	if onProgress != nil {
		go func() {
			ticker := time.NewTicker(150 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-progressDone:
					return
				case <-ticker.C:
					cur, _ := counters.currentPath.Load().(string)
					onProgress(model.ScanProgress{
						Scanning:      true,
						RootPath:      cleanRoot,
						CurrentPath:   cur,
						FilesScanned:  counters.filesScanned.Load(),
						DirsScanned:   counters.dirsScanned.Load(),
						BytesScanned:  counters.bytesScanned.Load(),
						ErrorsSkipped: counters.errorsSkipped.Load(),
						ElapsedMs:     time.Since(startTime).Milliseconds(),
					})
				}
			}
		}()
	}

	workers := runtime.NumCPU() * 4
	if workers < 8 {
		workers = 8
	}
	if workers > 32 {
		workers = 32
	}
	sem := make(chan struct{}, workers)

	var scanDir func(dirPath string, name string, parentPath string, depth int) *model.FileNode
	scanDir = func(dirPath string, name string, parentPath string, depth int) *model.FileNode {
		if ctx.Err() != nil {
			return &model.FileNode{
				Name:       name,
				Path:       dirPath,
				IsDir:      true,
				Category:   model.CatDir,
				ParentPath: parentPath,
			}
		}

		counters.dirsScanned.Add(1)
		if depth <= 3 {
			counters.currentPath.Store(dirPath)
		}

		entries, err := os.ReadDir(dirPath)
		if err != nil {
			counters.errorsSkipped.Add(1)
			return &model.FileNode{
				Name:       name,
				Path:       dirPath,
				IsDir:      true,
				Category:   model.CatDir,
				ParentPath: parentPath,
			}
		}

		node := &model.FileNode{
			Name:       name,
			Path:       dirPath,
			IsDir:      true,
			Category:   model.CatDir,
			ParentPath: parentPath,
		}

		var subDirs []os.DirEntry
		for _, entry := range entries {
			if ctx.Err() != nil {
				break
			}
			// Never follow symlinks or Windows junctions/reparse points to prevent loops & double counting
			mode := entry.Type()
			if mode&os.ModeSymlink != 0 || mode&os.ModeIrregular != 0 {
				continue
			}

			fullPath := filepath.Join(dirPath, entry.Name())
			if entry.IsDir() {
				// Double-check Lstat for Windows directory junctions (ModeSymlink on reparse points)
				if linfo, lerr := os.Lstat(fullPath); lerr == nil && linfo.Mode()&os.ModeSymlink != 0 {
					continue
				}
				subDirs = append(subDirs, entry)
				continue
			}

			finfo, ferr := entry.Info()
			if ferr != nil {
				counters.errorsSkipped.Add(1)
				continue
			}
			if finfo.Mode()&os.ModeSymlink != 0 {
				continue
			}

			sz := finfo.Size()
			ext := strings.ToLower(filepath.Ext(entry.Name()))
			cat := CategorizeExt(ext)
			modUnix := finfo.ModTime().Unix()

			fnode := &model.FileNode{
				Name:       entry.Name(),
				Path:       fullPath,
				Size:       sz,
				IsDir:      false,
				FileCount:  1,
				Category:   cat,
				Ext:        ext,
				ModTime:    modUnix,
				ParentPath: dirPath,
			}
			node.Children = append(node.Children, fnode)
			node.Size += sz
			node.FileCount++

			counters.recordFile(model.LargeFileEntry{
				Name:     entry.Name(),
				Path:     fullPath,
				Dir:      dirPath,
				Size:     sz,
				Ext:      ext,
				Category: cat,
				ModTime:  modUnix,
			})
		}

		if len(subDirs) > 0 {
			subResults := make([]*model.FileNode, len(subDirs))
			var wg sync.WaitGroup

			for i, sd := range subDirs {
				if ctx.Err() != nil {
					break
				}
				subPath := filepath.Join(dirPath, sd.Name())
				// Spawn goroutine when worker slot is available; otherwise scan inline to avoid deadlock
				select {
				case sem <- struct{}{}:
					wg.Add(1)
					go func(idx int, sp, sn string) {
						defer wg.Done()
						defer func() { <-sem }()
						subResults[idx] = scanDir(sp, sn, dirPath, depth+1)
					}(i, subPath, sd.Name())
				default:
					subResults[i] = scanDir(subPath, sd.Name(), dirPath, depth+1)
				}
			}
			wg.Wait()

			for _, child := range subResults {
				if child == nil {
					continue
				}
				node.Children = append(node.Children, child)
				node.Size += child.Size
				node.FileCount += child.FileCount
				node.DirCount += child.DirCount + 1
			}
		}

		sort.Slice(node.Children, func(i, j int) bool {
			return node.Children[i].Size > node.Children[j].Size
		})
		node.HasChildren = len(node.Children) > 0
		return node
	}

	rootName := cleanRoot
	if info.IsDir() {
		if base := filepath.Base(cleanRoot); base != "" && base != "." && base != string(filepath.Separator) && base != `\` {
			rootName = base
		}
	}

	root := scanDir(cleanRoot, rootName, "", 0)
	close(progressDone)

	// Index all nodes by normalized path
	byPath := make(map[string]*model.FileNode, int(counters.dirsScanned.Load())+1024)
	var indexNode func(n *model.FileNode)
	indexNode = func(n *model.FileNode) {
		byPath[normalizePathKey(n.Path)] = n
		for _, ch := range n.Children {
			indexNode(ch)
		}
	}
	indexNode(root)

	// Extract TopFiles sorted descending by size
	topFiles := make([]model.LargeFileEntry, len(counters.topHeap))
	copy(topFiles, counters.topHeap)
	sort.Slice(topFiles, func(i, j int) bool {
		return topFiles[i].Size > topFiles[j].Size
	})

	// Build category breakdown sorted descending by bytes
	cats := make([]model.CategoryStat, 0, len(counters.catBytes))
	for cat, b := range counters.catBytes {
		cats = append(cats, model.CategoryStat{
			Category: cat,
			Bytes:    b,
			Count:    counters.catCount[cat],
		})
	}
	sort.Slice(cats, func(i, j int) bool {
		return cats[i].Bytes > cats[j].Bytes
	})

	elapsed := time.Since(startTime).Milliseconds()
	summary := model.ScanSummary{
		RootPath:      cleanRoot,
		TotalBytes:    root.Size,
		FileCount:     root.FileCount,
		DirCount:      root.DirCount,
		ErrorsSkipped: counters.errorsSkipped.Load(),
		ElapsedMs:     elapsed,
		CompletedAt:   time.Now(),
		Categories:    cats,
	}

	if onProgress != nil {
		onProgress(model.ScanProgress{
			Scanning:      false,
			Done:          ctx.Err() == nil,
			Canceled:      ctx.Err() != nil,
			RootPath:      cleanRoot,
			CurrentPath:   "",
			FilesScanned:  counters.filesScanned.Load(),
			DirsScanned:   counters.dirsScanned.Load(),
			BytesScanned:  counters.bytesScanned.Load(),
			ErrorsSkipped: counters.errorsSkipped.Load(),
			ElapsedMs:     elapsed,
		})
	}

	return &ScanResult{
		Root:     root,
		ByPath:   byPath,
		TopFiles: topFiles,
		Summary:  summary,
	}, nil
}

// DirSize quickly computes total bytes and file count for a directory without retaining the tree.
func DirSize(ctx context.Context, rootPath string) (int64, int64) {
	info, err := os.Lstat(rootPath)
	if err != nil {
		return 0, 0
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return 0, 0
	}
	if !info.IsDir() {
		return info.Size(), 1
	}

	var totalBytes atomic.Int64
	var totalFiles atomic.Int64

	sem := make(chan struct{}, 16)
	var walk func(p string)
	walk = func(p string) {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return
		}
		var wg sync.WaitGroup
		for _, e := range entries {
			if ctx != nil && ctx.Err() != nil {
				break
			}
			mode := e.Type()
			if mode&os.ModeSymlink != 0 || mode&os.ModeIrregular != 0 {
				continue
			}
			full := filepath.Join(p, e.Name())
			if e.IsDir() {
				if linfo, lerr := os.Lstat(full); lerr == nil && linfo.Mode()&os.ModeSymlink != 0 {
					continue
				}
				select {
				case sem <- struct{}{}:
					wg.Add(1)
					go func(sub string) {
						defer wg.Done()
						defer func() { <-sem }()
						walk(sub)
					}(full)
				default:
					walk(full)
				}
				continue
			}
			if fi, ferr := e.Info(); ferr == nil && fi.Mode()&os.ModeSymlink == 0 {
				totalBytes.Add(fi.Size())
				totalFiles.Add(1)
			}
		}
		wg.Wait()
	}

	walk(rootPath)
	return totalBytes.Load(), totalFiles.Load()
}

func normalizePathKey(p string) string {
	clean := filepath.Clean(p)
	if len(clean) == 2 && clean[1] == ':' {
		clean += `\`
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}
