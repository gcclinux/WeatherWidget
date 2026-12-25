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

const windowsLocationScript = `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Device
$watcher = New-Object System.Device.Location.GeoCoordinateWatcher ([System.Device.Location.GeoPositionAccuracy]::High)
try {
  if (-not $watcher.TryStart($false, [TimeSpan]::FromSeconds(12))) { throw 'System location unavailable' }
  $deadline = [DateTime]::UtcNow.AddSeconds(12)
  do {
    $location = $watcher.Position.Location
    if (-not $location.IsUnknown) {
      @{Latitude=$location.Latitude; Longitude=$location.Longitude} | ConvertTo-Json -Compress
      return
    }
    if ($watcher.Status -eq [System.Device.Location.GeoPositionStatus]::Disabled) {
      throw 'System location disabled'
    }
    Start-Sleep -Milliseconds 250
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'System location unavailable'
} finally { $watcher.Dispose() }`

func systemLocation(ctx context.Context) (coordinates, error) {
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-Command", windowsLocationScript)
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
