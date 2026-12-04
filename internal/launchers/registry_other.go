//go:build !windows

package launchers

type regGameEntry struct {
	Name string
	Path string
	ID   string
}

func getRegistrySteamPaths() []string          { return nil }
func getRegistryGOGGames() []regGameEntry      { return nil }
func getRegistryUbisoftGames() []regGameEntry  { return nil }
func getRegistryRockstarGames() []regGameEntry { return nil }
