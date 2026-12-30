# WeatherWidget · Mobile Health View (PWA)

## Run locally

### HTTP (desktop preview)
```bash
cd pwa
npx serve public -l 8080
```

### HTTPS (live camera QR scanning on mobile over LAN)
```bash
cd pwa
node serve-https.js
```

Then open `http://localhost:8080` (desktop) or `https://192.168.1.207:8443` (phone over Wi‑Fi).

## What's included

- **Health-only mobile layout** matching the desktop Health view (`New York, US` & `Beijing, CN` demo data preloaded)
- **Swipe between cities** with scroll-snap touch paging, dots, and arrows
- **Interactive SVG human body diagram** with color-coded severity zones (`Brain & O₂`, `Eyes & Airways`, `Lungs & Bronchi`, `Heart & Blood`) — tap any organ or label for details
- **All pollutant cards** (sorted by severity), **Health Profiles**, and **summary note**, ported directly from `internal/weather/health_body.go`
- **WeatherGateway (Pro) API** — calls `https://weather-gateway-ricardo.web.app/api/v1/weather-news/key=<UUID>/<City>,<Region>` using your Pro UUID key
- **All 12 locales included** (`public/locales/*.json`) — `de-DE`, `en-GB`, `es-ES`, `fr-FR`, `it-IT`, `ja-JP`, `nl-NL`, `pl-PL`, `pt-BR`, `ta-IN`, `tr-TR`, `zh-CN`
- **No background polling** — data is fetched **only when the app opens**, returns to foreground after >10 minutes, or when you tap Refresh
- **QR `#cfg=` import** — supports `#cfg=<base64url-json>` (`{ k, c, u, l, p }`), stores locally in `localStorage`, and immediately clears the URL hash
