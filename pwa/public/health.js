// Port of internal/weather/health_body.go, pollution.go, and ticker_guidance.go
// Pure view-model planner with zero network or DOM dependencies.

(function (global) {
  const LEVEL_COLORS = {
    0: { hex: "#6b7280", soft: "rgba(107, 114, 128, 0.16)", border: "rgba(107, 114, 128, 0.35)", text: "#d1d5db" },
    1: { hex: "#22c55e", soft: "rgba(34, 197, 94, 0.16)", border: "rgba(34, 197, 94, 0.38)", text: "#86efac" },
    2: { hex: "#84cc16", soft: "rgba(132, 204, 22, 0.15)", border: "rgba(132, 204, 22, 0.35)", text: "#bef264" },
    3: { hex: "#f59e0b", soft: "rgba(245, 158, 11, 0.16)", border: "rgba(245, 158, 11, 0.38)", text: "#fde68a" },
    4: { hex: "#f97316", soft: "rgba(249, 115, 22, 0.16)", border: "rgba(249, 115, 22, 0.38)", text: "#fdba74" },
    5: { hex: "#ef4444", soft: "rgba(239, 68, 68, 0.18)", border: "rgba(239, 68, 68, 0.42)", text: "#fca5a5" },
  };

  const AQI_LABELS = {
    1: "Good",
    2: "Fair",
    3: "Moderate",
    4: "Poor",
    5: "Very Poor",
  };

  const POLLUTANT_ORDER = ["aqi", "co", "no", "no2", "o3", "so2", "nh3", "pm2_5", "pm10"];

  const DEFAULT_POLLUTANTS = ["o3", "co", "no", "no2", "pm2_5", "pm10"];

  const POLLUTANT_INFO = {
    aqi: {
      symbol: "AQI",
      name: "Air Quality Index",
      zones: ["lungs", "upper"],
      targets: "Overall Air",
      effectLow: "Composite air quality is favourable",
      effectRaised: "Elevated combined pollution load on airways",
    },
    pm2_5: {
      symbol: "PM2.5",
      name: "Particulate 2.5",
      zones: ["lungs", "heart", "brain"],
      targets: "Lungs · Heart",
      effectLow: "Fine particles low — clear deep airways",
      effectRaised: "Fine particles reach deep alveoli & bloodstream",
    },
    pm10: {
      symbol: "PM10",
      name: "Particulate 10",
      zones: ["upper", "lungs"],
      targets: "Eyes · Airways",
      effectLow: "Coarse dust low — comfortable upper airways",
      effectRaised: "Coarse dust irritates eyes, throat & bronchi",
    },
    no2: {
      symbol: "NO₂",
      name: "Nitrogen Dioxide",
      zones: ["upper", "lungs"],
      targets: "Airways · Lungs",
      effectLow: "Traffic fumes low — minimal airway irritation",
      effectRaised: "Inflames airways & lowers lung immunity",
    },
    o3: {
      symbol: "O₃",
      name: "Ozone",
      zones: ["lungs"],
      targets: "Lungs",
      effectLow: "Ground ozone low — easy breathing outdoors",
      effectRaised: "Triggers coughing, chest tightness & lung irritation",
    },
    so2: {
      symbol: "SO₂",
      name: "Sulphur Dioxide",
      zones: ["upper", "lungs"],
      targets: "Throat · Bronchi",
      effectLow: "Sulphur gas low — no airway constriction",
      effectRaised: "Causes rapid bronchoconstriction & throat irritation",
    },
    co: {
      symbol: "CO",
      name: "Carbon Monoxide",
      zones: ["heart", "brain"],
      targets: "Blood · Brain",
      effectLow: "Carbon monoxide low — normal O₂ delivery",
      effectRaised: "Binds haemoglobin, reducing O₂ to heart & brain",
    },
    nh3: {
      symbol: "NH₃",
      name: "Ammonia",
      zones: ["upper"],
      targets: "Eyes · Nose",
      effectLow: "Ammonia low — no eye or sinus irritation",
      effectRaised: "Pungent alkaline vapour irritates eyes & nose",
    },
    no: {
      symbol: "NO",
      name: "Nitric Oxide",
      zones: ["upper", "lungs"],
      targets: "Airways",
      effectLow: "Nitric oxide low — minimal exhaust impact",
      effectRaised: "Oxidises into NO₂, irritating respiratory tract",
    },
  };

  const PROFILE_META = {
    everyday: {
      icon: "🌿",
      label: "Everyday Outdoors",
      alertLevel: 4,
      guidance: [
        "Great day to be outdoors, enjoy it! 🌿",
        "Air is decent, no need to change your plans 🙂",
        "Air is so-so today, fine for a stroll but ease off longer stints outside 🚶",
        "Air is poor, cut back on long stints outdoors and take it easy 😷",
        "Air is very poor, stay indoors where you can and avoid outdoor exertion 🏠",
      ],
    },
    active: {
      icon: "🏃",
      label: "Runner & Cyclist",
      alertLevel: 3,
      guidance: [
        "Perfect air for a run or a ride, go get those miles in 🏃",
        "Air is fine for training, just listen to your body 🚴",
        "Air is moderate, shorten the hard efforts or swap to an easier session 🏃",
        "Air is poor, move your workout indoors today 🏋️",
        "Air is very poor, skip outdoor training and rest or train inside 🛑",
      ],
    },
    family: {
      icon: "🧒",
      label: "Family & School Run",
      alertLevel: 3,
      guidance: [
        "Lovely air for the school run and playground time 🧒",
        "Air is fine for the school run and play, nothing to worry about 🙂",
        "Air is moderate, keep outdoor play shorter and avoid busy roads 🚸",
        "Air is poor, keep the kids indoors for play and avoid busy roads 🏠",
        "Air is very poor, keep children inside and skip outdoor activities today 🛑",
      ],
    },
    sensitive: {
      icon: "🫁",
      label: "Sensitive Airways",
      alertLevel: 2,
      guidance: [
        "Clean air today, a comfortable day to be outside 🌿",
        "Air is fair, take extra care outdoors and keep things gentle 😷",
        "Air is moderate, limit time outside and take extra care 😷",
        "Air is poor, stay indoors where you can and avoid exertion 🏠",
        "Air is very poor, stay inside with the windows shut and avoid going out 🛑",
      ],
    },
    ventilation: {
      icon: "🪟",
      label: "Open Windows",
      alertLevel: 3,
      guidance: [
        "Good time to open the windows and air the house out 🌬️",
        "Air is fine, a short airing with the windows open is OK 🌬️",
        "Air is moderate, keep windows closed during busy traffic hours 🚪",
        "Air is poor, keep the windows closed for now 🚪",
        "Air is very poor, keep windows and doors shut and skip airing out 🛑",
      ],
    },
  };

  function pollutantLevel(key, val) {
    switch (key) {
      case "pm2_5":
        if (val <= 11) return 1;
        if (val <= 35) return 2;
        if (val <= 53) return 3;
        if (val <= 70) return 4;
        return 5;
      case "pm10":
        if (val <= 16) return 1;
        if (val <= 50) return 2;
        if (val <= 75) return 3;
        if (val <= 100) return 4;
        return 5;
      case "no2":
        if (val <= 67) return 1;
        if (val <= 200) return 2;
        if (val <= 400) return 3;
        if (val <= 600) return 4;
        return 5;
      case "o3":
        if (val <= 33) return 1;
        if (val <= 100) return 2;
        if (val <= 160) return 3;
        if (val <= 240) return 4;
        return 5;
      case "so2":
        if (val <= 88) return 1;
        if (val <= 266) return 2;
        if (val <= 532) return 3;
        if (val <= 1064) return 4;
        return 5;
      case "co":
        if (val < 4400) return 1;
        if (val < 9400) return 2;
        if (val < 12400) return 3;
        if (val < 15400) return 4;
        return 5;
      case "no":
        if (val < 20) return 1;
        if (val < 50) return 2;
        if (val < 80) return 3;
        if (val < 100) return 4;
        return 5;
      case "nh3":
        if (val < 40) return 1;
        if (val < 100) return 2;
        if (val < 150) return 3;
        if (val < 200) return 4;
        return 5;
      default:
        return 1;
    }
  }

  function levelColor(level) {
    return LEVEL_COLORS[level] || LEVEL_COLORS[0];
  }

  function uvSeverity(uv) {
    if (uv < 3) return { level: 1, label: "Low" };
    if (uv < 6) return { level: 2, label: "Moderate" };
    if (uv < 8) return { level: 3, label: "High" };
    if (uv < 11) return { level: 4, label: "Very High" };
    return { level: 5, label: "Extreme" };
  }

  const AQI_KEYS = {
    1: { key: "weather.aqi.good", fallback: "Good" },
    2: { key: "weather.aqi.fair", fallback: "Fair" },
    3: { key: "weather.aqi.moderate", fallback: "Moderate" },
    4: { key: "weather.aqi.poor", fallback: "Poor" },
    5: { key: "weather.aqi.veryPoor", fallback: "Very Poor" },
  };

  const ORGAN_KEYS = {
    Lungs: "health.organ.lungs",
    Heart: "health.organ.heart",
    Eyes: "health.organ.eyes",
    Airways: "health.organ.airways",
    Throat: "health.organ.throat",
    Bronchi: "health.organ.bronchi",
    Blood: "health.organ.blood",
    Brain: "health.organ.brain",
    Nose: "health.organ.nose",
    "Overall Air": "health.organ.overallAir",
  };

  const EFFECT_KEY_MAP = {
    pm2_5: "pm25",
    pm10: "pm10",
    no2: "no2",
    o3: "o3",
    so2: "so2",
    co: "co",
    nh3: "nh3",
    no: "no",
  };

  function localizeTargets(targets, tr) {
    return targets
      .split(" · ")
      .map((part) => (ORGAN_KEYS[part] ? tr(ORGAN_KEYS[part], part) : part))
      .join(" · ");
  }

  function formatValue(val) {
    return `${Number(val).toFixed(1)} µg/m³`;
  }

  function planHealthBody(data, selectedProfiles, translateFn, selectedPollutants) {
    const tr = typeof translateFn === "function" ? translateFn : (_k, fb) => fb;
    const components = (data && data.components) || {};
    const wantedSet = new Set(
      Array.isArray(selectedPollutants) && selectedPollutants.length > 0
        ? selectedPollutants
        : DEFAULT_POLLUTANTS
    );
    const readings = [];

    // Collect all present readings (for accurate overall AQI & body zones)
    const allReadings = [];
    for (const key of POLLUTANT_ORDER) {
      if (key === "aqi") {
        const aqiVal = data && data.aqi >= 1 && data.aqi <= 5 ? Math.round(data.aqi) : 0;
        if (aqiVal > 0) {
          const meta = POLLUTANT_INFO.aqi;
          const cat = AQI_KEYS[aqiVal] ? tr(AQI_KEYS[aqiVal].key, AQI_KEYS[aqiVal].fallback) : "";
          const entry = {
            key,
            symbol: meta.symbol,
            name: meta.name,
            raw: aqiVal,
            valueText: `${aqiVal} (${cat})`,
            level: aqiVal,
            targets: localizeTargets(meta.targets, tr),
          };
          allReadings.push(entry);
          if (wantedSet.has(key)) readings.push(entry);
        }
        continue;
      }
      const rawVal = components[key];
      const hasAnyComponent = Object.values(components).some((v) => v !== undefined && v !== null);
      if (rawVal === undefined || rawVal === null) {
        // Match desktop Go adapter.go behavior: omitted "no" decodes as 0.0 when pollution data is present
        if (key === "no" && hasAnyComponent) {
          const meta = POLLUTANT_INFO[key];
          const entry = {
            key,
            symbol: meta.symbol,
            name: meta.name,
            raw: 0,
            valueText: formatValue(0),
            level: pollutantLevel(key, 0),
            targets: localizeTargets(meta.targets, tr),
          };
          allReadings.push(entry);
          if (wantedSet.has(key)) readings.push(entry);
        }
        continue;
      }
      const meta = POLLUTANT_INFO[key];
      const entry = {
        key,
        symbol: meta.symbol,
        name: meta.name,
        raw: Number(components[key]),
        valueText: formatValue(components[key]),
        level: pollutantLevel(key, Number(components[key])),
        targets: localizeTargets(meta.targets, tr),
      };
      allReadings.push(entry);
      if (wantedSet.has(key)) readings.push(entry);
    }

    // Fallback to all present readings if none of the selected metrics are in the payload
    const active = readings.length > 0 ? readings : allReadings.filter((r) => r.key !== "aqi");

    // Dominant pollutant (prefer specific pollutant over composite AQI on tie)
    let dominant = { level: 0, symbol: "", valueText: "", key: "" };
    for (const r of active) {
      if (r.level > dominant.level || (r.level === dominant.level && dominant.key === "aqi" && r.key !== "aqi")) {
        dominant = r;
      }
    }

    // Sort descending by severity for compact mobile grid
    const pollutants = [...active].sort((a, b) => b.level - a.level);

    // Overall level prefers max(AQI, dominant pollutant)
    const apiAQI = data && data.aqi >= 1 && data.aqi <= 5 ? Math.round(data.aqi) : 0;
    const overallLevel = Math.max(apiAQI, dominant.level);
    const overallLabel = overallLevel >= 1 && AQI_KEYS[overallLevel]
      ? tr(AQI_KEYS[overallLevel].key, AQI_KEYS[overallLevel].fallback)
      : "";

    // Anatomical zones (compute from specific pollutants when available)
    const zoneReadings = active.filter((r) => r.key !== "aqi");
    const effectiveZoneReadings = zoneReadings.length > 0 ? zoneReadings : allReadings.filter((r) => r.key !== "aqi");
    const zoneDefs = [
      { id: "brain", name: tr("health.zone.brain", "Brain & O₂") },
      { id: "upper", name: tr("health.zone.upper", "Eyes & Airways") },
      { id: "lungs", name: tr("health.zone.lungs", "Lungs & Bronchi") },
      { id: "heart", name: tr("health.zone.heart", "Heart & Blood") },
    ];
    const accums = {};
    for (const zd of zoneDefs) {
      accums[zd.id] = { id: zd.id, name: zd.name, level: 0, dominantKey: "", pollutants: [], seen: new Set() };
    }

    for (const r of effectiveZoneReadings) {
      const info = POLLUTANT_INFO[r.key];
      for (const zid of info.zones) {
        // Match Go rule: PM2.5 affects Brain primarily at elevated levels (>= 3)
        if (r.key === "pm2_5" && zid === "brain" && r.level < 3) continue;
        const za = accums[zid];
        if (r.level > za.level) {
          za.level = r.level;
          za.dominantKey = r.key;
        }
        if (!za.seen.has(r.symbol)) {
          za.seen.add(r.symbol);
          za.pollutants.push(r.symbol);
        }
      }
    }

    const zones = zoneDefs.map((zd) => {
      const za = accums[zd.id];
      let effect = tr("health.clean", "Clean air — low stress");
      if (za.level > 0 && za.dominantKey) {
        const info = POLLUTANT_INFO[za.dominantKey];
        const effKey = EFFECT_KEY_MAP[za.dominantKey];
        effect =
          za.level >= 3
            ? tr(`health.effect.raised.${effKey}`, info.effectRaised)
            : info.effectLow;
      }
      const lvlMeta = AQI_KEYS[za.level];
      return {
        id: za.id,
        name: za.name,
        level: za.level,
        levelLabel: lvlMeta ? tr(lvlMeta.key, lvlMeta.fallback) : "No data",
        pollutants: za.pollutants,
        effect,
      };
    });

    // Summary note below the human body illustration
    let summaryNote = tr("health.summary.waiting", "Waiting for live air quality telemetry…");
    if (dominant.level >= 3 && dominant.key) {
      const effKey = EFFECT_KEY_MAP[dominant.key];
      const raised = tr(`health.effect.raised.${effKey}`, POLLUTANT_INFO[dominant.key].effectRaised);
      summaryNote = `${dominant.symbol}: ${raised}`;
    } else if (overallLevel >= 1) {
      summaryNote = tr("health.summary.clean", "Clean air — minimal physiological stress across all body systems");
    }

    // Health profiles (1–2 selected; default Sensitive Airways)
    const activeProfiles =
      Array.isArray(selectedProfiles) && selectedProfiles.length > 0
        ? selectedProfiles.filter((id) => PROFILE_META[id]).slice(0, 2)
        : ["sensitive"];

    const evalLevel = Math.max(1, overallLevel || 1);
    const profiles = activeProfiles.map((id) => {
      const meta = PROFILE_META[id];
      const isAlert = overallLevel >= meta.alertLevel && overallLevel > 0;
      let statusTag = tr("health.status.safe", "Safe");
      if (isAlert) {
        statusTag =
          overallLevel >= 4
            ? tr("health.status.alert", "Alert")
            : tr("health.status.caution", "Caution");
      } else if (overallLevel === 2) {
        statusTag = tr("health.status.fair", "Fair");
      } else if (overallLevel === 3) {
        statusTag = tr("health.status.moderate", "Moderate");
      }
      return {
        id,
        icon: meta.icon,
        label: tr(`settings.pollution.profile.${id}`, meta.label),
        statusTag,
        level: overallLevel,
        isAlert,
        guidance: tr(`pollution.ticker.msg.${id}.${evalLevel}`, meta.guidance[evalLevel - 1]),
      };
    });

    const uv = data && typeof data.uvIndex === "number" ? data.uvIndex : 0;
    const uvSev = uvSeverity(uv);

    return {
      hasData: readings.length > 0,
      overallLevel,
      overallLabel,
      uvIndex: uv,
      uvLevel: uvSev.level,
      uvLabel: uvSev.label,
      summaryNote,
      zones,
      pollutants,
      profiles,
      labels: {
        pollutantsTitle: tr("health.section.pollutants", "Air Quality & Pollutants"),
        profilesTitle: tr("health.section.profiles", "Health Profiles"),
        noPollutants: tr("health.noPollutants", "No pollutant data yet."),
      },
    };
  }

  global.HealthEngine = {
    PROFILE_META,
    POLLUTANT_ORDER,
    POLLUTANT_INFO,
    DEFAULT_POLLUTANTS,
    AQI_LABELS,
    LEVEL_COLORS,
    levelColor,
    pollutantLevel,
    planHealthBody,
  };
})(window);
