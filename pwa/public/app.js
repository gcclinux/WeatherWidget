(function () {
  const STORAGE_KEY = "ww_health_mobile_v1";
  const EWW_BASE_URL = "https://weather-gateway-ricardo.web.app";
  const TELEMETRY_ENDPOINT = "https://weather-gateway-ricardo.web.app/api/v1/telemetry";
  const STRIPE_PRO_PAYMENT_URL = "https://buy.stripe.com/bJe3cvaJOa650fQ8cPdZ603?client_reference_id=";
  const EWW_API_KEY_LEN = 36;
  const APP_VERSION = "2.4.0";
  const MAX_TELEMETRY_PINGS = 5;
  const SUPPORTED_LOCALES = [
    { code: "en-GB", label: "English (en-GB)" },
    { code: "de-DE", label: "Deutsch (de-DE)" },
    { code: "es-ES", label: "Español (es-ES)" },
    { code: "fr-FR", label: "Français (fr-FR)" },
    { code: "it-IT", label: "Italiano (it-IT)" },
    { code: "ja-JP", label: "日本語 (ja-JP)" },
    { code: "nl-NL", label: "Nederlands (nl-NL)" },
    { code: "pl-PL", label: "Polski (pl-PL)" },
    { code: "pt-BR", label: "Português (pt-BR)" },
    { code: "ta-IN", label: "தமிழ் (ta-IN)" },
    { code: "tr-TR", label: "Türkçe (tr-TR)" },
    { code: "zh-CN", label: "简体中文 (zh-CN)" },
  ];
  const LOCALE_CODES = SUPPORTED_LOCALES.map((l) => l.code);

  function detectDefaultLocale() {
    const nav = (navigator.language || "en-GB").toLowerCase();
    const exact = LOCALE_CODES.find((l) => l.toLowerCase() === nav);
    if (exact) return exact;
    const prefix = nav.split("-")[0];
    return LOCALE_CODES.find((l) => l.toLowerCase().startsWith(prefix + "-")) || "en-GB";
  }

  const DEFAULT_STATE = {
    apiKey: "",
    unit: "C",
    locale: detectDefaultLocale(),
    cities: ["London, GB", "New York, US", "Amsterdam, NL"],
    profiles: ["sensitive"],
    pollutants: [...HealthEngine.DEFAULT_POLLUTANTS],
    includeWeatherForecast: false,
    cityTimezones: {
      "London, GB": "Europe/London",
      "New York, US": "America/New_York",
      "Amsterdam, NL": "Europe/Amsterdam",
    },
    cache: {},
    lastFetchedAt: null,
    activeIndex: 0,
    telemetryOptOut: false,
    telemetryPingsSent: 0,
    proKeyPending: false,
  };

  let state = loadState();
  let localeDict = {};
  let fallbackDict = {};
  let currentPlans = [];
  const STALE_MS = 10 * 60 * 1000;
  let isFetching = false;
  const fetchingCities = new Set();
  let draftCities = [...state.cities];
  let draftProfiles = [...state.profiles];
  let draftPollutants = [...state.pollutants];

  // DOM refs
  const pagerEl = document.getElementById("pager");
  const dotsEl = document.getElementById("dots");
  const prevCityBtn = document.getElementById("prevCityBtn");
  const nextCityBtn = document.getElementById("nextCityBtn");
  const toastEl = document.getElementById("toast");

  const zoneModal = document.getElementById("zoneModal");
  const zoneModalDot = document.getElementById("zoneModalDot");
  const zoneModalTitle = document.getElementById("zoneModalTitle");
  const zoneModalLevel = document.getElementById("zoneModalLevel");
  const zoneModalEffect = document.getElementById("zoneModalEffect");
  const zoneModalChips = document.getElementById("zoneModalChips");
  const closeZoneModalBtn = document.getElementById("closeZoneModalBtn");
  const qrModal = document.getElementById("qrModal");
  const qrModalTitle = document.getElementById("qrModalTitle");
  const closeQrModalBtn = document.getElementById("closeQrModalBtn");
  const qrVideo = document.getElementById("qrVideo");
  const qrViewport = document.getElementById("qrViewport");
  const qrStatus = document.getElementById("qrStatus");
  const qrZoomBtn = document.getElementById("qrZoomBtn");
  const qrFileInput = document.getElementById("qrFileInput");

  // --- i18n ---
  function tr(key, fallback) {
    if (localeDict && Object.prototype.hasOwnProperty.call(localeDict, key) && localeDict[key]) {
      return localeDict[key];
    }
    if (fallbackDict && Object.prototype.hasOwnProperty.call(fallbackDict, key) && fallbackDict[key]) {
      return fallbackDict[key];
    }
    return fallback;
  }

  async function loadLocale(code) {
    const safeCode = LOCALE_CODES.includes(code) ? code : "en-GB";
    try {
      if (Object.keys(fallbackDict).length === 0) {
        const fbRes = await fetch("./locales/en-GB.json");
        if (fbRes.ok) fallbackDict = await fbRes.json();
      }
      if (safeCode === "en-GB") {
        localeDict = fallbackDict;
      } else {
        const res = await fetch(`./locales/${safeCode}.json`);
        localeDict = res.ok ? await res.json() : fallbackDict;
      }
    } catch {
      localeDict = fallbackDict;
    }
  }

  // --- Persistence ---
  function loadState() {
    try {
      const raw = localStorage.getItem(STORAGE_KEY);
      if (!raw) return structuredClone(DEFAULT_STATE);
      const parsed = JSON.parse(raw);
      return {
        ...structuredClone(DEFAULT_STATE),
        ...parsed,
        cities: Array.isArray(parsed.cities) && parsed.cities.length > 0 ? parsed.cities : [...DEFAULT_STATE.cities],
        profiles: Array.isArray(parsed.profiles) && parsed.profiles.length > 0 ? parsed.profiles.slice(0, 2) : [...DEFAULT_STATE.profiles],
        pollutants:
          Array.isArray(parsed.pollutants) && parsed.pollutants.length > 0
            ? parsed.pollutants.filter((k) => HealthEngine.POLLUTANT_INFO[k]).slice(0, 6)
            : [...DEFAULT_STATE.pollutants],
        cityTimezones: parsed.cityTimezones && typeof parsed.cityTimezones === "object" ? parsed.cityTimezones : {},
        cache: parsed.cache && typeof parsed.cache === "object" ? parsed.cache : {},
        telemetryOptOut: Boolean(parsed.telemetryOptOut),
        telemetryPingsSent: Number.isInteger(parsed.telemetryPingsSent) && parsed.telemetryPingsSent >= 0 ? parsed.telemetryPingsSent : 0,
        proKeyPending: Boolean(parsed.proKeyPending),
        includeWeatherForecast: Boolean(parsed.includeWeatherForecast),
      };
    } catch {
      return structuredClone(DEFAULT_STATE);
    }
  }

  function saveState() {
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
    } catch {
      // ignore quota errors
    }
  }

  function isProMode() {
    return Boolean(state.apiKey && state.apiKey.trim());
  }

  function showWeatherPages() {
    return Boolean(state.includeWeatherForecast && isProMode());
  }

  function buildSlides() {
    const slides = [];
    const withWeather = showWeatherPages();
    state.cities.forEach((cityKey, cityIdx) => {
      slides.push({ type: "health", cityIdx, cityKey });
      if (withWeather) {
        slides.push({ type: "weather", cityIdx, cityKey });
      }
    });
    slides.push({ type: "healthPrefs" });
    slides.push({ type: "settings" });
    return slides;
  }

  function totalSlides() {
    return buildSlides().length;
  }

  function slideIndexFor(type, cityIdx = 0) {
    const slides = buildSlides();
    return slides.findIndex((s) => s.type === type && (type === "healthPrefs" || type === "settings" || s.cityIdx === cityIdx));
  }

  // --- Universal QR / config importer ---
  // Supports:
  // 1) Desktop QR JSON: { locale, cities: [{ name, region, timezone, latitude, longitude }], apiConfig: { apiKey } }
  // 2) Compact #cfg URL/hash: #cfg=<base64url-json> { k, c, u, l, p, q }
  async function applyImportedConfig(rawText) {
    const trimmed = String(rawText || "").trim();
    if (!trimmed) return false;

    let cfg = null;
    try {
      // Check if it's a URL containing #cfg=...
      const hashMatch = trimmed.match(/cfg=([^&\s]+)/);
      if (hashMatch) {
        const b64 = hashMatch[1].replace(/-/g, "+").replace(/_/g, "/");
        const padded = b64 + "===".slice((b64.length + 3) % 4);
        cfg = JSON.parse(decodeURIComponent(escape(atob(padded))));
      } else {
        cfg = JSON.parse(trimmed);
      }
    } catch {
      showToast(tm("qrInvalid"));
      return false;
    }

    if (!cfg || typeof cfg !== "object") {
      showToast(tm("qrInvalid"));
      return false;
    }

    let changed = false;

    // API key (desktop: apiConfig.apiKey, compact: k)
    const apiKey =
      cfg.apiConfig && typeof cfg.apiConfig.apiKey === "string"
        ? cfg.apiConfig.apiKey.trim()
        : typeof cfg.k === "string"
          ? cfg.k.trim()
          : null;
    if (apiKey !== null && apiKey !== "") {
      state.apiKey = apiKey;
      changed = true;
    }

    // Locale (desktop: locale, compact: l)
    const loc = typeof cfg.locale === "string" ? cfg.locale : typeof cfg.l === "string" ? cfg.l : null;
    if (loc && LOCALE_CODES.includes(loc)) {
      state.locale = loc;
      changed = true;
    }

    // Unit (compact: u)
    if (cfg.u === "C" || cfg.u === "F") {
      state.unit = cfg.u;
      changed = true;
    }

    // Cities (desktop: [{ name, region, timezone, latitude, longitude }], compact: ["City, CC"])
    const rawCities = Array.isArray(cfg.cities) ? cfg.cities : Array.isArray(cfg.c) ? cfg.c : null;
    if (rawCities && rawCities.length > 0) {
      const nextCities = [];
      const nextTimezones = { ...(state.cityTimezones || {}) };
      for (const item of rawCities) {
        if (typeof item === "string") {
          const s = item.trim();
          if (s && !nextCities.includes(s)) nextCities.push(s);
        } else if (item && typeof item === "object" && typeof item.name === "string") {
          const name = item.name.trim();
          const region = typeof item.region === "string" ? item.region.trim() : "";
          const key = region ? `${name}, ${region}` : name;
          if (name && !nextCities.includes(key)) {
            nextCities.push(key);
            if (typeof item.timezone === "string" && item.timezone.trim()) {
              nextTimezones[key] = item.timezone.trim();
            }
          }
        }
      }
      if (nextCities.length > 0) {
        state.cities = nextCities;
        state.cityTimezones = nextTimezones;
        draftCities = [...nextCities];
        changed = true;
      }
    }

    // Profiles (compact: p) — otherwise keep existing/default app settings (["sensitive"])
    if (Array.isArray(cfg.p) && cfg.p.length > 0) {
      const validP = cfg.p.filter((id) => HealthEngine.PROFILE_META[id]).slice(0, 2);
      if (validP.length > 0) {
        state.profiles = validP;
        draftProfiles = [...validP];
        changed = true;
      }
    }

    // Pollutants (compact: q) — otherwise keep existing/default 6 pollutants
    if (Array.isArray(cfg.q) && cfg.q.length > 0) {
      const validQ = cfg.q.filter((id) => HealthEngine.POLLUTANT_INFO[id]).slice(0, 6);
      if (validQ.length > 0) {
        state.pollutants = validQ;
        draftPollutants = [...validQ];
        changed = true;
      }
    }

    if (!changed) {
      showToast(tm("qrInvalid"));
      return false;
    }

    state.activeIndex = 0;
    saveState();
    await loadLocale(state.locale);
    render();
    showToast(tm("qrImported"));
    if (state.apiKey) {
      refreshActiveCity({ force: true, reason: "manual" });
    }
    return true;
  }

  function importHashConfig() {
    const hash = window.location.hash || "";
    if (!hash.includes("cfg=")) return false;
    history.replaceState(null, "", window.location.pathname + window.location.search);
    // Defer to applyImportedConfig during boot
    return hash;
  }

  // --- Camera QR Scanner Modal ---
  let qrStream = null;
  let qrScanRaf = null;
  let qrScanning = false;

  function stopQrCamera() {
    qrScanning = false;
    if (qrScanRaf) {
      clearTimeout(qrScanRaf);
      qrScanRaf = null;
    }
    if (qrStream) {
      qrStream.getTracks().forEach((t) => t.stop());
      qrStream = null;
    }
    if (qrVideo) qrVideo.srcObject = null;
    if (qrZoomBtn) qrZoomBtn.hidden = true;
  }

  function closeQrModal() {
    stopQrCamera();
    qrModal.hidden = true;
    qrStatus.hidden = true;
    qrStatus.textContent = "";
  }

  const qrCanvas = document.createElement("canvas");
  const qrCtx = qrCanvas.getContext("2d", { willReadFrequently: true });

  function decodeCanvasWithJsQR(source, width, height, cropCenter = false, fastOnly = false) {
    if (typeof window.jsQR !== "function" || !width || !height) return null;
    let sx = 0, sy = 0, sw = width, sh = height;
    if (cropCenter) {
      // Crop the inner 76% square (matching the wider scan reticle) for crisp PC-screen QR modules
      const side = Math.round(Math.min(width, height) * 0.76);
      sx = Math.round((width - side) / 2);
      sy = Math.round((height - side) / 2);
      sw = side;
      sh = side;
    }
    const maxDim = cropCenter ? 880 : 1024;
    const scale = Math.min(1, maxDim / Math.max(sw, sh));
    const w = Math.max(1, Math.round(sw * scale));
    const h = Math.max(1, Math.round(sh * scale));
    qrCanvas.width = w;
    qrCanvas.height = h;
    qrCtx.drawImage(source, sx, sy, sw, sh, 0, 0, w, h);
    const imgData = qrCtx.getImageData(0, 0, w, h);
    const result = window.jsQR(imgData.data, w, h, {
      inversionAttempts: fastOnly ? "dontInvert" : "attemptBoth",
    });
    return result && result.data ? result.data : null;
  }

  async function decodeQrFromFile(file) {
    if (!file) return;
    try {
      const bitmap = await createImageBitmap(file);
      if ("BarcodeDetector" in window) {
        try {
          const detector = new BarcodeDetector({ formats: ["qr_code"] });
          const codes = await detector.detect(bitmap);
          if (codes && codes.length > 0 && codes[0].rawValue) {
            await applyImportedConfig(codes[0].rawValue);
            return;
          }
        } catch {
          // fall through to jsQR
        }
      }
      const raw = decodeCanvasWithJsQR(bitmap, bitmap.width, bitmap.height);
      if (raw) {
        await applyImportedConfig(raw);
      } else {
        showToast(tm("qrInvalid"));
      }
    } catch (err) {
      console.warn("QR photo decode failed:", err);
      showToast(tm("qrInvalid"));
    }
  }

  qrFileInput.addEventListener("change", async () => {
    const file = qrFileInput.files && qrFileInput.files[0];
    qrFileInput.value = "";
    await decodeQrFromFile(file);
  });

  function launchNativeCameraFallback() {
    qrModal.hidden = true;
    stopQrCamera();
    qrFileInput.click();
  }

  async function openQrModal() {
    qrModalTitle.textContent = tm("copyQr");
    qrStatus.hidden = true;
    qrStatus.textContent = "";

    // Over plain HTTP (non-localhost), browsers disable navigator.mediaDevices.getUserMedia.
    // Seamlessly open the native camera app via file capture so single-tap still works!
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
      console.warn("getUserMedia unavailable (likely non-HTTPS origin); opening native camera capture");
      launchNativeCameraFallback();
      return;
    }

    qrViewport.hidden = false;
    qrModal.hidden = false;

    try {
      qrStream = await navigator.mediaDevices.getUserMedia({
        video: {
          facingMode: { ideal: "environment" },
          width: { ideal: 1920 },
          height: { ideal: 1080 },
        },
        audio: false,
      });
      qrVideo.srcObject = qrStream;
      await qrVideo.play();

      // Enable continuous autofocus & optional 1×/2× zoom button when supported
      const track = qrStream.getVideoTracks && qrStream.getVideoTracks()[0];
      if (track && typeof track.getCapabilities === "function" && typeof track.applyConstraints === "function") {
        try {
          const caps = track.getCapabilities();
          const advanced = {};
          if (caps.focusMode && caps.focusMode.includes("continuous")) {
            advanced.focusMode = "continuous";
          }
          if (caps.exposureMode && caps.exposureMode.includes("continuous")) {
            advanced.exposureMode = "continuous";
          }
          if (Object.keys(advanced).length > 0) {
            await track.applyConstraints({ advanced: [advanced] });
          }

          if (caps.zoom && caps.zoom.max > caps.zoom.min && qrZoomBtn) {
            const minZ = Math.max(1, caps.zoom.min);
            const targetZ = Math.min(caps.zoom.max, 2);
            let zoomed = true;
            const applyZoom = async (useZoom) => {
              const z = useZoom ? targetZ : minZ;
              try {
                await track.applyConstraints({ advanced: [{ zoom: z }] });
              } catch {
                try {
                  await track.applyConstraints({ zoom: z });
                } catch {
                  // ignore if camera refuses zoom change
                }
              }
              qrZoomBtn.textContent = useZoom ? `${Number(targetZ.toFixed(1))}×` : "1×";
            };
            qrZoomBtn.hidden = false;
            await applyZoom(true);
            qrZoomBtn.onclick = async () => {
              zoomed = !zoomed;
              await applyZoom(zoomed);
            };
          }
        } catch {
          // ignore if unsupported
        }
      }

      let detector = null;
      if ("BarcodeDetector" in window) {
        try {
          const supported =
            typeof BarcodeDetector.getSupportedFormats === "function"
              ? await BarcodeDetector.getSupportedFormats()
              : ["qr_code"];
          if (supported.includes("qr_code")) {
            detector = new BarcodeDetector({ formats: ["qr_code"] });
          }
        } catch {
          detector = null;
        }
      }

      if (!detector && typeof window.jsQR !== "function") {
        closeQrModal();
        showToast(tm("qrNoBarcode"));
        return;
      }

      qrScanning = true;
      let frameCount = 0;

      const scanFrame = async () => {
        if (!qrScanning || qrModal.hidden) return;
        try {
          if (qrVideo.readyState >= 2 && qrVideo.videoWidth > 0) {
            let raw = null;
            if (detector) {
              try {
                const codes = await detector.detect(qrVideo);
                if (codes && codes.length > 0 && codes[0].rawValue) {
                  raw = codes[0].rawValue;
                }
              } catch {
                detector = null;
              }
            }
            if (!raw && typeof window.jsQR === "function") {
              // Fast dark-on-light center crop first; alternate full-frame & attemptBoth for inverted QRs
              const cropCenter = frameCount % 3 !== 2;
              const fastOnly = frameCount % 4 !== 3;
              raw = decodeCanvasWithJsQR(qrVideo, qrVideo.videoWidth, qrVideo.videoHeight, cropCenter, fastOnly);
            }
            if (raw) {
              closeQrModal();
              await applyImportedConfig(raw);
              return;
            }
          }
        } catch {
          // keep scanning silently
        }
        frameCount++;
        qrScanRaf = setTimeout(scanFrame, 90);
      };
      qrScanRaf = setTimeout(scanFrame, 90);
    } catch (err) {
      console.warn("getUserMedia failed, falling back to native camera:", err);
      launchNativeCameraFallback();
    }
  }

  closeQrModalBtn.addEventListener("click", closeQrModal);
  qrModal.addEventListener("click", (e) => {
    if (e.target === qrModal) closeQrModal();
  });

  // --- Toast ---
  let toastTimer = null;
  function showToast(msg) {
    toastEl.textContent = msg;
    toastEl.classList.add("show");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toastEl.classList.remove("show"), 2600);
  }

  // --- Helpers ---
  function escapeHtml(str) {
    return String(str)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function formatTemp(tempC) {
    if (tempC === null || tempC === undefined || Number.isNaN(tempC)) return "--";
    if (state.unit === "F") return `${Math.round((tempC * 9) / 5 + 32)}°F`;
    return `${Math.round(tempC)}°C`;
  }

  function formatCityClock(tzOffsetSec, tzName) {
    const now = new Date();
    if (tzName) {
      try {
        const parts = new Intl.DateTimeFormat("en-GB", {
          timeZone: tzName,
          hour: "2-digit",
          minute: "2-digit",
          day: "2-digit",
          month: "2-digit",
          year: "numeric",
          hour12: false,
        }).formatToParts(now);
        const map = {};
        for (const p of parts) map[p.type] = p.value;
        const hh = map.hour === "24" ? "00" : map.hour;
        return { time: `${hh}:${map.minute}`, date: `${map.day}/${map.month}/${map.year}` };
      } catch {
        // fall through
      }
    }
    const localMs = now.getTime() + (tzOffsetSec || 0) * 1000;
    const d = new Date(localMs);
    const hh = String(d.getUTCHours()).padStart(2, "0");
    const mm = String(d.getUTCMinutes()).padStart(2, "0");
    const dd = String(d.getUTCDate()).padStart(2, "0");
    const mo = String(d.getUTCMonth() + 1).padStart(2, "0");
    const yyyy = d.getUTCFullYear();
    return { time: `${hh}:${mm}`, date: `${dd}/${mo}/${yyyy}` };
  }

  const MOBILE_I18N = {
    "en-GB": {
      settings: "Settings",
      tapHint: "Tap any organ or label for details",
      keyHint: "Stored locally on this device. Pulls only when open or refreshed.",
      saveAndRefresh: "Save & Refresh",
      copyQr: "Scan QR",
      qrNoCamera: "Camera unavailable",
      qrNoBarcode: "QR scanner not supported on this browser",
      qrImported: "Settings imported",
      qrInvalid: "Invalid QR code",
      reset: "Reset",
      notFetched: "Not fetched yet",
      updatedJustNow: "Updated just now",
      updatedMin: "Updated {n}m ago",
      updatedHr: "Updated {n}h ago",
      addCityPlaceholder: "City, CC (e.g. London, GB)",
      addShort: "Add",
      severity: "Severity",
      noneDetected: "None detected",
      healthPrefs: "Health & Pollutants",
      includeForecast: "Include Weather & Tomorrow Forecast",
      tomorrowOutlook: "Tomorrow's Outlook",
      tomorrowHigh: "High",
      tomorrowLow: "Low",
      rainChance: "Rain",
      rainTotal: "Total",
      healthTab: "Health",
      weatherTab: "Weather",
      maxProfiles: "Select up to 2 health profiles",
      minProfiles: "Keep at least 1 health profile",
      maxPollutants: "Select up to 6 pollutants",
      minPollutants: "Keep at least 1 pollutant",
      healthPrefs: "Health & Pollutants",
    },
    "de-DE": {
      settings: "Einstellungen",
      tapHint: "Tippen Sie auf ein Organ oder Label für Details",
      keyHint: "Lokal auf diesem Gerät gespeichert. Abruf nur beim Öffnen oder Aktualisieren.",
      saveAndRefresh: "Speichern & Aktualisieren",
      copyQr: "QR scannen",
      reset: "Zurücksetzen",
      notFetched: "Noch nicht abgerufen",
      updatedJustNow: "Gerade aktualisiert",
      updatedMin: "Vor {n} Min. aktualisiert",
      updatedHr: "Vor {n} Std. aktualisiert",
      addCityPlaceholder: "Stadt, CC (z. B. Berlin, DE)",
      addShort: "Hinzufügen",
      severity: "Schweregrad",
      noneDetected: "Keine erkannt",
      maxProfiles: "Maximal 2 Gesundheitsprofile auswählen",
      minProfiles: "Mindestens 1 Gesundheitsprofil beibehalten",
      maxPollutants: "Maximal 6 Schadstoffe auswählen",
      minPollutants: "Mindestens 1 Schadstoff beibehalten",
      healthPrefs: "Gesundheit & Schadstoffe",
    },
    "es-ES": {
      settings: "Ajustes",
      tapHint: "Toca cualquier órgano o etiqueta para ver detalles",
      keyHint: "Guardado localmente en este dispositivo. Se actualiza solo al abrir o refrescar.",
      saveAndRefresh: "Guardar y actualizar",
      copyQr: "Escanear QR",
      reset: "Restablecer",
      notFetched: "Aún no obtenido",
      updatedJustNow: "Actualizado ahora mismo",
      updatedMin: "Actualizado hace {n} min",
      updatedHr: "Actualizado hace {n} h",
      addCityPlaceholder: "Ciudad, CC (ej. Madrid, ES)",
      addShort: "Añadir",
      severity: "Gravedad",
      noneDetected: "Ninguno detectado",
      maxProfiles: "Selecciona hasta 2 perfiles de salud",
      minProfiles: "Mantén al menos 1 perfil de salud",
      maxPollutants: "Selecciona hasta 6 contaminantes",
      minPollutants: "Mantén al menos 1 contaminante",
      healthPrefs: "Salud y contaminantes",
    },
    "fr-FR": {
      settings: "Paramètres",
      tapHint: "Touchez un organe ou un libellé pour plus de détails",
      keyHint: "Stocké localement sur cet appareil. Mise à jour uniquement à l'ouverture ou au rafraîchissement.",
      saveAndRefresh: "Enregistrer et actualiser",
      copyQr: "Scanner le QR",
      reset: "Réinitialiser",
      notFetched: "Pas encore récupéré",
      updatedJustNow: "Mis à jour à l'instant",
      updatedMin: "Mis à jour il y a {n} min",
      updatedHr: "Mis à jour il y a {n} h",
      addCityPlaceholder: "Ville, CC (ex. Paris, FR)",
      addShort: "Ajouter",
      severity: "Gravité",
      noneDetected: "Aucun détecté",
      maxProfiles: "Sélectionnez jusqu'à 2 profils de santé",
      minProfiles: "Conservez au moins 1 profil de santé",
      maxPollutants: "Sélectionnez jusqu'à 6 polluants",
      minPollutants: "Conservez au moins 1 polluant",
      healthPrefs: "Santé et polluants",
    },
    "it-IT": {
      settings: "Impostazioni",
      tapHint: "Tocca un organo o un'etichetta per i dettagli",
      keyHint: "Salvato localmente su questo dispositivo. Aggiorna solo all'apertura o manualmente.",
      saveAndRefresh: "Salva e aggiorna",
      copyQr: "Scansiona QR",
      reset: "Ripristina",
      notFetched: "Non ancora recuperato",
      updatedJustNow: "Aggiornato ora",
      updatedMin: "Aggiornato {n} min fa",
      updatedHr: "Aggiornato {n} h fa",
      addCityPlaceholder: "Città, CC (es. Roma, IT)",
      addShort: "Aggiungi",
      severity: "Gravità",
      noneDetected: "Nessuno rilevato",
      maxProfiles: "Seleziona fino a 2 profili salute",
      minProfiles: "Mantieni almeno 1 profilo salute",
      maxPollutants: "Seleziona fino a 6 inquinanti",
      minPollutants: "Mantieni almeno 1 inquinante",
      healthPrefs: "Salute e inquinanti",
    },
    "ja-JP": {
      settings: "設定",
      tapHint: "臓器またはラベルをタップして詳細を表示",
      keyHint: "この端末内にのみ保存されます。アプリを開いた時や更新時のみ取得します。",
      saveAndRefresh: "保存して更新",
      copyQr: "QRをスキャン",
      reset: "リセット",
      notFetched: "未取得",
      updatedJustNow: "たった今更新",
      updatedMin: "{n}分前に更新",
      updatedHr: "{n}時間前に更新",
      addCityPlaceholder: "都市, CC (例: Tokyo, JP)",
      addShort: "追加",
      severity: "深刻度",
      noneDetected: "検出なし",
      maxProfiles: "健康プロフィールは最大2つまで選択できます",
      minProfiles: "健康プロフィールを最低1つ選択してください",
      maxPollutants: "汚染物質は最大6つまで選択できます",
      minPollutants: "汚染物質を最低1つ選択してください",
      healthPrefs: "健康・汚染物質",
    },
    "nl-NL": {
      settings: "Instellingen",
      tapHint: "Tik op een orgaan of label voor details",
      keyHint: "Lokaal op dit apparaat opgeslagen. Haalt alleen data op bij openen of vernieuwen.",
      saveAndRefresh: "Opslaan & vernieuwen",
      copyQr: "QR scannen",
      reset: "Herstellen",
      notFetched: "Nog niet opgehaald",
      updatedJustNow: "Zojuist bijgewerkt",
      updatedMin: "{n} min geleden bijgewerkt",
      updatedHr: "{n} uur geleden bijgewerkt",
      addCityPlaceholder: "Stad, CC (bijv. Amsterdam, NL)",
      addShort: "Toevoegen",
      severity: "Ernst",
      noneDetected: "Geen gedetecteerd",
      maxProfiles: "Selecteer maximaal 2 gezondheidsprofielen",
      minProfiles: "Houd minimaal 1 gezondheidsprofiel",
      maxPollutants: "Selecteer maximaal 6 verontreinigende stoffen",
      minPollutants: "Houd minimaal 1 verontreinigende stof",
      healthPrefs: "Gezondheid & stoffen",
    },
    "pl-PL": {
      settings: "Ustawienia",
      tapHint: "Dotknij narządu lub etykiety, aby zobaczyć szczegóły",
      keyHint: "Zapisano lokalnie na tym urządzeniu. Dane pobierane tylko po otwarciu lub odświeżeniu.",
      saveAndRefresh: "Zapisz i odśwież",
      copyQr: "Skanuj QR",
      reset: "Resetuj",
      notFetched: "Jeszcze nie pobrano",
      updatedJustNow: "Zaktualizowano przed chwilą",
      updatedMin: "Zaktualizowano {n} min temu",
      updatedHr: "Zaktualizowano {n} godz. temu",
      addCityPlaceholder: "Miasto, CC (np. Warszawa, PL)",
      addShort: "Dodaj",
      severity: "Nasilenie",
      noneDetected: "Nie wykryto",
      maxProfiles: "Wybierz maksymalnie 2 profile zdrowotne",
      minProfiles: "Zachowaj co najmniej 1 profil zdrowotny",
      maxPollutants: "Wybierz maksymalnie 6 zanieczyszczeń",
      minPollutants: "Zachowaj co najmniej 1 zanieczyszczenie",
      healthPrefs: "Zdrowie i zanieczyszczenia",
    },
    "pt-BR": {
      settings: "Configurações",
      tapHint: "Toque em um órgão ou rótulo para ver detalhes",
      keyHint: "Salvo localmente neste dispositivo. Atualiza apenas ao abrir ou atualizar.",
      saveAndRefresh: "Salvar e atualizar",
      copyQr: "Escanear QR",
      reset: "Redefinir",
      notFetched: "Ainda não obtido",
      updatedJustNow: "Atualizado agora",
      updatedMin: "Atualizado há {n} min",
      updatedHr: "Atualizado há {n} h",
      addCityPlaceholder: "Cidade, CC (ex. São Paulo, BR)",
      addShort: "Adicionar",
      severity: "Gravidade",
      noneDetected: "Nenhum detectado",
      maxProfiles: "Selecione até 2 perfis de saúde",
      minProfiles: "Mantenha pelo menos 1 perfil de saúde",
      maxPollutants: "Selecione até 6 poluentes",
      minPollutants: "Mantenha pelo menos 1 poluente",
      healthPrefs: "Saúde e poluentes",
    },
    "ta-IN": {
      settings: "அமைப்புகள்",
      tapHint: "விவரங்களுக்கு எந்த உறுப்பையும் அல்லது பெயரையும் தட்டவும்",
      keyHint: "இந்த சாதனத்தில் உள்ளூரில் சேமிக்கப்படுகிறது. திறக்கும்போது அல்லது புதுப்பிக்கும்போது மட்டுமே தரவு பெறப்படும்.",
      saveAndRefresh: "சேமித்து புதுப்பி",
      copyQr: "QR ஸ்கேன்",
      reset: "மீட்டமை",
      notFetched: "இன்னும் பெறப்படவில்லை",
      updatedJustNow: "இப்போது புதுப்பிக்கப்பட்டது",
      updatedMin: "{n} நிமி. முன் புதுப்பிக்கப்பட்டது",
      updatedHr: "{n} மணி. முன் புதுப்பிக்கப்பட்டது",
      addCityPlaceholder: "நகரம், CC (எ.கா. Chennai, IN)",
      addShort: "சேர்",
      severity: "தீவிரம்",
      noneDetected: "எதுவும் கண்டறியப்படவில்லை",
      maxProfiles: "அதிகபட்சம் 2 சுகாதார சுயவிவரங்களைத் தேர்ந்தெடுக்கவும்",
      minProfiles: "குறைந்தது 1 சுகாதார சுயவிவரத்தை வைத்திருக்கவும்",
      maxPollutants: "அதிகபட்சம் 6 மாசுபாடுகளைத் தேர்ந்தெடுக்கவும்",
      minPollutants: "குறைந்தது 1 மாசுபாட்டை வைத்திருக்கவும்",
      healthPrefs: "சுகாதாரம் & மாசுபாடுகள்",
    },
    "tr-TR": {
      settings: "Ayarlar",
      tapHint: "Ayrıntılar için bir organa veya etikete dokunun",
      keyHint: "Yalnızca bu cihazda yerel olarak saklanır. Sadece açıldığında veya yenilendiğinde veri çeker.",
      saveAndRefresh: "Kaydet ve Yenile",
      copyQr: "QR Tara",
      reset: "Sıfırla",
      notFetched: "Henüz alınmadı",
      updatedJustNow: "Az önce güncellendi",
      updatedMin: "{n} dk önce güncellendi",
      updatedHr: "{n} sa önce güncellendi",
      addCityPlaceholder: "Şehir, CC (örn. İstanbul, TR)",
      addShort: "Ekle",
      severity: "Şiddet",
      noneDetected: "Tespit edilmedi",
      maxProfiles: "En fazla 2 sağlık profili seçin",
      minProfiles: "En az 1 sağlık profili seçili kalmalı",
      maxPollutants: "En fazla 6 kirletici seçin",
      minPollutants: "En az 1 kirletici seçili kalmalı",
      healthPrefs: "Sağlık ve Kirleticiler",
    },
    "zh-CN": {
      settings: "设置",
      tapHint: "点击任意器官或标签查看详情",
      keyHint: "仅保存在本设备本地。仅在打开应用或手动刷新时获取数据。",
      saveAndRefresh: "保存并刷新",
      copyQr: "扫描二维码",
      reset: "重置",
      notFetched: "尚未获取",
      updatedJustNow: "刚刚更新",
      updatedMin: "{n} 分钟前更新",
      updatedHr: "{n} 小时前更新",
      addCityPlaceholder: "城市, CC（例：Beijing, CN）",
      addShort: "添加",
      severity: "严重程度",
      noneDetected: "未检测到",
      maxProfiles: "最多选择 2 个健康配置",
      minProfiles: "至少保留 1 个健康配置",
      maxPollutants: "最多选择 6 项污染物",
      minPollutants: "至少保留 1 项污染物",
      healthPrefs: "健康与污染物",
    },
  };

  function tm(key) {
    const dict = MOBILE_I18N[state.locale] || MOBILE_I18N["en-GB"];
    return dict[key] || MOBILE_I18N["en-GB"][key] || key;
  }

  function formatTimeAgo(ts) {
    if (!ts) return tm("notFetched");
    const diffSec = Math.max(0, Math.round((Date.now() - ts) / 1000));
    if (diffSec < 60) return tm("updatedJustNow");
    const min = Math.round(diffSec / 60);
    if (min < 60) return tm("updatedMin").replace("{n}", String(min));
    return tm("updatedHr").replace("{n}", String(Math.round(min / 60)));
  }

  function getCityData(cityName) {
    if (state.cache[cityName]) return state.cache[cityName];
    return {
      name: cityName,
      tempC: null,
      uvIndex: 0,
      wxIcon: "🌍",
      condition: state.apiKey ? "Tap refresh in Settings" : "Add API key in Settings",
      tzName: "",
      tzOffsetSec: 0,
      aqi: 0,
      fetchedAt: null,
      components: {},
    };
  }

  function parseCityAndRegion(cityStr) {
    const parts = String(cityStr).split(",").map((s) => s.trim()).filter(Boolean);
    return { city: parts[0] || cityStr, region: parts[1] || "" };
  }

  function ewwTextToEmoji(freeText) {
    const s = String(freeText || "").toLowerCase();
    if (s.includes("thunder") || s.includes("storm")) return "⛈️";
    if (s.includes("snow") || s.includes("sleet") || s.includes("blizzard")) return "❄️";
    if (s.includes("rain") || s.includes("drizzle") || s.includes("shower")) return "🌧️";
    if (s.includes("fog") || s.includes("mist") || s.includes("haze")) return "🌫️";
    if (s.includes("overcast")) return "☁️";
    if (s.includes("cloud")) return "⛅";
    if (s.includes("clear") || s.includes("sun")) return "☀️";
    return "⛅";
  }

  function wmoCodeToEmoji(code) {
    const c = Number(code);
    if (c === 0) return "☀️";
    if (c === 1 || c === 2) return "⛅";
    if (c === 3) return "☁️";
    if (c >= 45 && c <= 48) return "🌫️";
    if (c >= 51 && c <= 67) return "🌧️";
    if (c >= 71 && c <= 77) return "❄️";
    if (c >= 80 && c <= 82) return "🌦️";
    if (c >= 85 && c <= 86) return "🌨️";
    if (c >= 95) return "⛈️";
    return "⛅";
  }

  function degToCompass(deg) {
    if (typeof deg !== "number" || Number.isNaN(deg)) return "";
    const dirs = ["N", "NNE", "NE", "ENE", "E", "ESE", "SE", "SSE", "S", "SSW", "SW", "WSW", "W", "WNW", "NW", "NNW"];
    return dirs[Math.round(((deg % 360) + 360) % 360 / 22.5) % 16];
  }

  function formatUnixTimeInCity(unixSec, tzOffsetSec, tzName) {
    if (!unixSec) return "--:--";
    const d = new Date(Number(unixSec) * 1000);
    if (tzName) {
      try {
        return new Intl.DateTimeFormat("en-GB", {
          timeZone: tzName,
          hour: "2-digit",
          minute: "2-digit",
          hour12: false,
        }).format(d);
      } catch {
        // fall through
      }
    }
    const local = new Date(d.getTime() + (tzOffsetSec || 0) * 1000);
    return `${String(local.getUTCHours()).padStart(2, "0")}:${String(local.getUTCMinutes()).padStart(2, "0")}`;
  }

  function formatDateOffsetInCity(dayOffset, tzOffsetSec, tzName) {
    const d = new Date(Date.now() + dayOffset * 86400 * 1000);
    if (tzName) {
      try {
        const parts = new Intl.DateTimeFormat("en-GB", {
          timeZone: tzName,
          day: "2-digit",
          month: "2-digit",
        }).formatToParts(d);
        const map = {};
        for (const p of parts) map[p.type] = p.value;
        return `${map.day}/${map.month}`;
      } catch {
        // fall through
      }
    }
    const local = new Date(d.getTime() + (tzOffsetSec || 0) * 1000);
    return `${String(local.getUTCDate()).padStart(2, "0")}/${String(local.getUTCMonth() + 1).padStart(2, "0")}`;
  }

  function parseObsOffsetSec(obsTimeLocal) {
    if (!obsTimeLocal) return null;
    const m = String(obsTimeLocal).match(/([+-])(\d{2}):(\d{2})$/);
    if (!m) return null;
    const sign = m[1] === "-" ? -1 : 1;
    return sign * (Number(m[2]) * 3600 + Number(m[3]) * 60);
  }

  async function resolveTimezoneFromCoords(lat, lon) {
    if (typeof lat !== "number" || typeof lon !== "number" || Number.isNaN(lat) || Number.isNaN(lon)) {
      return { tzName: "", tzOffsetSec: 0 };
    }
    try {
      const tzRes = await fetch(
        `https://api.open-meteo.com/v1/forecast?latitude=${lat.toFixed(4)}&longitude=${lon.toFixed(4)}&current=temperature_2m&timezone=auto&forecast_days=1`
      );
      if (tzRes.ok) {
        const tzData = await tzRes.json();
        return {
          tzName: typeof tzData.timezone === "string" ? tzData.timezone : "",
          tzOffsetSec: typeof tzData.utc_offset_seconds === "number" ? tzData.utc_offset_seconds : Math.round(lon / 15) * 3600,
        };
      }
    } catch {
      // fall through
    }
    return { tzName: "", tzOffsetSec: Math.round(lon / 15) * 3600 };
  }

  // Generates a 36-char UUID v4 matching desktop internal/ui-windows/settings.go
  function generateClientReferenceID() {
    if (window.crypto && typeof window.crypto.randomUUID === "function") {
      return window.crypto.randomUUID();
    }
    const bytes = new Uint8Array(16);
    if (window.crypto && typeof window.crypto.getRandomValues === "function") {
      window.crypto.getRandomValues(bytes);
    } else {
      for (let i = 0; i < 16; i++) bytes[i] = Math.floor(Math.random() * 256);
    }
    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;
    const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
    return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
  }

  function startProCheckout(currentInputKey) {
    const trimmed = String(currentInputKey || "").trim();
    const clientRef = trimmed.length === EWW_API_KEY_LEN ? trimmed : generateClientReferenceID();
    state.apiKey = clientRef;
    state.proKeyPending = true;
    saveState();

    // Open Stripe Checkout link with the generated UUID as client_reference_id
    const checkoutURL = STRIPE_PRO_PAYMENT_URL + encodeURIComponent(clientRef);
    window.open(checkoutURL, "_blank", "noopener,noreferrer");

    state.activeIndex = slideIndexFor("settings"); // keep user on Settings slide to see their key & activation notice
    render();
  }

  // --- Anonymous Startup Telemetry (matches desktop internal/telemetry/telemetry.go) ---
  // Sends up to MAX_TELEMETRY_PINGS anonymous startup pings per installation with
  // app_os: "pwa". No install_id, browser name, or personal data is collected.
  async function sendStartupTelemetry() {
    if (state.telemetryOptOut || state.telemetryPingsSent >= MAX_TELEMETRY_PINGS) return;
    const payload = {
      app_version: APP_VERSION,
      app_style: "health",
      app_mode: state.apiKey && state.apiKey.trim() ? "pro" : "free",
      app_os: "pwa",
      app_start: Math.floor(Date.now() / 1000),
    };
    try {
      const res = await fetch(TELEMETRY_ENDPOINT, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      });
      if (res.ok) {
        state.telemetryPingsSent = (state.telemetryPingsSent || 0) + 1;
        saveState();
      }
    } catch {
      // Best-effort only — never block app startup or show errors to users.
    }
  }

  // --- Network fetch via WeatherGateway (Pro) ---
  // Pulls ONLY on app open, foreground resume (>10m), or manual refresh.
  async function fetchCityLive(cityName, apiKey) {
    const { city, region } = parseCityAndRegion(cityName);
    const key = apiKey && apiKey.trim() ? apiKey.trim() : "free";
    const pathCity = region ? `${encodeURIComponent(city)},${encodeURIComponent(region)}` : encodeURIComponent(city);
    const url = `${EWW_BASE_URL}/api/v1/weather-news/key=${encodeURIComponent(key)}/${pathCity}`;

    const res = await fetch(url);
    if (!res.ok) {
      let detail = "";
      try {
        detail = await res.text();
      } catch {
        // ignore
      }
      throw new Error(`EWW API (${res.status})${detail ? `: ${detail.slice(0, 80)}` : ""}`);
    }

    const eww = await res.json();
    const wx = eww.weather || {};
    const pol = eww.pollution || {};
    const temp = wx.Temp !== undefined ? wx.Temp : wx.temp;
    const freeText = wx.FreeText || wx.description || "";
    const uv = wx.UV !== undefined ? Number(wx.UV) : wx.uv !== undefined ? Number(wx.uv) : 0;

    // Use QR-provided IANA timezone first, otherwise resolve from coords
    let tzName = (state.cityTimezones && state.cityTimezones[cityName]) || "";
    let tzOffsetSec = parseObsOffsetSec(eww.obstimelocal);
    if (!tzName && tzOffsetSec === null && typeof eww.lat === "number" && typeof eww.lon === "number") {
      const resolved = await resolveTimezoneFromCoords(eww.lat, eww.lon);
      tzName = resolved.tzName;
      tzOffsetSec = resolved.tzOffsetSec;
    }

    return {
      name: eww.country_code ? `${eww.city_name || city}, ${eww.country_code}` : (eww.city_name || cityName),
      tempC: temp !== undefined ? Number(temp) : null,
      feelsLikeC: wx.feels_like !== undefined ? Number(wx.feels_like) : wx.FeelsLike !== undefined ? Number(wx.FeelsLike) : null,
      humidity: wx.humidity !== undefined ? Number(wx.humidity) : wx.Humidity !== undefined ? Number(wx.Humidity) : null,
      pressure: wx.pressure !== undefined ? Number(wx.pressure) : wx.Pressure !== undefined ? Number(wx.Pressure) : null,
      windSpeedKmh: (wx.wind_speed !== undefined ? Number(wx.wind_speed) : wx.WindSpeed !== undefined ? Number(wx.WindSpeed) : 0) * 3.6,
      windGustKmh: (wx.wind_gust !== undefined ? Number(wx.wind_gust) : wx.WindGust !== undefined ? Number(wx.WindGust) : 0) * 3.6,
      windDir: wx.wind_dir !== undefined ? Number(wx.wind_dir) : wx.WindDir !== undefined ? Number(wx.WindDir) : null,
      dewPointC: wx.dewpt !== undefined ? Number(wx.dewpt) : wx.DewPt !== undefined ? Number(wx.DewPt) : null,
      clouds: wx.clouds !== undefined ? Number(wx.clouds) : wx.Clouds !== undefined ? Number(wx.Clouds) : null,
      visibilityKm: (wx.visibility !== undefined ? Number(wx.visibility) : wx.Visibility !== undefined ? Number(wx.Visibility) : 0) / 1000,
      sunrise: wx.sunrise || wx.Sunrise || 0,
      sunset: wx.sunset || wx.Sunset || 0,
      uvIndex: Number.isFinite(uv) ? uv : 0,
      wxIcon: ewwTextToEmoji(freeText),
      condition: freeText,
      forecast: eww.forecast || null,
      alert: eww.alert || null,
      tzName,
      tzOffsetSec: tzOffsetSec || 0,
      aqi: pol.aqi || 0,
      fetchedAt: Date.now(),
      components: {
        co: pol.co,
        no: pol.no !== undefined && pol.no !== null ? pol.no : 0,
        no2: pol.no2,
        o3: pol.o3,
        so2: pol.so2,
        nh3: pol.nh3,
        pm2_5: pol.pm2_5,
        pm10: pol.pm10,
      },
    };
  }

  function isCityStale(cityName) {
    const cached = state.cache[cityName];
    if (!cached || !cached.fetchedAt) return true;
    return Date.now() - cached.fetchedAt > STALE_MS;
  }

  function isFreeCity(cityName) {
    const { city, region } = parseCityAndRegion(cityName);
    const c = city.toLowerCase();
    const r = region.toUpperCase();
    return (c === "london" && r === "GB") || (c === "new york" && r === "US") || (c === "amsterdam" && r === "NL");
  }

  async function refreshCity(cityName, { force = false, reason = "view" } = {}) {
    if (!cityName) return;
    // When no Pro API key is configured, use "free" internally for the 3 default demo cities
    // while keeping state.apiKey (and the Settings input field) empty.
    const effectiveKey = state.apiKey && state.apiKey.trim() ? state.apiKey.trim() : "free";
    if (effectiveKey === "free" && !isFreeCity(cityName)) {
      if (reason === "manual") {
        showToast("Add your WeatherGateway (Pro) key in Settings");
      }
      return;
    }
    if (fetchingCities.has(cityName)) return;
    if (!force && !isCityStale(cityName)) return;

    fetchingCities.add(cityName);
    isFetching = fetchingCities.size > 0;
    try {
      const data = await fetchCityLive(cityName, effectiveKey);
      state.cache[cityName] = data;
      state.lastFetchedAt = Date.now();
      if (effectiveKey !== "free" && state.proKeyPending) {
        state.proKeyPending = false;
      }
      saveState();
      if (reason === "manual") showToast(`Updated ${data.name || cityName}`);
    } catch (err) {
      showToast(err ? err.message : `Could not load ${cityName}`);
    } finally {
      fetchingCities.delete(cityName);
      isFetching = fetchingCities.size > 0;
      render();
    }
  }

  async function refreshActiveCity(options = {}) {
    const slides = buildSlides();
    const current = slides[state.activeIndex];
    if (!options.force && (!current || (current.type !== "health" && current.type !== "weather"))) {
      return;
    }
    const cityKey = current && current.cityKey ? current.cityKey : state.cities[0];
    await refreshCity(cityKey, options);
  }

  // --- SVG Human Body Illustration ---
  function renderBodySvg(plan, cityIdx) {
    const byId = {};
    for (const z of plan.zones) byId[z.id] = z;

    const zBrain = byId.brain || { level: 0, pollutants: [], name: "Brain & O₂" };
    const zUpper = byId.upper || { level: 0, pollutants: [], name: "Eyes & Airways" };
    const zLungs = byId.lungs || { level: 0, pollutants: [], name: "Lungs & Bronchi" };
    const zHeart = byId.heart || { level: 0, pollutants: [], name: "Heart & Blood" };

    const cBrain = HealthEngine.levelColor(zBrain.level);
    const cUpper = HealthEngine.levelColor(zUpper.level);
    const cLungs = HealthEngine.levelColor(zLungs.level);
    const cHeart = HealthEngine.levelColor(zHeart.level);
    const glowId = `orgGlow-${cityIdx}`;

    const labelLine = (y, targetX, targetY, zone, color) => {
      const textList = zone.pollutants.length > 0 ? zone.pollutants.join(" · ") : "—";
      return `
        <g class="body-zone-hit" data-city="${cityIdx}" data-zone="${zone.id}">
          <circle cx="${targetX}" cy="${targetY}" r="3.5" fill="${color.hex}" />
          <line x1="${targetX}" y1="${targetY}" x2="146" y2="${y}" stroke="${color.hex}" stroke-opacity="0.65" stroke-width="1.3" />
          <circle cx="146" cy="${y}" r="3.2" fill="${color.hex}" />
          <text x="156" y="${y + 4}" fill="#f6f4ff" font-size="14.5" font-weight="700">${escapeHtml(zone.name)}</text>
          <text x="156" y="${y + 21}" fill="${color.text}" font-size="12.5" font-weight="600">${escapeHtml(textList)}</text>
        </g>
      `;
    };

    return `
      <svg class="body-svg" viewBox="0 0 360 242" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Human body air quality impact diagram">
        <defs>
          <filter id="${glowId}" x="-60%" y="-60%" width="220%" height="220%">
            <feGaussianBlur stdDeviation="5" result="blur" />
            <feMerge>
              <feMergeNode in="blur" />
              <feMergeNode in="SourceGraphic" />
            </feMerge>
          </filter>
        </defs>
        <g stroke="#9ca3af" stroke-opacity="0.72" stroke-width="1.6" fill="rgba(148, 163, 184, 0.14)" stroke-linejoin="round">
          <circle cx="62" cy="40" r="22" />
          <rect x="53" y="61" width="18" height="14" rx="5" />
          <path d="M26,77 Q26,71 34,71 L90,71 Q98,71 98,77 L110,148 Q111,155 103,155 Q96,155 94,148 L88,104 L88,162 Q88,169 81,169 L43,169 Q36,169 36,162 L36,104 L30,148 Q28,155 21,155 Q13,155 14,148 Z" />
          <rect x="37" y="168" width="21" height="62" rx="4" />
          <rect x="66" y="168" width="21" height="62" rx="4" />
        </g>
        <ellipse cx="62" cy="40" rx="16" ry="12" fill="${cBrain.hex}" opacity="0.22" filter="url(#${glowId})" />
        <ellipse cx="62" cy="116" rx="26" ry="28" fill="${cLungs.hex}" opacity="0.25" filter="url(#${glowId})" />
        <circle cx="69" cy="127" r="10" fill="${cHeart.hex}" opacity="0.26" filter="url(#${glowId})" />
        <g class="body-zone-hit" data-city="${cityIdx}" data-zone="brain">
          <ellipse cx="55" cy="39" rx="7" ry="6" fill="${cBrain.hex}" fill-opacity="0.55" stroke="${cBrain.text}" stroke-width="1" />
          <ellipse cx="69" cy="39" rx="7" ry="6" fill="${cBrain.hex}" fill-opacity="0.55" stroke="${cBrain.text}" stroke-width="1" />
        </g>
        <g class="body-zone-hit" data-city="${cityIdx}" data-zone="upper">
          <line x1="62" y1="61" x2="62" y2="96" stroke="${cUpper.hex}" stroke-width="4.2" stroke-linecap="round" opacity="0.92" />
        </g>
        <g class="body-zone-hit" data-city="${cityIdx}" data-zone="lungs">
          <path d="M58,91 C46,93 40,108 41,126 C42,139 49,144 57,138 C59,136 59,106 58,91 Z" fill="${cLungs.hex}" fill-opacity="0.72" stroke="${cLungs.text}" stroke-width="0.9" />
          <path d="M66,91 C78,93 84,108 83,126 C82,139 75,144 67,138 C65,136 65,106 66,91 Z" fill="${cLungs.hex}" fill-opacity="0.72" stroke="${cLungs.text}" stroke-width="0.9" />
        </g>
        <g class="body-zone-hit" data-city="${cityIdx}" data-zone="heart">
          <path d="M69,136 C69,136 60,130 60,124 C60,120 63,118 66,118 C67.7,118 69,119.5 69,120.5 C69,119.5 70.3,118 72,118 C75,118 78,120 78,124 C78,130 69,136 69,136 Z" fill="${cHeart.hex}" stroke="#ffffff" stroke-width="1.4" />
        </g>
        ${labelLine(44, 76, 39, zBrain, cBrain)}
        ${labelLine(96, 65, 76, zUpper, cUpper)}
        ${labelLine(148, 82, 118, zLungs, cLungs)}
        ${labelLine(200, 75, 130, zHeart, cHeart)}
      </svg>
    `;
  }

  // --- Health & Pollutants Preferences Slide ---
  function renderHealthPrefsSlide(slideIdx) {
    const profileToggles = Object.entries(HealthEngine.PROFILE_META)
      .map(([id, meta]) => {
        const isChecked = draftProfiles.includes(id);
        const atMax = draftProfiles.length >= 2 && !isChecked;
        const checked = isChecked ? "checked" : "";
        const disabled = atMax ? "disabled" : "";
        const dimStyle = atMax ? 'style="opacity:0.45;cursor:not-allowed;"' : "";
        const label = tr(`settings.pollution.profile.${id}`, meta.label);
        return `
          <label class="toggle-chip" ${dimStyle}>
            <input type="checkbox" data-profile="${id}" ${checked} ${disabled} />
            <span>${meta.icon} ${escapeHtml(label)}</span>
          </label>`;
      })
      .join("");

    const pollutantToggles = HealthEngine.POLLUTANT_ORDER.map((id) => {
      const meta = HealthEngine.POLLUTANT_INFO[id];
      const isChecked = draftPollutants.includes(id);
      const atMax = draftPollutants.length >= 6 && !isChecked;
      const checked = isChecked ? "checked" : "";
      const disabled = atMax ? "disabled" : "";
      const dimStyle = atMax ? 'style="opacity:0.45;cursor:not-allowed;"' : "";
      return `
        <label class="toggle-chip" ${dimStyle}>
          <input type="checkbox" data-pollutant="${id}" ${checked} ${disabled} />
          <span>${escapeHtml(meta.symbol)}</span>
        </label>`;
    }).join("");

    const proActive = isProMode();
    const forecastChecked = proActive && state.includeWeatherForecast ? "checked" : "";
    const forecastDisabled = proActive ? "" : "disabled";
    const forecastDim = proActive ? "" : 'style="opacity:0.5;cursor:not-allowed;"';

    return `
      <section class="city-slide" data-index="${slideIdx}" aria-label="${escapeHtml(tm("healthPrefs"))}">
        <article class="health-card settings-card">
          <div class="settings-card-header">
            <h1>${escapeHtml(tm("healthPrefs"))}</h1>
          </div>

          <div class="settings-fields">
            <div class="form-group">
              <label>${escapeHtml(tr("health.section.profiles", "Health Profiles"))} <span class="muted">(${draftProfiles.length}/2)</span></label>
              <div class="profile-toggles" id="profileToggles">${profileToggles}</div>
            </div>

            <div class="form-group">
              <label>${escapeHtml(tr("health.section.pollutants", "Air Quality & Pollutants"))} <span class="muted">(${draftPollutants.length}/6)</span></label>
              <div class="profile-toggles" id="pollutantToggles" style="grid-template-columns:repeat(3, minmax(0, 1fr));">${pollutantToggles}</div>
            </div>

            <div class="form-group">
              <label>${escapeHtml(tr("pollution.ticker.title.tomorrow", "Tomorrow's Forecast"))}<span class="pro-tag-inline">Pro</span></label>
              <label class="toggle-chip" ${forecastDim}>
                <input type="checkbox" id="includeForecastInput" ${forecastChecked} ${forecastDisabled} />
                <span>${escapeHtml(tm("includeForecast"))}</span>
              </label>
            </div>
          </div>
        </article>
      </section>
    `;
  }

  function bindHealthPrefsHandlers() {
    const profileTogglesEl = document.getElementById("profileToggles");
    const pollutantTogglesEl = document.getElementById("pollutantToggles");
    const includeForecastInput = document.getElementById("includeForecastInput");

    if (includeForecastInput) {
      includeForecastInput.addEventListener("change", () => {
        if (!isProMode()) {
          includeForecastInput.checked = false;
          return;
        }
        state.includeWeatherForecast = Boolean(includeForecastInput.checked);
        saveState();
        state.activeIndex = slideIndexFor("healthPrefs");
        render();
      });
    }

    if (profileTogglesEl) {
      profileTogglesEl.querySelectorAll("[data-profile]").forEach((input) => {
        input.addEventListener("change", () => {
          const id = input.dataset.profile;
          if (input.checked) {
            if (draftProfiles.length >= 2) {
              input.checked = false;
              showToast(tm("maxProfiles"));
              return;
            }
            if (!draftProfiles.includes(id)) draftProfiles.push(id);
          } else {
            if (draftProfiles.length <= 1) {
              input.checked = true;
              showToast(tm("minProfiles"));
              return;
            }
            draftProfiles = draftProfiles.filter((p) => p !== id);
          }
          state.profiles = [...draftProfiles];
          saveState();
          state.activeIndex = slideIndexFor("healthPrefs");
          render();
        });
      });
    }

    if (pollutantTogglesEl) {
      pollutantTogglesEl.querySelectorAll("[data-pollutant]").forEach((input) => {
        input.addEventListener("change", () => {
          const id = input.dataset.pollutant;
          if (input.checked) {
            if (draftPollutants.length >= 6) {
              input.checked = false;
              showToast(tm("maxPollutants"));
              return;
            }
            if (!draftPollutants.includes(id)) draftPollutants.push(id);
          } else {
            if (draftPollutants.length <= 1) {
              input.checked = true;
              showToast(tm("minPollutants"));
              return;
            }
            draftPollutants = draftPollutants.filter((p) => p !== id);
          }
          state.pollutants = [...draftPollutants];
          saveState();
          state.activeIndex = slideIndexFor("healthPrefs");
          render();
        });
      });
    }
  }

  // --- Settings Slide (last swipeable page) ---
  function renderSettingsSlide(settingsIdx) {
    const langOptions = SUPPORTED_LOCALES.map(
      (l) => `<option value="${l.code}" ${state.locale === l.code ? "selected" : ""}>${escapeHtml(l.label)}</option>`
    ).join("");

    const showActivationBox = Boolean(state.apiKey && state.proKeyPending);
    const maskedKey = "••••••••-••••-••••-••••-••••••••••••";
    const eyeOpenSvg =
      '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-7 11-7 11 7 11 7-4 7-11 7-11-7-11-7z"/><circle cx="12" cy="12" r="3"/></svg>';
    const activationHtml = showActivationBox
      ? `
        <div class="pro-activation-box" id="proActivationBox">
          <div class="pro-activation-title">${escapeHtml(tr("settings.provider.apiKeyActivation.title", "Your Pro API Key"))}</div>
          <div class="pro-activation-key-row">
            <div class="pro-activation-key masked" id="proActivationKey" data-revealed="false">${maskedKey}</div>
            <button class="icon-btn small" id="toggleProKeyVisBtn" type="button" aria-label="Show API key" aria-pressed="false">${eyeOpenSvg}</button>
          </div>
          <p class="hint">${escapeHtml(tr("settings.provider.apiKeyActivation.message", "Keep this key safe. It is, or will be, activated once your subscription is confirmed and will be disabled if the subscription is cancelled."))}</p>
        </div>`
      : "";

    const removeLabel = tr("settings.locations.removeBtn", "Remove");
    const cityChips = draftCities
      .map(
        (city, idx) => `
        <div class="city-chip">
          <span>${escapeHtml(city)}</span>
          ${draftCities.length > 1 ? `<button type="button" data-remove-city="${idx}" aria-label="${escapeHtml(removeLabel)} ${escapeHtml(city)}">✕</button>` : ""}
        </div>`
      )
      .join("");

    return `
      <section class="city-slide" data-index="${settingsIdx}" aria-label="${escapeHtml(tm("settings"))}">
        <article class="health-card settings-card">
          <div class="settings-card-header">
            <h1>${escapeHtml(tm("settings"))}</h1>
            <span class="settings-status">${escapeHtml(formatTimeAgo(state.lastFetchedAt))}</span>
          </div>

          <div class="settings-fields">
            <div class="form-group">
              <label for="apiKeyInput">WeatherGateway (Pro) ${escapeHtml(tr("settings.provider.apiKeyLabel", "API Key"))} <span class="muted">(UUID)</span></label>
              <input id="apiKeyInput" type="password" autocomplete="off" value="${escapeHtml(state.apiKey)}" placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" />
              <p class="hint">${escapeHtml(tm("keyHint"))}</p>
              <button class="btn pro-btn" id="getProKeyBtn" type="button">${escapeHtml(tr("settings.locations.demoBanner.proBtn", "⚡ Get an Instant Pro Key ($1.99/mo)"))}</button>
              ${activationHtml}
            </div>

            <div class="form-row">
              <div class="form-group">
                <label for="langSelect">${escapeHtml(tr("settings.language.title", "Language"))}</label>
                <select id="langSelect">${langOptions}</select>
              </div>
              <div class="form-group">
                <label for="unitSelect">${escapeHtml(tr("settings.temperature.title", "Temperature Unit"))}</label>
                <select id="unitSelect">
                  <option value="C" ${state.unit === "C" ? "selected" : ""}>${escapeHtml(tr("settings.temperature.celsius", "°C (Celsius)"))}</option>
                  <option value="F" ${state.unit === "F" ? "selected" : ""}>${escapeHtml(tr("settings.temperature.fahrenheit", "°F (Fahrenheit)"))}</option>
                </select>
              </div>
            </div>

            <div class="form-group">
              <label>${escapeHtml(tr("settings.locations.savedTitle", "Saved Cities"))}</label>
              <div class="city-list" id="cityList">${cityChips}</div>
              <div class="add-city-row">
                <input id="newCityInput" type="text" placeholder="${escapeHtml(tm("addCityPlaceholder"))}" />
                <button class="btn btn-secondary" id="addCityBtn" type="button">${escapeHtml(tm("addShort"))}</button>
              </div>
            </div>

            <div class="btn-row">
              <button class="btn btn-primary" style="flex:1" id="saveSettingsBtn" type="button">${escapeHtml(tm("saveAndRefresh"))}</button>
              <button class="btn btn-secondary" id="refreshNowBtn" type="button" aria-label="${escapeHtml(tr("tray.refresh", "Refresh"))}" ${isFetching ? "disabled" : ""}>${isFetching ? "…" : "↻"}</button>
            </div>

            <div class="btn-row">
              <button class="btn btn-secondary" style="flex:1" id="copyCfgBtn" type="button">${escapeHtml(tm("copyQr"))}</button>
              <button class="btn btn-danger" id="resetBtn" type="button">${escapeHtml(tm("reset"))}</button>
            </div>

            <div class="form-group">
              <label>${escapeHtml(tr("settings.about.telemetry.title", "Anonymous Telemetry"))}</label>
              <label class="toggle-chip">
                <input type="checkbox" id="telemetryOptOutInput" ${state.telemetryOptOut ? "checked" : ""} />
                <span>${escapeHtml(tr("settings.about.telemetry.optOut", "Opt out of anonymous usage telemetry"))}</span>
              </label>
              <p class="hint">${escapeHtml(tr("settings.about.telemetry.description", "Sends up to 5 anonymous pings per installation to guide updates. No IP addresses, device IDs, or personal data are collected. Opt out anytime."))}</p>
            </div>
          </div>
        </article>
      </section>
    `;
  }

  function bindSettingsHandlers() {
    const apiKeyInput = document.getElementById("apiKeyInput");
    const langSelect = document.getElementById("langSelect");
    const unitSelect = document.getElementById("unitSelect");
    const cityListEl = document.getElementById("cityList");
    const newCityInput = document.getElementById("newCityInput");
    const addCityBtn = document.getElementById("addCityBtn");
    const saveSettingsBtn = document.getElementById("saveSettingsBtn");
    const refreshNowBtn = document.getElementById("refreshNowBtn");
    const copyCfgBtn = document.getElementById("copyCfgBtn");
    const resetBtn = document.getElementById("resetBtn");
    const getProKeyBtn = document.getElementById("getProKeyBtn");
    const toggleProKeyVisBtn = document.getElementById("toggleProKeyVisBtn");
    const proActivationKeyEl = document.getElementById("proActivationKey");
    const telemetryOptOutInput = document.getElementById("telemetryOptOutInput");
    if (!saveSettingsBtn) return;

    if (toggleProKeyVisBtn && proActivationKeyEl) {
      const eyeOpenSvg =
        '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-7 11-7 11 7 11 7-4 7-11 7-11-7-11-7z"/><circle cx="12" cy="12" r="3"/></svg>';
      const eyeOffSvg =
        '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17.94 17.94A10.94 10.94 0 0 1 12 19c-7 0-11-7-11-7a21.8 21.8 0 0 1 5.06-5.94"/><path d="M9.9 4.24A10.94 10.94 0 0 1 12 4c7 0 11 7 11 7a21.8 21.8 0 0 1-3.17 4.49"/><path d="M1 1l22 22"/></svg>';
      toggleProKeyVisBtn.addEventListener("click", () => {
        const revealed = proActivationKeyEl.dataset.revealed === "true";
        const nextRevealed = !revealed;
        proActivationKeyEl.dataset.revealed = String(nextRevealed);
        proActivationKeyEl.classList.toggle("masked", !nextRevealed);
        proActivationKeyEl.textContent = nextRevealed ? state.apiKey : "••••••••-••••-••••-••••-••••••••••••";
        toggleProKeyVisBtn.innerHTML = nextRevealed ? eyeOffSvg : eyeOpenSvg;
        toggleProKeyVisBtn.setAttribute("aria-label", nextRevealed ? "Hide API key" : "Show API key");
        toggleProKeyVisBtn.setAttribute("aria-pressed", String(nextRevealed));
      });
    }

    if (getProKeyBtn) {
      getProKeyBtn.addEventListener("click", () => {
        startProCheckout(apiKeyInput.value);
      });
    }

    if (telemetryOptOutInput) {
      telemetryOptOutInput.addEventListener("change", () => {
        state.telemetryOptOut = Boolean(telemetryOptOutInput.checked);
        saveState();
      });
    }

    // Live-translate Settings slide immediately when language changes
    langSelect.addEventListener("change", async () => {
      const nextLocale = LOCALE_CODES.includes(langSelect.value) ? langSelect.value : "en-GB";
      state.locale = nextLocale;
      state.apiKey = apiKeyInput.value.trim();
      state.unit = unitSelect.value === "F" ? "F" : "C";
      saveState();
      await loadLocale(nextLocale);
      state.activeIndex = slideIndexFor("settings"); // keep user on Settings slide
      render();
    });

    // Live-apply temperature unit (°C / °F) immediately across all city cards
    unitSelect.addEventListener("change", () => {
      state.unit = unitSelect.value === "F" ? "F" : "C";
      state.apiKey = apiKeyInput.value.trim();
      saveState();
      state.activeIndex = slideIndexFor("settings"); // keep user on Settings slide
      render();
    });

    const refreshCityChips = () => {
      const showActivationBox = Boolean(state.apiKey && state.proKeyPending);
    const maskedKey = "••••••••-••••-••••-••••-••••••••••••";
    const eyeOpenSvg =
      '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-7 11-7 11 7 11 7-4 7-11 7-11-7-11-7z"/><circle cx="12" cy="12" r="3"/></svg>';
    const activationHtml = showActivationBox
      ? `
        <div class="pro-activation-box" id="proActivationBox">
          <div class="pro-activation-title">${escapeHtml(tr("settings.provider.apiKeyActivation.title", "Your Pro API Key"))}</div>
          <div class="pro-activation-key-row">
            <div class="pro-activation-key masked" id="proActivationKey" data-revealed="false">${maskedKey}</div>
            <button class="icon-btn small" id="toggleProKeyVisBtn" type="button" aria-label="Show API key" aria-pressed="false">${eyeOpenSvg}</button>
          </div>
          <p class="hint">${escapeHtml(tr("settings.provider.apiKeyActivation.message", "Keep this key safe. It is, or will be, activated once your subscription is confirmed and will be disabled if the subscription is cancelled."))}</p>
        </div>`
      : "";

    const removeLabel = tr("settings.locations.removeBtn", "Remove");
      cityListEl.innerHTML = draftCities
        .map(
          (city, idx) => `
          <div class="city-chip">
            <span>${escapeHtml(city)}</span>
            ${draftCities.length > 1 ? `<button type="button" data-remove-city="${idx}" aria-label="${escapeHtml(removeLabel)} ${escapeHtml(city)}">✕</button>` : ""}
          </div>`
        )
        .join("");
      cityListEl.querySelectorAll("[data-remove-city]").forEach((btn) => {
        btn.addEventListener("click", () => {
          draftCities.splice(Number(btn.dataset.removeCity), 1);
          refreshCityChips();
        });
      });
    };

    cityListEl.querySelectorAll("[data-remove-city]").forEach((btn) => {
      btn.addEventListener("click", () => {
        draftCities.splice(Number(btn.dataset.removeCity), 1);
        refreshCityChips();
      });
    });

    addCityBtn.addEventListener("click", () => {
      const val = newCityInput.value.trim();
      if (!val) return;
      if (!draftCities.some((c) => c.toLowerCase() === val.toLowerCase())) {
        draftCities.push(val);
        refreshCityChips();
      }
      newCityInput.value = "";
    });

    newCityInput.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        addCityBtn.click();
      }
    });

    saveSettingsBtn.addEventListener("click", async () => {
      if (draftCities.length === 0) {
        showToast("Keep at least one city");
        return;
      }
      const prevLocale = state.locale;
      state.apiKey = apiKeyInput.value.trim();
      state.locale = LOCALE_CODES.includes(langSelect.value) ? langSelect.value : "en-GB";
      state.unit = unitSelect.value === "F" ? "F" : "C";
      state.cities = [...draftCities];
      state.activeIndex = 0;
      saveState();

      if (state.locale !== prevLocale) {
        await loadLocale(state.locale);
      }
      render();
      refreshActiveCity({ force: true, reason: "manual" });
    });

    refreshNowBtn.addEventListener("click", () => refreshActiveCity({ force: true, reason: "manual" }));

    copyCfgBtn.addEventListener("click", () => {
      openQrModal();
    });

    resetBtn.addEventListener("click", () => {
      localStorage.removeItem(STORAGE_KEY);
      state = structuredClone(DEFAULT_STATE);
      draftCities = [...state.cities];
      draftProfiles = [...state.profiles];
      draftPollutants = [...state.pollutants];
      render();
      showToast("Local data cleared");
      refreshActiveCity({ force: true, reason: "open" });
    });
  }

  function renderPagePills(cityIdx, activeType) {
    if (!showWeatherPages()) return "";
    const healthIdx = slideIndexFor("health", cityIdx);
    const weatherIdx = slideIndexFor("weather", cityIdx);
    return `
      <div class="page-pills">
        <button class="page-pill ${activeType === "health" ? "active" : ""}" type="button" data-jump="${healthIdx}">${escapeHtml(tm("healthTab"))}</button>
        <button class="page-pill ${activeType === "weather" ? "active" : ""}" type="button" data-jump="${weatherIdx}">${escapeHtml(tm("weatherTab"))}</button>
      </div>
    `;
  }

  function renderWeatherSlide(slideIdx, cityKey, cityIdx) {
    const data = getCityData(cityKey);
    const clock = formatCityClock(data.tzOffsetSec, data.tzName);
    const fc = data.forecast || {};
    const al = data.alert;
    const windDir = degToCompass(data.windDir);
    const windVal = typeof data.windSpeedKmh === "number" ? `${data.windSpeedKmh.toFixed(1)} km/h${windDir ? " " + windDir : ""}` : "--";
    const sunriseText = formatUnixTimeInCity(data.sunrise, data.tzOffsetSec, data.tzName);
    const sunsetText = formatUnixTimeInCity(data.sunset, data.tzOffsetSec, data.tzName);
    const humidityText = data.humidity !== null && data.humidity !== undefined ? `${Math.round(data.humidity)}%` : "--";
    const cloudsText = data.clouds !== null && data.clouds !== undefined ? `${Math.round(data.clouds)}%` : "--";
    const visText = typeof data.visibilityKm === "number" && data.visibilityKm > 0 ? `${data.visibilityKm.toFixed(1)} km` : "--";
    const pressureText = data.pressure !== null && data.pressure !== undefined ? `${Math.round(data.pressure)} hPa` : "--";
    const dewText = data.dewPointC !== null && data.dewPointC !== undefined ? formatTemp(data.dewPointC) : "--";
    const feelsText = data.feelsLikeC !== null && data.feelsLikeC !== undefined ? formatTemp(data.feelsLikeC) : "--";
    const condText = data.condition ? data.condition.charAt(0).toUpperCase() + data.condition.slice(1) : "";

    const alertHtml =
      al && al.event
        ? `<div class="wx-alert-banner"><strong>⚠ ${escapeHtml(al.event)}</strong>${escapeHtml(al.description ? al.description.slice(0, 140) : al.sender || "")}</div>`
        : "";

    const tmwIcon = wmoCodeToEmoji(fc.tomorrow_weather_code);
    const tmwMax = fc.tomorrow_temp_max !== undefined && fc.tomorrow_temp_max !== null ? formatTemp(fc.tomorrow_temp_max) : "--";
    const tmwMin = fc.tomorrow_temp_min !== undefined && fc.tomorrow_temp_min !== null ? formatTemp(fc.tomorrow_temp_min) : "--";
    const tmwProb = fc.tomorrow_precip_prob_max !== undefined && fc.tomorrow_precip_prob_max !== null ? `${Math.round(fc.tomorrow_precip_prob_max)}%` : "--";
    const tmwRainSum = typeof fc.tomorrow_precip_sum_mm === "number" ? `${fc.tomorrow_precip_sum_mm.toFixed(1)} mm` : "--";
    const tmwGust = typeof fc.tomorrow_gust_max === "number" ? `${Math.round(fc.tomorrow_gust_max * 3.6)} km/h` : "--";
    const tmwUv = typeof fc.tomorrow_uv_max === "number" ? fc.tomorrow_uv_max.toFixed(1) : "--";
    const tmwSummary = fc.tomorrow_summary || "";
    const tmwDate = formatDateOffsetInCity(1, data.tzOffsetSec, data.tzName);

    const tomorrowSummaryLine = `${tr("pollution.ticker.title.tomorrow", "Tomorrow")}: ${tmwMax} / ${tmwMin} · 💧 ${tmwProb}`;

    return `
      <section class="city-slide" data-index="${slideIdx}" aria-label="${escapeHtml(data.name || cityKey)} weather forecast">
        <article class="health-card">
          <div class="card-header">
            <div class="city-meta">
              <h1 class="city-name">${escapeHtml(data.name || cityKey)}</h1>
              <div class="city-clock">
                <span class="city-time" data-tz="${data.tzOffsetSec || 0}" data-tz-name="${escapeHtml(data.tzName || "")}">${clock.time}</span>
                <span class="city-date" data-tz-date="${data.tzOffsetSec || 0}" data-tz-name="${escapeHtml(data.tzName || "")}">${clock.date}</span>
              </div>
            </div>
            <div class="header-right">
              ${renderPagePills(cityIdx, "weather")}
            </div>
          </div>

          <div class="wx-hero">
            <div class="wx-hero-main">
              <span class="wx-hero-icon" aria-hidden="true">${data.wxIcon || "⛅"}</span>
              <span class="wx-hero-temp">${formatTemp(data.tempC)}</span>
            </div>
            <div class="wx-hero-sub">${escapeHtml(tr("weather.feelsLike", "Feels Like"))} ${feelsText}${condText ? ` · ${escapeHtml(condText)}` : ""}</div>
          </div>

          ${alertHtml}

          <div>
            <h2 class="section-title">${escapeHtml(tm("tomorrowOutlook"))} · ${tmwDate}</h2>
            <div class="wx-grid">
              <div class="wx-tile">
                <span class="wx-tile-label">🌡 ${escapeHtml(tm("tomorrowHigh"))}</span>
                <span class="wx-tile-val">${tmwMax}</span>
              </div>
              <div class="wx-tile">
                <span class="wx-tile-label">❄ ${escapeHtml(tm("tomorrowLow"))}</span>
                <span class="wx-tile-val">${tmwMin}</span>
              </div>
              <div class="wx-tile">
                <span class="wx-tile-label">☀ UV</span>
                <span class="wx-tile-val">${tmwUv}</span>
              </div>
              <div class="wx-tile">
                <span class="wx-tile-label">🌧 ${escapeHtml(tm("rainChance"))}</span>
                <span class="wx-tile-val">${tmwProb}</span>
              </div>
              <div class="wx-tile">
                <span class="wx-tile-label">💧 ${escapeHtml(tm("rainTotal"))}</span>
                <span class="wx-tile-val">${tmwRainSum}</span>
              </div>
              <div class="wx-tile">
                <span class="wx-tile-label">💨 ${escapeHtml(tr("weather.windGust", "Wind Gust"))}</span>
                <span class="wx-tile-val" style="font-size:11.5px;">${tmwGust}</span>
              </div>
            </div>
            <div class="wx-meta-strip">
              🌅 ${escapeHtml(tr("weather.sunrise", "Sunrise"))} ${sunriseText} · 🌇 ${escapeHtml(tr("weather.sunset", "Sunset"))} ${sunsetText}
            </div>
          </div>

          <div>
            <h2 class="section-title">${escapeHtml(tr("pollution.ticker.title.tomorrow", "Tomorrow's Forecast"))} · ${tmwDate}</h2>
            <div class="wx-tomorrow-card">
              <div class="wx-tomorrow-top">
                <div class="wx-tomorrow-temps">
                  <span aria-hidden="true">${tmwIcon}</span>
                  <span>${tmwMax} / ${tmwMin}</span>
                </div>
                <span class="wx-tomorrow-rain">🌧 ${tmwProb}${tmwRainSum !== "--" ? ` · ${tmwRainSum}` : ""}</span>
              </div>
              ${tmwSummary ? `<p class="wx-tomorrow-summary">${escapeHtml(tmwSummary)}</p>` : ""}
              <div class="wx-tomorrow-meta">💨 ${escapeHtml(tr("weather.windGust", "Wind Gust"))}: ${tmwGust} · ☀ Max UV: ${tmwUv}</div>
            </div>
          </div>

          <div class="summary-bar" style="border-color:rgba(56,189,248,0.28);background:rgba(56,189,248,0.08);">
            <span class="dot" style="background:#38bdf8;"></span>
            <span>${escapeHtml(tomorrowSummaryLine)}</span>
          </div>
        </article>
      </section>
    `;
  }

  // --- Main Render ---
  function render() {
    currentPlans = [];
    const slides = buildSlides();
    const slidesHtml = slides
      .map((s, slideIdx) => {
        if (s.type === "healthPrefs") return renderHealthPrefsSlide(slideIdx);
        if (s.type === "settings") return renderSettingsSlide(slideIdx);
        if (s.type === "weather") return renderWeatherSlide(slideIdx, s.cityKey, s.cityIdx);

        const cityKey = s.cityKey;
        const idx = s.cityIdx;
        const data = getCityData(cityKey);
        const plan = HealthEngine.planHealthBody(data, state.profiles, tr, state.pollutants);
        currentPlans[idx] = { city: data.name || cityKey, plan };

        const clock = formatCityClock(data.tzOffsetSec, data.tzName);
        const aqiCol = HealthEngine.levelColor(plan.overallLevel);
        const aqiText = plan.overallLevel > 0 ? `AQI ${plan.overallLevel} · ${plan.overallLabel}` : "AQI --";
        const uvText = `☀ UV ${plan.uvIndex.toFixed(1)}`;
        const sumCol = HealthEngine.levelColor(plan.overallLevel);

        const pollutantsHtml =
          plan.pollutants.length > 0
            ? plan.pollutants
                .map((p) => {
                  const c = HealthEngine.levelColor(p.level);
                  const pct = Math.max(12, Math.min(100, (p.level / 5) * 100));
                  return `
                    <div class="pollutant-tile" style="border-color:${p.level >= 3 ? c.border : "var(--surface-border)"};background:${p.level >= 3 ? c.soft : "var(--surface)"};">
                      <div class="pollutant-top">
                        <span class="pollutant-symbol-wrap">
                          <span class="dot" style="background:${c.hex};"></span>
                          <span class="pollutant-symbol">${escapeHtml(p.symbol)}</span>
                        </span>
                        <span class="pollutant-val">${escapeHtml(p.valueText)}</span>
                      </div>
                      <div class="pollutant-bottom">
                        <span class="pollutant-target" style="color:${c.text};">${escapeHtml(p.targets)}</span>
                        <div class="meter">
                          <div class="meter-fill" style="width:${pct}%;background:${c.hex};"></div>
                        </div>
                      </div>
                    </div>
                  `;
                })
                .join("")
            : `<div class="pollutant-tile" style="grid-column:span 2;text-align:center;color:var(--text-muted);font-size:12px;">${escapeHtml(plan.labels.noPollutants)}</div>`;

        const profilesHtml = plan.profiles
          .map((prof) => {
            const c = HealthEngine.levelColor(prof.level);
            const border = prof.isAlert ? c.border : "var(--surface-border)";
            const bg = prof.isAlert ? c.soft : "var(--surface)";
            const tagColor = prof.isAlert ? c.text : "#d8d2ee";
            const tagBg = prof.isAlert ? "rgba(0,0,0,0.22)" : "rgba(255,255,255,0.08)";
            return `
              <div class="profile-card" style="border-color:${border};background:${bg};">
                <div class="profile-head">
                  <span class="profile-title">${prof.icon} ${escapeHtml(prof.label)}</span>
                  <span class="profile-tag" style="color:${tagColor};background:${tagBg};border-color:${border};">${escapeHtml(prof.statusTag)}</span>
                </div>
                <p class="profile-guidance">${escapeHtml(prof.guidance)}</p>
              </div>
            `;
          })
          .join("");

        return `
          <section class="city-slide" data-index="${slideIdx}" aria-label="${escapeHtml(data.name || cityKey)} health overview">
            <article class="health-card">
              <div class="card-header">
                <div class="city-meta">
                  <h1 class="city-name">${escapeHtml(data.name || cityKey)}</h1>
                  <div class="city-clock">
                    <span class="city-time" data-tz="${data.tzOffsetSec || 0}" data-tz-name="${escapeHtml(data.tzName || "")}">${clock.time}</span>
                    <span class="city-date" data-tz-date="${data.tzOffsetSec || 0}" data-tz-name="${escapeHtml(data.tzName || "")}">${clock.date}</span>
                  </div>
                </div>
                <div class="header-right">
                  ${renderPagePills(idx, "health")}
                  <div class="temp-row">
                    <span class="wx-icon" aria-hidden="true">${data.wxIcon || "⛅"}</span>
                    <span class="temp-val">${formatTemp(data.tempC)}</span>
                  </div>
                  <div class="badge-row">
                    <span class="badge badge-uv">${uvText}</span>
                    <span class="badge badge-aqi" style="background:${aqiCol.soft};color:${aqiCol.text};border-color:${aqiCol.border};">${escapeHtml(aqiText)}</span>
                  </div>
                </div>
              </div>

              <div class="body-panel">
                ${renderBodySvg(plan, idx)}
                <div class="body-tap-hint">${escapeHtml(tm("tapHint"))}</div>
              </div>

              <div>
                <h2 class="section-title">${escapeHtml(plan.labels.pollutantsTitle)}</h2>
                <div class="pollutant-grid">${pollutantsHtml}</div>
              </div>

              <div>
                <h2 class="section-title">${escapeHtml(plan.labels.profilesTitle)}</h2>
                <div class="profiles-list">${profilesHtml}</div>
              </div>

              <div class="summary-bar" style="border-color:${plan.overallLevel >= 3 ? sumCol.border : "var(--surface-border)"};background:${plan.overallLevel >= 3 ? sumCol.soft : "rgba(255,255,255,0.04)"};">
                <span class="dot" style="background:${sumCol.hex};"></span>
                <span>${escapeHtml(plan.summaryNote)}</span>
              </div>
            </article>
          </section>
        `;
      })
      .join("");

    pagerEl.innerHTML = slidesHtml;
    renderDots(slides);
    bindZoneTaps();
    bindHealthPrefsHandlers();
    bindSettingsHandlers();
    pagerEl.querySelectorAll("[data-jump]").forEach((btn) => {
      btn.addEventListener("click", () => goToSlide(Number(btn.dataset.jump)));
    });

    const maxIdx = slides.length - 1;
    state.activeIndex = Math.max(0, Math.min(maxIdx, state.activeIndex));
    requestAnimationFrame(() => {
      pagerEl.scrollTo({ left: state.activeIndex * pagerEl.clientWidth, behavior: "instant" });
      updateActiveDot();
    });
  }

  function renderDots(slides) {
    const list = slides || buildSlides();
    dotsEl.innerHTML = list
      .map((s, idx) => {
        const active = idx === state.activeIndex ? "active" : "";
        if (s.type === "healthPrefs") {
          return `<button class="dot-btn dot-settings ${active}" type="button" role="tab" aria-label="${escapeHtml(tm("healthPrefs"))}" data-dot="${idx}">♥</button>`;
        }
        if (s.type === "settings") {
          return `<button class="dot-btn dot-settings ${active}" type="button" role="tab" aria-label="${escapeHtml(tm("settings"))}" data-dot="${idx}">⚙</button>`;
        }
        return `<button class="dot-btn ${active}" type="button" role="tab" aria-label="Show ${escapeHtml(s.cityKey)}" data-dot="${idx}"></button>`;
      })
      .join("");

    dotsEl.querySelectorAll("[data-dot]").forEach((btn) => {
      btn.addEventListener("click", () => goToSlide(Number(btn.dataset.dot)));
    });
  }

  function updateActiveDot() {
    dotsEl.querySelectorAll("[data-dot]").forEach((btn, idx) => {
      btn.classList.toggle("active", idx === state.activeIndex);
    });
    prevCityBtn.disabled = state.activeIndex <= 0;
    nextCityBtn.disabled = state.activeIndex >= totalSlides() - 1;
  }

  function goToSlide(idx) {
    const slides = buildSlides();
    const clamped = Math.max(0, Math.min(slides.length - 1, idx));
    const changed = clamped !== state.activeIndex;
    state.activeIndex = clamped;
    pagerEl.scrollTo({ left: clamped * pagerEl.clientWidth, behavior: "smooth" });
    updateActiveDot();
    saveState();
    const target = slides[clamped];
    if (changed && target && (target.type === "health" || target.type === "weather")) {
      refreshCity(target.cityKey, { reason: "slide" });
    }
  }

  let scrollDebounce = null;
  pagerEl.addEventListener(
    "scroll",
    () => {
      clearTimeout(scrollDebounce);
      scrollDebounce = setTimeout(() => {
        const w = pagerEl.clientWidth || 1;
        const slides = buildSlides();
        const idx = Math.round(pagerEl.scrollLeft / w);
        if (idx !== state.activeIndex) {
          state.activeIndex = Math.max(0, Math.min(slides.length - 1, idx));
          updateActiveDot();
          saveState();
          const target = slides[state.activeIndex];
          if (target && (target.type === "health" || target.type === "weather")) {
            refreshCity(target.cityKey, { reason: "slide" });
          }
        }
      }, 60);
    },
    { passive: true }
  );

  prevCityBtn.addEventListener("click", () => goToSlide(state.activeIndex - 1));
  nextCityBtn.addEventListener("click", () => goToSlide(state.activeIndex + 1));

  // Local clock tick ONLY (no network requests!)
  setInterval(() => {
    document.querySelectorAll("[data-tz]").forEach((el) => {
      const tz = Number(el.dataset.tz || 0);
      const tzName = el.dataset.tzName || "";
      el.textContent = formatCityClock(tz, tzName).time;
    });
    document.querySelectorAll("[data-tz-date]").forEach((el) => {
      const tz = Number(el.dataset.tzDate || 0);
      const tzName = el.dataset.tzName || "";
      el.textContent = formatCityClock(tz, tzName).date;
    });
  }, 15000);

  // --- Zone detail modal ---
  function bindZoneTaps() {
    document.querySelectorAll(".body-zone-hit").forEach((el) => {
      el.addEventListener("click", () => {
        const cityIdx = Number(el.dataset.city);
        const zoneId = el.dataset.zone;
        const entry = currentPlans[cityIdx];
        if (!entry) return;
        const zone = entry.plan.zones.find((z) => z.id === zoneId);
        if (!zone) return;

        const c = HealthEngine.levelColor(zone.level);
        zoneModalDot.style.background = c.hex;
        zoneModalTitle.textContent = `${zone.name} · ${entry.city}`;
        zoneModalLevel.textContent = zone.level > 0 ? `${tm("severity")}: ${zone.levelLabel} (${zone.level}/5)` : tm("noneDetected");
        zoneModalLevel.style.color = c.text;
        zoneModalEffect.textContent = zone.effect;
        zoneModalChips.innerHTML =
          zone.pollutants.length > 0
            ? zone.pollutants.map((s) => `<span class="zone-chip">${escapeHtml(s)}</span>`).join("")
            : `<span class="zone-chip">${escapeHtml(tm("noneDetected"))}</span>`;

        zoneModal.hidden = false;
      });
    });
  }

  closeZoneModalBtn.addEventListener("click", () => (zoneModal.hidden = true));
  zoneModal.addEventListener("click", (e) => {
    if (e.target === zoneModal) zoneModal.hidden = true;
  });

  // Pull ONLY the currently visible city when app becomes visible again (never in background)
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") {
      refreshActiveCity({ reason: "resume" });
    }
  });

  if ("serviceWorker" in navigator) {
    navigator.serviceWorker.register("./sw.js").catch(() => {});
  }

  // --- Boot ---
  (async () => {
    const rawHash = importHashConfig();
    await loadLocale(state.locale);
    render();
    if (rawHash) {
      await applyImportedConfig(rawHash);
    } else {
      refreshActiveCity({ reason: "open" });
    }
    sendStartupTelemetry();
  })();
})();
