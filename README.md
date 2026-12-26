# EasyAtmos (formerly WeatherWidget)

**EasyAtmos** (formerly WeatherWidget) is a compact, transparent desktop **Weather, World Clock, Air Quality & Health HUD** for macOS, Linux, and Windows.

Monitor up to 5 cities at a glance — live weather, world clocks, UV index, real-time air pollution (AQI, PM2.5, PM10, NO₂, O₃, SO₂, CO, NO, NH₃), and an anatomical **Health & Air Quality** view showing how active pollutants affect the human body alongside tailored health profiles.

> **Stay Updated:** [Subscribe to the EasySmartApps newsletter](https://easysmartapps.co.uk/subscribe) for product updates, new releases, and announcements.

Features:

- Live weather for up to 5 cities displayed in **Health & Air Quality**, **Enhanced**, or **Simple (Classic)** views
- **Health & Air Quality HUD**: Vector human body illustration highlighting organ impact (Brain & O₂, Eyes & Airways, Lungs & Bronchi, Heart & Blood), severity-coded pollutant bars, UV & AQI badges, and selectable Health Profiles (Everyday Outdoors, Runner & Cyclist, Family & School Run, Sensitive Airways, Open Windows)
- Real-time world clocks showing each city's local time and date
- Settings selectable elements:
  - City Name, Weather Icon, Temperature, Feels Like Temp, Description
  - Humidity, Wind Speed (km/h, mph, knots), Wind Direction, Wind Gust
  - Dew Point, Pressure, UV Index, Sunrise, Sunset, Cloud Cover, Visibility, Precipitation Rate
  - Pollution (CO, NO, NO₂, O₃, SO₂, NH₃, PM2.5, PM10) & Air Quality Index (AQI)
- Adjustable background transparency (25% / 50% / 75% / 100%) or border-only transparent mode
- Snap to any screen corner or drag to a custom position with multi-monitor support
- Celsius, Fahrenheit, or Kelvin display
- 12 languages supported
- Built-in Demo Mode (London & New York) to try all features out of the box
- Launches at start-up and stays out of your way

The native Windows enhanced view uses day/night image backgrounds or a
transparent background, with selected weather metrics and air-quality fields
shown on each city card. The Windows settings panel exposes the background,
icon theme, pollution ticker and profile, units, and field visibility options.
Locations require a city and country for Auto-Fill; the resulting timezone and
coordinates are read-only. The Language tab lists the available translations
with their flags and native names.

On Windows and Linux, **Use My Location** can fill the location fields after
you confirm the privacy notice. It uses the device's location service and sends
the coordinates and IP address to BigDataCloud to identify the city. If device
location is unavailable, ipwho.is estimates the location from the public IP
address instead; VPNs and network routing can make that estimate inaccurate.
Review the result, select **Add City**, and save the settings. Linux requires a
working desktop location portal for device location; otherwise the IP fallback
is used. If Windows falls back to IP, check **Settings > Privacy & security >
Location**, including permission for desktop apps, and try again. A more precise
device location is not guaranteed; manually search for the city if necessary.

In Data Settings, the tinted real-time metrics belong to the Enhanced view's
six-tile grid. The counter shows how many are selected; deselect one to choose
another when the grid is full. Existing selections beyond six are marked with
`!` and remain saved, but are not displayed in the Enhanced grid. Simple view
does not impose this limit.

## Screenshots

**Linux Fog background**  
<img src="images/store/linux/weatherwidget-background-fog.png" alt="Linux Fog background" width="600">
 
**Linux Classic View**  
<img src="images/store/linux/weatherwidget-classic-view.png" alt="Linux Classic View" width="600">

**Linux Transparant background**  
<img src="images/store/linux/weatherwidget-transparant.png" alt="Linux Clear Sky background" width="600">

**Windows background view**  
<img src="images/store/windows/weatherwidget-background-view.png" alt="Windows Fog background" width="600">

**Windows classic view**  
<img src="images/store/windows/weatherwidget-classic-view.png" alt="Windows Classic View" width="600">

**Windows Transparant background**  
<img src="images/store/windows/weatherwidget-transparant.png" alt="Windows Clear Sky background" width="600">

**MacOS Classic View**  
<img src="images/store/macos/weatherwidget-classic-view.png" alt="MacOS Classic View" width="600">

**MacOS Transparant background**  
<img src="images/store/macos/weatherwidget-transparant.png" alt="MacOS Clear Sky background" width="600">


## Download

You can download the latest pre-compiled binaries for Windows and Linux from the [GitHub Releases](https://github.com/gcclinux/WeatherWidget/releases) page.

## Window Repositioning

- **Corner Positioning & Dragging**: You can select a screen corner (Top-Left, Top-Right, Bottom-Left, Bottom-Right) in **Settings -> Display**, or drag the widget window directly on screen.
- **Linux (Wayland & Snap)**: On Linux (including Wayland sessions and Snap packages), you can reposition the widget to any custom location by holding **`Super + Left Click Drag`**. WeatherWidget automatically detects the new coordinates and persists them for future app launches.
- **GTK on Wayland**: Default builds use XWayland for positioning when an X display is available. If XWayland is unavailable, native Wayland cannot position the widget unless the build includes layer-shell support and the compositor supports it.

## Compilation

### Windows
```powershell
    $env:PATH = "C:\msys64\ucrt64\bin;" + $env:PATH; $env:CGO_ENABLED = "1"; gcc --version | Select-Object -First 1
```

```powershell
    go build -ldflags="-H windowsgui -s -w" -o weatherwidget.exe ./cmd/weatherwidget/
    .\weatherwidget.exe
```

### Windows MSI Package
```powershell
 .\installer\build-msi.ps1 -Version "2.4.0" -SkipSign
 ```

### Linux
1. **Install dependencies**:
   ```bash
   sudo apt-get update && sudo apt-get install -y libgl1-mesa-dev xorg-dev
   ```
2. **Build**:
   ```bash
   make build
   ```

3. **Build Snap Package**:
   ```bash
   ./scripts/build-snap.sh
   # or
   make build-snap
   ```

> **Note**: The first build may take several minutes as it compiles graphical dependencies (CGO). My updated Makefile includes the `-v` flag so you can monitor progress.

### Windows Config location

#### Windows
```powershell
type $env:APPDATA\WeatherWidget\WeatherWidget\config.json
```
```cmd
type %APPDATA%\WeatherWidget\WeatherWidget\config.json
```
#### Linux
```bash
cat $HOME/.config/WeatherWidget/WeatherWidget/config.json
```

## Troubleshooting

### Linux: System tray icon missing on Fedora (and other vanilla GNOME setups)
WeatherWidget draws its Linux tray icon using the AppIndicator / StatusNotifierItem (SNI) protocol. For the icon to appear, the desktop needs an **SNI host** running on the session D-Bus. Ubuntu GNOME, KDE Plasma, and most other desktops ship one by default, which is why the tray works there — but **Fedora's stock GNOME does not**, so the icon is registered but never rendered.

This is not caused by the icon image; nothing is listening to draw any tray icon at all. The fix is to install and enable the GNOME AppIndicator extension:

```bash
sudo dnf install gnome-shell-extension-appindicator
gnome-extensions enable appindicatorsupport@rgcjonas.gmail.com
```

After installing, **log out and back in** (or restart GNOME Shell) so the extension loads. The tray icon should then appear.

**In the meantime**, you don't need the tray to control the widget: **right-click the widget** directly to open its menu (Settings, Quit), or launch with `--settings` to open Settings straight away.

### "Nothing happens" when clicking Settings or Weather Panel
If the app appears in your system tray (or is running in the background) but clicking **Settings** or **Show Weather** does nothing, it usually means the application failed to create the UI window.

You can verify this by running the application from the command line with the `-debug` flag to enable logging to a file:
```powershell
.\weatherwidget.exe -debug
```
Then, check the log file at:
```powershell
type $env:APPDATA\WeatherWidget\debug.log
```

## Changelog
### v2.3.5 — 2026-12-xx
- **ENHANCEMENTS**
  - Added customizable **Time Format** (24-hour and 12-hour AM/PM clock) 
  - Added customizable **Date Format** (`Language Default`, `DD/MM/YYYY`, `MM/DD/YYYY`, `YYYY/MM/DD`, `YYYY-MM-DD`, `DD.MM.YYYY`)
  - Updated live clock, date, and sunrise/sunset metric displays to respect the selected time and date formats.
- **COSMETIC**
  - a slightly refined macOS settings TAB with improved layout
  - fix for a missing Windows feelslike icon on Windows Simple View

### v2.3.0 — 2026-11-30
- **ENHANCEMENTS**
  - Centralized City Search in RemoteAPIAdapter.SearchCity for ui-windows, ui-darwin, ui-gtk.
  - Nearby-zone fallback: added internal/tzlookup. Lookup first tries the exact coordinates. If that returns nothing, it probes rings of 16 points at growing radii (0.02° up to 0.5°) and returns the most common zone from the first ring that finds one.
  - Brand-New Native Windows UI: Rebuilt from the ground up to integrate cleanly with modern Windows aesthetics, typography, and window management.
  - Created 3 Weather profiles to be selected in Data Settings - Real-Time Weather, Today's Forecast, Tomorrow's Forecast
  - Created Ticker Settings Health Profiles, Alerts & News Feed, Air Quality & Pollution definitions for Ticker messages 
  - Added Free 3 selected cities (London, New York & Amsterdam) with full access to all features in new design 
  - About TAB now contains links to website, user manual, environmental policy and support page aswell as Github repo page
  

### v2.2.0 — 2026-11-04
- **BUG - Fix** 
  - Linux Snap package autostart permanant fix
  - Windows Software rendering running without GPU (AMD64 & AMR64)

- **5 Multi-Ticker Profiles**
  - Everyday Outdoors: General atmospheric context for daily commutes and stepping out.
  - Runner & Cyclist: Real-time feedback on whether conditions and air quality are optimal for outdoor cardio.
  - Family & School Run: Practical checks when heading out with children and family.
  - Sensitive Airways: Targeted alerts for asthma, allergy, and pollutant sensitivity.
  - Open Windows: Quick guidance on whether bringing fresh outdoor air inside is a good idea.

- **Simplified Pollution Definitions & Grading**
  - Replaces raw microgram density confusion with clear, graded context: Good, Fair, Moderate, and beyond.
  - Includes human-readable descriptions alongside the standard composite AQI scale.
  - Granular toggles remain available if you prefer tracking individual components directly (PM2.5, PM10, NO₂, Ozone, CO).

### v2.1.0 — 2026-10-14
- **WeatherWidget** 
  - New data no include feels like in the desktop view.
  - Feels like in the enhanced view
  - Feels like in the simple view
- **System Improvements**:
  - **Linux (GTK/AppIndicator & KDE Plasma)**:
    - Complete redesign of the tray menu with a modern, native look.
    - Added top-section separators for better visual grouping.
    - Icons now scale correctly to match the system tray icon size.
    - Additional support for Deepin Desktop Environment.
  - **System-wide improvements**:
    - Taskbar/Tray menu now respects the currently selected language (e.g., changes from English to Spanish instantly).
    - Fixed tray menu to display "Hide Widget" instead of "Show Widget" when the widget is visible.
  - **MacOS**:
    - Fixed panel to display the correct weather data.

### v2.0.0 — 2026-09-11
- **MultiView desktop WeatherWidnget**:
  - Enhanced view 
  - Simple view
  - Air Quality Index
  - Pollution index

### v1.1.2 — 2026-08-31

- **Expanded to 12 Languages & Native Font Support**:
  - Added support for 3 new major languages:
    - 🇮🇳 **Tamil (`ta-IN` / தமிழ்)**
    - 🇯🇵 **Japanese (`ja-JP` / 日本語)**
    - 🇨🇳 **Simplified Chinese (`zh-CN` / 中文)**
  - Total 12 supported languages with full translation coverage across all UI tabs, settings, dialogs, and weather condition strings.
  - **Dynamic Script & Font Fallback**: Bundled high-fidelity font resources (`NotoSansTamil` for Tamil, `DroidSansFallback` / CJK fonts for Chinese & Japanese, `Segoe UI` for Western languages) and integrated cross-platform system font discovery (Windows, Linux, macOS) ensuring native characters render crisply with zero encoding issues or missing glyph boxes ("tofu").
- **Comprehensive UI & Taskbar/Tray Menu Localization**:
  - **Cancel Button**: Added full localized translations (`settings.cancel`) across all 12 languages for both GTK and Fyne settings dialogs.
  - **Live Taskbar & System Tray Menu Translation**: Both GTK AppIndicator tray menu and Fyne desktop system tray now dynamically re-render all action items ("Show Widget", "Hide Widget", "Settings", "Quit") whenever the language is switched, keeping the taskbar menu perfectly in sync with the active UI locale.
- **Redesigned Language Settings Tab (Fyne & GTK)**:
  - **Modern Card Layout**: Upgraded from simple badge squares to sleek 2-column language cards featuring crisp national flag icons, native language titles, and English subtitles.
  - **Active Selection & Glow**: Selected language card features a bright cyan border, glow highlight, and a `✓` checkmark indicator.
  - **Header & Badge**: Added a top header bar with globe icon (`🌐`), translated title, and a `12 LANGUAGES` counter badge.
- **Tier-based City Limits (Free vs Pro)**:
  - **Free Tier (OpenWeatherMap / Default)**: Restricted to a maximum of 3 cities.
  - **Pro Tier (EasyWeatherWidget Gateway)**: Allows up to 5 cities when configured with a valid Pro API key.
  - **Locations UI Callout Banner**: Styled note in the Locations tab across all 12 languages highlighting 5 cities, 10-minute refresh rate, and extended weather data with a direct path to subscribe.
  - **Eye-Candy Pro Upgrade Dialog**: Modern, styled modal highlighting key Pro value propositions (Up to 5 cities, 10-minute rapid refresh, extended data & insights) with direct 1-click navigation to the Data Provider tab.

### v1.1.0 — 2026-08-19

- **Font Size controls (GTK Linux)** — New **Font Size** section in the Widget tab lets you independently adjust the text size for three areas of the widget:
  - **City & Time** — controls city name and clock (range 8–48 px)
  - **Temperature & Icon** — controls temperature value and weather icon size (range 10–72 px)
  - **Weather Conditions** — controls description, humidity, wind, and all info rows below temperature (range 6–36 px)
- **Live font-size preview** — Each row has **▼ / Npx / ▲** buttons that update the widget in real time as you click, with no need to hit Save first
- **Icon scales with temperature** — The weather icon resizes together with the Temperature & Icon font size so both grow and shrink in proportion
- **Cancel reverts preview** — Closing the settings dialog with Cancel restores all font sizes to what was last saved, discarding any unsaved live-preview changes
- **Font sizes persisted** — All three font size values are saved to `config.json` and restored on next launch; existing config files without these keys fall back to the original defaults.
- **Full i18n coverage** — Font size section title, subtitle, and all three row labels are fully translated across all 9 supported languages (English, German, Spanish, French, Italian, Dutch, Polish, Portuguese, Turkish)

### v0.6.3 — 2025-06-26

- Added new "heavy rain" weather icon (`heavy_rain.png`) for heavy intensity rain conditions across all providers (OWM, WU, EWW)
- Fixed weather and time display staying frozen after PC wakes from sleep/hibernation — the widget now detects system resume and triggers an immediate refresh

### v0.0.7 — 2025-07-03

- **macOS: Rounded corners** — Widget window now renders with 12pt rounded corners matching macOS design conventions
- **macOS: Window transparency** — Background transparency slider (25%/50%/75%/100%) now works on macOS using `NSWindow.alphaValue` with remapped values to keep content readable
- **macOS: Auto-start at login** — Added LaunchAgent support so the "Launch WeatherWidget when starts" setting works on macOS (creates `~/Library/LaunchAgents/com.weatherwidget.app.plist`)
- **macOS: Build script** — Added `scripts/build-darwin.sh` for one-command universal .app + .dmg creation

### v1.0.6 — 2026-07-31

- **Humidity & wind display** — Each city panel now shows humidity percentage and wind speed with compass direction (e.g. "💧 45% 💨 4.5 NW") below the weather description
- **Live settings preview** — Opacity, position, and temperature unit changes are applied to the widget in real-time as you adjust them in settings; reverts automatically if you close without saving
- **Panel Display customization** — New Widget tab in settings with checkboxes to toggle visibility of each panel element (City, Icon, Temperature, Description, Humidity & Wind, Time, Date) with a live 3-city preview
- **Dynamic panel height** — Widget window automatically resizes to fit only the visible elements when display fields are toggled
- **Live About preview** — The About tab now shows live weather data for 3 default cities with ticking clocks instead of a static screenshot
- **Windows opacity fix** — All transparency levels (25%/50%/75%/100%) now produce distinct visual results using combined LWA_COLORKEY + LWA_ALPHA
- **Settings tab reorganization** — Appearance tab renamed to Display; new Widget tab houses Panel Display and Temperature Unit with live preview
- **Modernized Locations tab** — City rows use icon buttons (move up/down/delete), bold city names, separators between entries, and coordinates grouped on a single row
- **Compact panel layout** — Reduced spacing between time/date and description/humidity rows using zero-padding layout; separator line shortened to 70% width and centered
