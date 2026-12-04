package launchers

import (
	"strconv"
	"strings"
)

// VDFNode represents a parsed Valve KeyValues (VDF/ACF) node.
type VDFNode struct {
	Value    string
	Children map[string]*VDFNode
	IsMap    bool
}

// Get returns a child node by case-insensitive key.
func (n *VDFNode) Get(key string) *VDFNode {
	if n == nil || !n.IsMap {
		return nil
	}
	if ch, ok := n.Children[key]; ok {
		return ch
	}
	lk := strings.ToLower(key)
	for k, v := range n.Children {
		if strings.ToLower(k) == lk {
			return v
		}
	}
	return nil
}

// GetString returns a child string value by case-insensitive key.
func (n *VDFNode) GetString(key string) string {
	ch := n.Get(key)
	if ch == nil || ch.IsMap {
		return ""
	}
	return ch.Value
}

// ParseVDF parses Valve KeyValues text (libraryfolders.vdf, appmanifest_*.acf).
func ParseVDF(input string) *VDFNode {
	tokens := tokenizeVDF(input)
	pos := 0
	root := &VDFNode{IsMap: true, Children: make(map[string]*VDFNode)}

	var parseMap func(dst *VDFNode)
	parseMap = func(dst *VDFNode) {
		for pos < len(tokens) {
			tok := tokens[pos]
			if tok == "}" {
				pos++
				return
			}
			key := tok
			pos++
			if pos >= len(tokens) {
				return
			}
			next := tokens[pos]
			if next == "{" {
				pos++
				child := &VDFNode{IsMap: true, Children: make(map[string]*VDFNode)}
				parseMap(child)
				dst.Children[key] = child
			} else if next == "}" {
				pos++
				return
			} else {
				pos++
				dst.Children[key] = &VDFNode{Value: next}
			}
		}
	}

	parseMap(root)
	return root
}

func tokenizeVDF(s string) []string {
	var tokens []string
	i := 0
	n := len(s)
	for i < n {
		c := s[i]
		// Skip whitespace
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		// Skip // comments
		if c == '/' && i+1 < n && s[i+1] == '/' {
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '{' || c == '}' {
			tokens = append(tokens, string(c))
			i++
			continue
		}
		if c == '"' {
			i++
			var sb strings.Builder
			for i < n && s[i] != '"' {
				if s[i] == '\\' && i+1 < n {
					next := s[i+1]
					switch next {
					case '\\':
						sb.WriteByte('\\')
						i += 2
					case '"':
						sb.WriteByte('"')
						i += 2
					case 'n':
						sb.WriteByte('\n')
						i += 2
					case 't':
						sb.WriteByte('\t')
						i += 2
					default:
						sb.WriteByte(s[i])
						i++
					}
				} else {
					sb.WriteByte(s[i])
					i++
				}
			}
			if i < n && s[i] == '"' {
				i++
			}
			tokens = append(tokens, sb.String())
			continue
		}
		// Unquoted token
		start := i
		for i < n && s[i] != ' ' && s[i] != '\t' && s[i] != '\r' && s[i] != '\n' && s[i] != '{' && s[i] != '}' && s[i] != '"' {
			i++
		}
		if i > start {
			tokens = append(tokens, s[start:i])
		}
	}
	return tokens
}

// ParseLibraryFoldersVDF extracts all Steam library folder paths from libraryfolders.vdf.
func ParseLibraryFoldersVDF(content string) []string {
	root := ParseVDF(content)
	lib := root.Get("libraryfolders")
	if lib == nil {
		lib = root.Get("LibraryFolders")
	}
	if lib == nil || !lib.IsMap {
		return nil
	}

	var paths []string
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		lk := strings.ToLower(p)
		if !seen[lk] {
			seen[lk] = true
			paths = append(paths, p)
		}
	}

	for _, child := range lib.Children {
		if child.IsMap {
			if p := child.GetString("path"); p != "" {
				add(p)
			}
		} else if child.Value != "" {
			// Legacy format: "1" "D:\\SteamLibrary"
			if strings.Contains(child.Value, `\`) || strings.Contains(child.Value, `/`) {
				add(child.Value)
			}
		}
	}
	return paths
}

// SteamAppManifest holds parsed fields from a Steam appmanifest_<appid>.acf file.
type SteamAppManifest struct {
	AppID      string
	Name       string
	InstallDir string
	SizeOnDisk int64
}

// ParseAppManifestACF parses a Steam appmanifest_*.acf file.
func ParseAppManifestACF(content string) (SteamAppManifest, bool) {
	root := ParseVDF(content)
	state := root.Get("AppState")
	if state == nil || !state.IsMap {
		return SteamAppManifest{}, false
	}
	sz, _ := strconv.ParseInt(state.GetString("SizeOnDisk"), 10, 64)
	m := SteamAppManifest{
		AppID:      state.GetString("appid"),
		Name:       state.GetString("name"),
		InstallDir: state.GetString("installdir"),
		SizeOnDisk: sz,
	}
	if m.AppID == "" && m.Name == "" {
		return SteamAppManifest{}, false
	}
	return m, true
}
