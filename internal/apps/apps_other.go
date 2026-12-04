//go:build !windows

package apps

import (
	"context"

	"spacesweeper/internal/model"
)

// ListInstalledApps returns an empty list on non-Windows systems (demo mode supplies sample apps).
func ListInstalledApps(ctx context.Context) ([]model.InstalledApp, error) {
	return []model.InstalledApp{}, nil
}
