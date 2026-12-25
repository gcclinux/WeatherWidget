//go:build windows

package geolocation

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsLocationWaitsForPosition(t *testing.T) {
	const setup = `
Add-Type -AssemblyName System.Device
$global:checks = 0
$global:watcher = [pscustomobject]@{ Status = [System.Device.Location.GeoPositionStatus]::Initializing }
$global:watcher | Add-Member ScriptMethod TryStart { param($prompt, $timeout) return $true }
$global:watcher | Add-Member ScriptMethod Dispose { }
$global:watcher | Add-Member ScriptProperty Position {
  $global:checks++
  if ($global:checks -lt 3) { return @{ Location = @{ IsUnknown = $true } } }
  return @{ Location = @{ IsUnknown = $false; Latitude = 51.5; Longitude = -0.1 } }
}
function New-Object {
  param($typeName, $accuracy)
  if ($typeName -ne 'System.Device.Location.GeoCoordinateWatcher' -or
      $accuracy -ne [System.Device.Location.GeoPositionAccuracy]::High) { throw 'High accuracy was not requested' }
  return $global:watcher
}
function Start-Sleep { param($Milliseconds) }
`
	output, err := runWindowsLocationScript(t, setup)
	if err != nil {
		t.Fatalf("location script failed: %v: %s", err, output)
	}
	var pos coordinates
	if err := json.Unmarshal(output, &pos); err != nil {
		t.Fatal(err)
	}
	if pos.Latitude != 51.5 || pos.Longitude != -0.1 {
		t.Fatalf("unexpected position: %+v", pos)
	}
}

func TestWindowsLocationReportsDisabled(t *testing.T) {
	const setup = `
Add-Type -AssemblyName System.Device
$global:watcher = [pscustomobject]@{
  Status = [System.Device.Location.GeoPositionStatus]::Disabled
  Position = @{ Location = @{ IsUnknown = $true } }
}
$global:watcher | Add-Member ScriptMethod TryStart { param($prompt, $timeout) return $true }
$global:watcher | Add-Member ScriptMethod Dispose { }
function New-Object { return $global:watcher }
`
	output, err := runWindowsLocationScript(t, setup)
	if err == nil || !strings.Contains(string(output), "System location disabled") {
		t.Fatalf("expected disabled error, got %v: %s", err, output)
	}
}

func runWindowsLocationScript(t *testing.T, setup string) ([]byte, error) {
	t.Helper()
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	return exec.Command(exe, "-NoProfile", "-NonInteractive", "-Command", setup+"\n"+windowsLocationScript).CombinedOutput()
}
