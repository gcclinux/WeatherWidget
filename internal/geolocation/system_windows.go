//go:build windows

package geolocation

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func systemLocation(ctx context.Context) (coordinates, error) {
	const script = `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Device
$watcher = New-Object System.Device.Location.GeoCoordinateWatcher
try {
  if (-not $watcher.TryStart($false, [TimeSpan]::FromSeconds(12))) { throw 'System location unavailable' }
  $location = $watcher.Position.Location
  if ($location.IsUnknown) { throw 'System location unavailable' }
  @{Latitude=$location.Latitude; Longitude=$location.Longitude} | ConvertTo-Json -Compress
} finally { $watcher.Dispose() }`
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return coordinates{}, fmt.Errorf("system location unavailable: %w", err)
	}
	var pos coordinates
	if err := json.Unmarshal(out, &pos); err != nil {
		return coordinates{}, fmt.Errorf("invalid system location: %w", err)
	}
	return pos, nil
}
