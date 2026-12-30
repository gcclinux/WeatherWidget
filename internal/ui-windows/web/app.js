'use strict';

let currentConfig = null;
let selectedLocale = 'en-GB';
let translations = {};
let appVersion = '';
let autoFilled = false;
let citySearchGeneration = 0;
const t = key => translations[key] || key;
const format = (key, ...args) => t(key).replace(/%[dsv]/g, () => String(args.shift()));
const el = id => document.getElementById(id);
const displayFields = {
  'df-city': 'showCity', 'df-icon': 'showIcon', 'df-temp': 'showTemp',
  'df-desc': 'showDesc', 'df-humidity': 'showHumidity', 'df-wind': 'showWind',
  'df-time': 'showTime', 'df-date': 'showDate', 'df-gust': 'showWindGust',
  'df-dew': 'showDewPoint', 'df-pressure': 'showPressure', 'df-uv': 'showUVIndex',
  'df-sunrise': 'showSunrise', 'df-sunset': 'showSunset', 'df-clouds': 'showClouds',
  'df-visibility': 'showVisibility', 'df-precip-rate': 'showPrecipRate'
};
const gridMetricIds = [
  'df-humidity', 'df-wind', 'df-gust', 'df-dew', 'df-pressure', 'df-uv',
  'df-sunrise', 'df-sunset', 'df-clouds', 'df-visibility', 'df-precip-rate'
];
const gridMetricLimit = 6;
const pollutionFields = {
  'pf-aqi': 'showAQI', 'pf-co': 'showCO', 'pf-no': 'showNO', 'pf-no2': 'showNO2',
  'pf-o3': 'showO3', 'pf-so2': 'showSO2', 'pf-nh3': 'showNH3',
  'pf-pm25': 'showPM25', 'pf-pm10': 'showPM10', 'pf-ticker': 'showTicker'
};
const tickerFields = {
  'tf-aqi': 'tickerAQI', 'tf-co': 'tickerCO', 'tf-no': 'tickerNO', 'tf-no2': 'tickerNO2',
  'tf-o3': 'tickerO3', 'tf-so2': 'tickerSO2', 'tf-nh3': 'tickerNH3',
  'tf-pm25': 'tickerPM25', 'tf-pm10': 'tickerPM10',
  'tf-feed-alert': 'tickerAlert',
  'tf-feed-today': 'tickerNewsToday',
  'tf-feed-precip': 'tickerNewsPrecip',
  'tf-feed-tomorrow': 'tickerNewsTomorrow',
  'tf-feed-tips': 'tickerWeatherTips',
  'prof-everyday': 'profileEveryday',
  'prof-active': 'profileActive',
  'prof-family': 'profileFamily',
  'prof-sensitive': 'profileSensitive',
  'prof-ventilation': 'profileVentilation'
};
const translationTargets = {
  '[data-tab="tab-cities"] .nav-label': 'settings.tab.locations',
  '[data-tab="tab-appearance"] .nav-label': 'settings.tab.appearance',
  '[data-tab="tab-display"] .nav-label': 'settings.tab.widget',
  '[data-tab="tab-ticker"] .nav-label': 'settings.tab.ticker',
  '[data-tab="tab-api"] .nav-label': 'settings.tab.provider',
  '[data-tab="tab-language"] .nav-label': 'settings.tab.language',
  '[data-tab="tab-about"] .nav-label': 'settings.tab.about',
  '.app-subtitle': 'settings.title',
  '#tab-cities .pane-desc': 'settings.locations.savedSubtitle',
  '#demo-banner-title': 'settings.locations.demoBanner.title',
  '#demo-banner-subtitle': 'settings.locations.demoBanner.subtitle',
  '#demo-banner-pro': 'settings.locations.demoBanner.proBtn',
  '#demo-banner-free': 'settings.locations.demoBanner.freeBtn',
  '#btn-save': 'settings.save', '#btn-cancel': 'settings.cancel',
  '#tab-cities .pane-title': 'settings.locations.savedTitle',
  '#btn-add-city': 'settings.locations.addBtn', '#btn-search-city': 'settings.locations.searchBtn',
  '#btn-locate-city': 'settings.locations.locateBtn',
  'label[for="new-city-name"] span': 'settings.locations.nameLabel',
  'label[for="new-city-region"] span': 'settings.locations.regionLabel',
  'label[for="new-city-tz"] span': 'settings.locations.tzLabel',
  'label[for="new-city-lat"] span': 'settings.locations.latLabel',
  'label[for="new-city-lon"] span': 'settings.locations.lonLabel',
  '#tab-display .pane-title': 'settings.display.title',
  '#tab-display .pane-desc': 'settings.display.subtitle',
  '#weather-metrics-title': 'settings.display.weatherMetrics',
  'label[for="sel-grid-mode"]': 'settings.gridMode.title',
  '#grid-mode-hint': 'settings.gridMode.subtitle',
  '#sel-grid-mode option[value="live"]': 'settings.gridMode.live',
  '#sel-grid-mode option[value="today"]': 'settings.gridMode.today',
  '#sel-grid-mode option[value="tomorrow"]': 'settings.gridMode.tomorrow',
  '#df-city': 'settings.display.city', '#df-icon': 'settings.display.icon',
  '#df-temp': 'settings.display.temp', '#df-desc': 'settings.display.desc',
  '#df-time': 'settings.display.time', '#df-date': 'settings.display.date',
  '#df-humidity': 'settings.display.humidity', '#df-wind': 'settings.display.wind',
  '#df-gust': 'settings.display.windGust', '#df-dew': 'settings.display.dewPoint',
  '#df-pressure': 'settings.display.pressure', '#df-uv': 'settings.display.uvIndex',
  '#df-sunrise': 'settings.display.sunrise', '#df-sunset': 'settings.display.sunset',
  '#df-clouds': 'settings.display.clouds', '#df-visibility': 'settings.display.visibility',
  '#df-precip-rate': 'settings.display.precipRate',
  '#pf-aqi': 'settings.pollution.aqi', '#pf-co': 'settings.pollution.co',
  '#pf-no': 'settings.pollution.no', '#pf-no2': 'settings.pollution.no2',
  '#pf-o3': 'settings.pollution.o3', '#pf-so2': 'settings.pollution.so2',
  '#pf-nh3': 'settings.pollution.nh3', '#pf-pm25': 'settings.pollution.pm2_5',
  '#pf-pm10': 'settings.pollution.pm10', '#pf-ticker': 'settings.ticker.enable',
  '#tf-feed-title': 'settings.ticker.feedTitle',
  '#tf-feed-alert': 'settings.ticker.alert',
  '#tf-feed-today': 'settings.ticker.newsToday',
  '#tf-feed-precip': 'settings.ticker.newsPrecip',
  '#tf-feed-tomorrow': 'settings.ticker.newsTomorrow',
  '#tf-feed-tips': 'settings.ticker.weatherTips',
  '#tf-aqi': 'settings.pollution.aqi', '#tf-co': 'settings.pollution.co',
  '#tf-no': 'settings.pollution.no', '#tf-no2': 'settings.pollution.no2',
  '#tf-o3': 'settings.pollution.o3', '#tf-so2': 'settings.pollution.so2',
  '#tf-nh3': 'settings.pollution.nh3', '#tf-pm25': 'settings.pollution.pm2_5',
  '#tf-pm10': 'settings.pollution.pm10',
  '#tab-ticker .pane-title': 'settings.ticker.title',
  '#tab-ticker .pane-desc': 'settings.ticker.subtitle',
  '#ticker-section-title': 'settings.ticker.title',
  '#ticker-locked-message': 'settings.pollution.proRequired',
  '#ticker-get-pro': 'settings.locations.demoBanner.proBtn',
  '#ticker-profile-title': 'settings.ticker.profilesTitle',
  '#prof-everyday': 'settings.pollution.profile.everyday',
  '#prof-active': 'settings.pollution.profile.active',
  '#prof-family': 'settings.pollution.profile.family',
  '#prof-sensitive': 'settings.pollution.profile.sensitive',
  '#prof-ventilation': 'settings.pollution.profile.ventilation',
  '#ticker-pollutants-title': 'settings.ticker.pollutantsTitle',
  '#tab-ticker .card > .setting-hint': 'settings.pollution.proNote',
  'label[for="sel-icon-theme"]': 'settings.icons.title',
  '#tab-language .pane-title': 'settings.language.title',
  '#tab-language .pane-desc': 'settings.language.subtitle',
  'label[for="sel-monitor"]': 'settings.monitor.label',
  'label[for="sel-widget-scale"]': 'settings.widgetScale.title',
  '#widget-scale-hint': 'settings.widgetScale.subtitle',
  '#sel-widget-scale option[value="0"]': 'settings.widgetScale.auto',
  'label[for="font-city"]': 'settings.fontSize.cityTime',
  'label[for="font-temp"]': 'settings.fontSize.tempIcon',
  'label[for="font-conditions"]': 'settings.fontSize.conditions',
  '#sel-view-mode option[value="enhanced"]': 'settings.viewMode.enhanced',
  '#sel-view-mode option[value="simple"]': 'settings.viewMode.simple',
  '#sel-view-mode option[value="health"]': 'settings.viewMode.health',
  '#btn-test-connection': 'settings.provider.checkConnection',
  '#tab-appearance .pane-title': 'settings.tab.appearance',
  '#tab-appearance .pane-desc': 'settings.fontSize.subtitle',
  '#tab-appearance .setting-row:nth-child(1) .setting-label': 'settings.viewMode.title',
  '#tab-appearance .setting-row:nth-child(1) .setting-hint': 'settings.viewMode.subtitle',
  '#tab-appearance .setting-row:nth-child(2) .setting-label': 'settings.transparency.title',
  '#tab-appearance .setting-row:nth-child(3) .setting-label': 'settings.noBackground.checkbox',
  '#tab-appearance .setting-row:nth-child(3) .setting-hint': 'settings.transparency.subtitle',
  '#sel-icon-theme option[value="new"]': 'settings.icons.new',
  '#sel-icon-theme option[value="original"]': 'settings.icons.original',
  '#tab-appearance .setting-row:nth-last-child(5) .setting-label': 'settings.temperature.title',
  '#tab-appearance .setting-row:nth-last-child(5) .setting-hint': 'settings.temperature.subtitle',
  '#sel-temp-unit option[value="celsius"]': 'settings.temperature.celsius',
  '#sel-temp-unit option[value="fahrenheit"]': 'settings.temperature.fahrenheit',
  '#sel-temp-unit option[value="kelvin"]': 'settings.temperature.kelvin',
  '#tab-appearance .setting-row:nth-last-child(4) .setting-label': 'settings.windspeed.title',
  '#tab-appearance .setting-row:nth-last-child(4) .setting-hint': 'settings.windspeed.subtitle',
  '#row-time-format .setting-label': 'settings.timeFormat.title',
  '#row-time-format .setting-hint': 'settings.timeFormat.subtitle',
  '#sel-time-format option[value="24h"]': 'settings.timeFormat.24h',
  '#sel-time-format option[value="12h"]': 'settings.timeFormat.12h',
  '#row-date-format .setting-label': 'settings.dateFormat.title',
  '#row-date-format .setting-hint': 'settings.dateFormat.subtitle',
  '#sel-date-format option[value=""]': 'settings.dateFormat.locale',
  '#sel-date-format option[value="dd/mm/yyyy"]': 'settings.dateFormat.dmy',
  '#sel-date-format option[value="mm/dd/yyyy"]': 'settings.dateFormat.mdy',
  '#sel-date-format option[value="yyyy/mm/dd"]': 'settings.dateFormat.ymd',
  '#sel-date-format option[value="yyyy-mm-dd"]': 'settings.dateFormat.ymdHyphen',
  '#sel-date-format option[value="dd.mm.yyyy"]': 'settings.dateFormat.dmyDot',
  '#tab-appearance .setting-row:last-child .setting-label': 'settings.position.title',
  '#tab-appearance .setting-row:last-child .setting-hint': 'settings.position.subtitle',
  '#btn-pos-apply': 'settings.windows.apply',
  '#sel-corner option[value="top-left"]': 'settings.position.topLeft',
  '#sel-corner option[value="top-right"]': 'settings.position.topRight',
  '#sel-corner option[value="bottom-left"]': 'settings.position.bottomLeft',
  '#sel-corner option[value="bottom-right"]': 'settings.position.bottomRight',
  '#pollution-title': 'settings.pollution.title',
  '#pollution-locked-message': 'settings.pollution.proRequired',
  '#pollution-get-pro': 'settings.locations.demoBanner.proBtn',
  '#tab-display .card > .setting-hint': 'settings.pollution.proNote',
  '#tab-api .pane-title': 'settings.provider.title',
  '#tab-api .pane-desc': 'settings.provider.subtitle',
  '#remote-settings .setting-row:first-child .setting-label': 'settings.provider.label',
  '#remote-settings .setting-row:first-child .setting-hint': 'settings.provider.subtitle',
  '#row-api-key .setting-label': 'settings.provider.apiKeyLabel',
  '#row-api-key .setting-hint': 'settings.provider.note',
  '#provider-test-title': 'settings.provider.testingNotice.title',
  '#provider-test-message': 'settings.provider.testingNotice.message',
  '#activation-title': 'settings.provider.apiKeyActivation.title',
  '#activation-message': 'settings.provider.apiKeyActivation.message',
  '#link-get-free-api': 'settings.provider.getFreeApi',
  '#link-get-pro-api': 'settings.provider.getProApi',
  '#row-refresh-interval .setting-label': 'settings.interval.title',
  '#row-refresh-interval .setting-hint': 'settings.interval.subtitle',
  '#tab-about .pane-title': 'settings.tab.about',
  '#tab-about .pane-desc': 'settings.about.description',
  '#about-autostart-label': 'settings.startup.autostart',
  '#about-autostart-hint': 'settings.startup.subtitle',
  '#about-telemetry-title': 'settings.about.telemetry.title',
  '#about-telemetry-optout-label': 'settings.about.telemetry.optOut',
  '#about-telemetry-desc': 'settings.about.telemetry.description',
  '#link-about-website': 'settings.windows.website',
  '#link-about-manual': 'settings.windows.manual',
  '#link-about-environmental': 'settings.windows.environmental',
  '#link-about-support': 'settings.windows.support'
};

async function applyLanguage(locale) {
  const keys = [...Object.values(translationTargets), ...Object.values(placeholderTargets),
    'settings.locations.latLabel', 'settings.locations.lonLabel', 'settings.locations.tzLabel',
    'settings.locations.removeBtn', 'settings.locations.moveUp', 'settings.locations.moveDown', 'settings.monitor.format', 'settings.transparency.title',
    'settings.dialog.savedMsg', 'settings.provider.checkingConnection', 'settings.provider.connectionSuccessTitle',
    'error.settings.cityNameRequiredSearch', 'error.settings.regionRequiredEww', 'error.settings.apiKeyRequired',
    'error.settings.searchFailed', 'error.settings.saveFailed', 'error.settings.connectionFailed',
    'error.settings.autoStartFailed', 'settings.windows.autofillRequired', 'settings.windows.error', 'settings.windows.apply',
    'settings.about.version', 'settings.gridMode.metricLimit', 'settings.gridMode.metricOverflow',
    'settings.locations.locatePrivacy', 'settings.locations.locateFailed', 'settings.locations.locateIP'];
  const values = await window.goGetTranslations(locale, keys);
  translations = values;
  document.documentElement.lang = locale;
  if (!el('city-location-status').hidden) el('city-location-status').textContent = t('settings.locations.locateIP');
  document.title = t('settings.title');
  Object.entries(translationTargets).forEach(([selector, key]) => {
    const target = document.querySelector(selector);
    if (!target || !values[key] || values[key] === key) return;
    if (target.type === 'checkbox') {
      target.parentElement.lastChild.textContent = ' ' + values[key];
    } else {
      target.textContent = values[key];
    }
  });
  if (values['settings.about.version']) {
    let label = values['settings.about.version'].replace(/\*\*/g, '').trim();
    const colonIdx = label.indexOf(':');
    if (colonIdx !== -1) {
      label = label.substring(0, colonIdx).trim();
    } else {
      label = label.replace(/\s*[0-9.]+.*$/, '').trim() || 'Version';
    }
    const verEl = el('about-version');
    if (verEl) {
      if (!appVersion && window.goGetAppVersion) {
        try { appVersion = await window.goGetAppVersion(); } catch (_) {}
      }
      if (appVersion) {
        verEl.textContent = `${label} ${appVersion} \u2022 Win32 & WebView2`;
      }
    }
  }
  Object.entries(placeholderTargets).forEach(([selector, key]) => {
    document.querySelector(selector).placeholder = t(key);
  });
  updateOpacityHint();
  updateWeatherMetricsControls();
  renderCityList();
  updateLanguageSelection();
  Array.from(el('sel-monitor').options).forEach((option, i) => { option.textContent = format('settings.monitor.format', i + 1); });
}

const placeholderTargets = {
  '#new-city-name': 'settings.locations.namePlaceholder',
  '#new-city-region': 'settings.locations.regionPlaceholder',
  '#new-city-tz': 'settings.locations.tzLabel',
  '#new-city-lat': 'settings.locations.latLabel',
  '#new-city-lon': 'settings.locations.lonLabel',
  '#input-api-key': 'settings.provider.apiKeyPlaceholder'
};
function selectTab(item) {
  document.querySelectorAll('.nav-item').forEach(i => i.classList.remove('active'));
  document.querySelectorAll('.tab-pane').forEach(p => p.classList.remove('active'));
  item.classList.add('active');
  el(item.dataset.tab).classList.add('active');
}
document.querySelectorAll('.nav-item').forEach(item => item.addEventListener('click', () => selectTab(item)));

const DEMO_CITIES = [
  {name: 'London', region: 'GB', latitude: 51.5074, longitude: -0.1278, timezone: 'Europe/London'},
  {name: 'New York', region: 'US', latitude: 40.7128, longitude: -74.006, timezone: 'America/New_York'}
];
const healthProfileIds = ['prof-everyday', 'prof-active', 'prof-family', 'prof-sensitive', 'prof-ventilation'];
const tickerFeedIds = ['tf-feed-alert', 'tf-feed-today', 'tf-feed-precip', 'tf-feed-tomorrow', 'tf-feed-tips'];
const tickerPollutantIds = ['tf-aqi', 'tf-pm25', 'tf-pm10', 'tf-o3', 'tf-no2', 'tf-so2', 'tf-co', 'tf-no', 'tf-nh3'];
const pollutionGridMetricIds = ['pf-pm25', 'pf-pm10', 'pf-o3', 'pf-no2', 'pf-so2', 'pf-co', 'pf-no', 'pf-nh3'];
const basicDisplayIds = ['df-city', 'df-icon', 'df-temp', 'df-desc', 'df-time', 'df-date'];

function isDemoModeUI() {
  const prov = el('sel-provider')?.value;
  const key = (el('input-api-key')?.value || '').trim().toLowerCase();
  if (prov === 'demo' || key === 'free') return true;
  if (!key && !currentConfig?.databaseConfig?.host) return true;
  return false;
}

function isProUI() {
  const prov = el('sel-provider')?.value;
  const key = (el('input-api-key')?.value || '').trim();
  if (prov === 'demo') return true;
  return prov === 'easyweatherwidget' && key.length > 0;
}

function allowsHealthViewUI() {
  const prov = el('sel-provider')?.value;
  if (prov === 'demo') return true;
  const key = (el('input-api-key')?.value || '').trim();
  if (key.length > 0) return prov === 'easyweatherwidget';
  return !currentConfig?.databaseConfig?.host;
}

function updateLocationsLockState() {
  const locked = isDemoModeUI();
  el('demo-banner').hidden = !locked;
  ['new-city-name', 'new-city-region', 'new-city-tz', 'new-city-lat', 'new-city-lon',
   'btn-locate-city', 'btn-search-city', 'btn-add-city'].forEach(id => {
    const node = el(id);
    if (node) node.disabled = locked;
  });
  if (currentConfig) renderCityList();
}

function updateDemoBanner() {
  updateLocationsLockState();
}

function updateHealthViewAvailability() {
  const sel = el('sel-view-mode');
  const healthOpt = sel?.querySelector('option[value="health"]');
  if (!healthOpt) return;
  const allow = allowsHealthViewUI();
  healthOpt.disabled = !allow;
  healthOpt.title = allow ? '' : 'Health & Air Quality view requires EasyAtmos Pro (or Demo mode).';
  if (!allow && sel.value === 'health') {
    sel.value = 'enhanced';
  }
}

function updatePollutionControls() {
  const isPro = isProUI();
  el('pollution-controls').disabled = !isPro;
  el('pollution-unlock').hidden = isPro;
  if (isPro) el('pollution-controls').removeAttribute('aria-describedby');
  else el('pollution-controls').setAttribute('aria-describedby', 'pollution-locked-message');

  el('ticker-controls').disabled = !isPro;
  el('ticker-unlock').hidden = isPro;
  if (isPro) el('ticker-controls').removeAttribute('aria-describedby');
  else el('ticker-controls').setAttribute('aria-describedby', 'ticker-locked-message');

  updateHealthViewAvailability();
  updatePollutionMetricControls();
  updateTickerHealthControls();
}

function updatePollutionMetricControls() {
  const isHealth = el('sel-view-mode')?.value === 'health';
  const checks = pollutionGridMetricIds.map(el).filter(Boolean);
  const count = checks.filter(c => c.checked).length;
  const badge = el('pollution-metric-count');
  if (badge) {
    badge.hidden = !isHealth;
    badge.textContent = `${count} / ${gridMetricLimit}`;
    badge.title = 'The Health & Air Quality grid displays up to six selected pollutants. Deselect one to choose another.';
  }
  let selected = 0;
  checks.forEach(c => {
    if (c.checked) selected++;
    const overflow = isHealth && c.checked && selected > gridMetricLimit;
    const unavailable = isHealth && !c.checked && count >= gridMetricLimit;
    c.disabled = unavailable;
    const label = c.parentElement;
    label.classList.toggle('is-unavailable', unavailable);
    label.classList.toggle('is-overflow', overflow);
    label.title = overflow
      ? 'Selected, but not displayed in the Health & Air Quality 6-tile grid.'
      : unavailable
        ? 'The Health & Air Quality grid displays up to six selected pollutants. Deselect one to choose another.'
        : '';
    c.setAttribute('aria-description', label.title);
  });
}

function updateTickerHealthControls() {
  const isHealth = el('sel-view-mode')?.value === 'health';
  const healthTip = isHealth ? 'Not used in Health & Air Quality view.' : '';

  const enableEl = el('pf-ticker');
  if (enableEl) {
    enableEl.disabled = isHealth;
    enableEl.parentElement.title = healthTip;
  }
  [...tickerFeedIds, ...tickerPollutantIds].forEach(id => {
    const node = el(id);
    if (!node) return;
    node.disabled = isHealth;
    node.parentElement.title = healthTip;
  });

  const checks = healthProfileIds.map(el).filter(Boolean);
  const count = checks.filter(c => c.checked).length;
  const badge = el('health-profile-count');
  if (badge) {
    badge.hidden = !isHealth;
    badge.textContent = `${count} / 2`;
    badge.title = 'Health & Air Quality view displays up to 2 profiles. Deselect one to choose another.';
  }
  let selected = 0;
  checks.forEach(c => {
    if (c.checked) selected++;
    const overflow = isHealth && c.checked && selected > 2;
    const atLimit = isHealth && !c.checked && count >= 2;
    c.disabled = atLimit;
    const label = c.parentElement;
    label.classList.toggle('is-unavailable', atLimit);
    label.classList.toggle('is-overflow', overflow);
    label.title = overflow
      ? 'Selected, but Health & Air Quality view displays up to 2 profiles.'
      : atLimit
        ? 'Health & Air Quality view displays up to 2 profiles. Deselect one to choose another.'
        : '';
  });
}

function updateWeatherMetricsControls() {
  const isHealth = el('sel-view-mode')?.value === 'health';
  const healthTip = isHealth ? 'Not used in Health & Air Quality view.' : '';
  const gridModeEl = el('sel-grid-mode');
  if (gridModeEl) {
    gridModeEl.disabled = isHealth;
    gridModeEl.title = healthTip;
  }
  const windEl = el('sel-wind-unit');
  if (windEl) {
    windEl.disabled = isHealth;
    windEl.title = healthTip;
  }
  ['df-city', 'df-icon', 'df-temp', 'df-desc', 'df-time', 'df-date'].forEach(id => {
    const node = el(id);
    if (!node) return;
    node.disabled = isHealth;
    if (node.parentElement) node.parentElement.title = healthTip;
  });

  const isLive = (gridModeEl?.value || 'live') === 'live';
  const limited = !isHealth && isLive && el('sel-view-mode').value !== 'simple';
  const controls = el('weather-metrics-controls');
  if (controls) {
    controls.disabled = isHealth || !isLive;
  }
  const checks = gridMetricIds.map(el);
  const count = checks.filter(check => check.checked).length;
  const badge = el('grid-metric-count');
  badge.hidden = !limited;
  badge.textContent = `${count} / ${gridMetricLimit}`;
  badge.title = t('settings.gridMode.metricLimit');
  badge.setAttribute('aria-label', `${t('settings.gridMode.metricLimit')} ${count} / ${gridMetricLimit}`);
  let selected = 0;
  checks.forEach(check => {
    if (check.checked) selected++;
    const overflow = limited && check.checked && selected > gridMetricLimit;
    const unavailable = limited && !check.checked && count >= gridMetricLimit;
    check.disabled = isHealth || unavailable;
    const label = check.parentElement;
    label.classList.toggle('is-unavailable', !isHealth && unavailable);
    label.classList.toggle('is-overflow', overflow);
    label.title = isHealth ? healthTip : (overflow ? t('settings.gridMode.metricOverflow') : unavailable ? t('settings.gridMode.metricLimit') : '');
    check.setAttribute('aria-description', label.title);
  });
  if (typeof updatePollutionMetricControls === 'function') updatePollutionMetricControls();
  if (typeof updateTickerHealthControls === 'function') updateTickerHealthControls();
}
el('sel-grid-mode').addEventListener('change', updateWeatherMetricsControls);
el('sel-view-mode').addEventListener('change', updateWeatherMetricsControls);
gridMetricIds.forEach(id => {
  const check = el(id);
  check.parentElement.classList.add('grid-metric');
  check.addEventListener('change', updateWeatherMetricsControls);
});
pollutionGridMetricIds.forEach(id => {
  const check = el(id);
  if (check) {
    check.parentElement.classList.add('grid-metric');
    check.addEventListener('change', updatePollutionMetricControls);
  }
});
healthProfileIds.forEach(id => {
  const check = el(id);
  if (check) check.addEventListener('change', updateTickerHealthControls);
});

function applyDemoModeResetUI() {
  el('input-api-key').value = 'free';
  el('input-api-key').disabled = true;
  el('sel-refresh-interval').value = 120;
  if (currentConfig) {
    currentConfig.cities = structuredClone(DEMO_CITIES);
    delete currentConfig.databaseConfig;
  }
  el('sel-view-mode').value = 'health';
  el('sel-corner').value = 'top-left';
  customPos = null;
  ['pf-aqi', 'pf-co', 'pf-no', 'pf-no2', 'pf-o3', 'pf-pm25', 'pf-pm10'].forEach(id => { if (el(id)) el(id).checked = true; });
  ['pf-so2', 'pf-nh3'].forEach(id => { if (el(id)) el(id).checked = false; });
  if (el('pf-ticker')) el('pf-ticker').checked = true;
  healthProfileIds.forEach(id => { if (el(id)) el(id).checked = (id === 'prof-everyday' || id === 'prof-sensitive'); });
  renderCityList();
}

el('demo-banner-pro').addEventListener('click', () => {
  selectTab(document.querySelector('[data-tab="tab-api"]'));
  el('link-get-pro-api').click();
});
el('pollution-get-pro').addEventListener('click', () => el('demo-banner-pro').click());
el('ticker-get-pro').addEventListener('click', () => el('demo-banner-pro').click());
el('demo-banner-free').addEventListener('click', () => {
  selectTab(document.querySelector('[data-tab="tab-api"]'));
  el('sel-provider').value = 'openweathermap';
  el('sel-provider').dispatchEvent(new Event('change'));
  el('input-api-key').focus();
});

function showToast(message, isError = false) {
  const toast = el('toast');
  toast.textContent = message;
  toast.style.borderColor = isError ? '#ff6b6b' : 'var(--accent)';
  toast.classList.remove('hidden');
  if (!isError) setTimeout(() => toast.classList.add('hidden'), 3000);
}

function populateUI(cfg) {
  currentConfig = cfg;
  currentConfig.cities ||= [];
  renderCityList();
  el('sel-view-mode').value = cfg.viewMode || 'enhanced';
  el('slider-opacity').value = cfg.opacity || 100;
  updateOpacityHint();
  el('chk-no-bg').checked = !!cfg.noBackground;
  el('chk-telemetry-optout').checked = !!cfg.telemetryOptOut;
  el('sel-temp-unit').value = cfg.temperatureUnit || 'celsius';
  el('sel-wind-unit').value = cfg.windSpeedUnit || 'kmh';
  el('sel-time-format').value = cfg.timeFormat || '24h';
  el('sel-date-format').value = cfg.dateFormat || '';
  el('sel-corner').value = cfg.cornerPosition || 'top-right';
  el('sel-icon-theme').value = cfg.iconTheme || 'new';
  selectedLocale = cfg.locale || 'en-GB';
  el('sel-monitor').value = String(cfg.monitorIndex || 0);
  el('sel-widget-scale').value = String(cfg.widgetScale || 0);
  el('font-city').value = cfg.fontSizeCityTime || 14;
  el('font-temp').value = cfg.fontSizeTempIcon || 32;
  el('font-conditions').value = cfg.fontSizeConditions || 10;
  el('sel-grid-mode').value = cfg.displayFields?.gridMode || 'live';
  Object.entries(displayFields).forEach(([id, key]) => {
    el(id).checked = cfg.displayFields ? !!cfg.displayFields[key] : true;
  });
  Object.entries(pollutionFields).forEach(([id, key]) => {
    el(id).checked = !!cfg.pollutionFields?.[key];
  });
  Object.entries(tickerFields).forEach(([id, key]) => {
    el(id).checked = !!cfg.pollutionFields?.[key];
  });
  const hasAnyProfile = !!(cfg.pollutionFields?.profileEveryday || cfg.pollutionFields?.profileActive || cfg.pollutionFields?.profileFamily || cfg.pollutionFields?.profileSensitive || cfg.pollutionFields?.profileVentilation);
  if (!hasAnyProfile && cfg.pollutionFields?.tickerProfile && cfg.pollutionFields.tickerProfile !== 'none') {
    const legacyMap = {
      everyday: 'prof-everyday',
      active: 'prof-active',
      family: 'prof-family',
      sensitive: 'prof-sensitive',
      ventilation: 'prof-ventilation'
    };
    const legacyKey = legacyMap[cfg.pollutionFields.tickerProfile] || 'prof-everyday';
    if (el(legacyKey)) el(legacyKey).checked = true;
  }
  const savedProvider = cfg.apiConfig?.provider || 'easyweatherwidget';
  const savedKey = (cfg.apiConfig?.apiKey || '').trim();
  const isSavedDemo = savedProvider !== 'openweathermap' && savedKey.toLowerCase() === 'free';
  el('sel-provider').value = isSavedDemo ? 'demo' : savedProvider;
  el('input-api-key').value = savedKey;
  el('input-api-key').disabled = isSavedDemo;
  if (isSavedDemo) {
    currentConfig.cities = structuredClone(DEMO_CITIES);
  }
  el('sel-refresh-interval').value = cfg.refreshInterval;
  clearTestResult();
  updateActivationCard();
  updateDemoBanner();
  updatePollutionControls();
  updateWeatherMetricsControls();
}

// moveCity swaps the city at index with its neighbour (delta -1 up, +1 down); out-of-range moves are no-ops.
function moveCity(cities, index, delta) {
  const target = index + delta;
  if (index < 0 || index >= cities.length || target < 0 || target >= cities.length) return false;
  [cities[index], cities[target]] = [cities[target], cities[index]];
  return true;
}
function renderCityList() {
  const list = el('city-list');
  list.replaceChildren();
  currentConfig.cities.forEach((city, index) => {
    const item = document.createElement('li');
    item.className = 'city-item';
    const text = document.createElement('div');
    const name = document.createElement('div');
    name.className = 'city-item-name';
    name.textContent = [city.name, city.region].filter(Boolean).join(', ');
    const subtitle = document.createElement('div');
    subtitle.className = 'city-item-sub';
    subtitle.textContent = `${city.timezone || 'UTC'} • ${city.latitude || 0}, ${city.longitude || 0}`;
    text.append(name, subtitle);
    const actions = document.createElement('div');
    actions.className = 'city-item-actions';
    const locked = isDemoModeUI();
    const lastIndex = currentConfig.cities.length - 1;
    [['settings.locations.moveUp', '\u25B2', -1, index > 0], ['settings.locations.moveDown', '\u25BC', 1, index < lastIndex]].forEach(([key, glyph, delta, enabled]) => {
      if (!enabled) return;
      const move = document.createElement('button');
      move.type = 'button';
      move.className = 'btn-move-city';
      move.textContent = glyph;
      move.disabled = locked;
      move.title = t(key);
      move.setAttribute('aria-label', t(key) + ': ' + city.name);
      move.addEventListener('click', () => {
        if (isDemoModeUI()) return;
        moveCity(currentConfig.cities, index, delta);
        renderCityList();
      });
      actions.appendChild(move);
    });
    const button = document.createElement('button');
    button.className = 'btn-remove-city';
    button.textContent = t('settings.locations.removeBtn');
    button.disabled = locked;
    button.addEventListener('click', () => {
      if (isDemoModeUI()) return;
      currentConfig.cities.splice(index, 1);
      renderCityList();
    });
    actions.appendChild(button);
    item.append(text, actions);
    list.appendChild(item);
  });
}

el('btn-add-city').addEventListener('click', () => {
  const name = el('new-city-name').value.trim();
  const region = el('new-city-region').value.trim();
  const timezone = el('new-city-tz').value.trim();
  const lat = el('new-city-lat').value;
  const lon = el('new-city-lon').value;
  if (!autoFilled || !name || !region || !timezone || lat === '' || lon === '') {
    showToast(t('settings.windows.autofillRequired'), true);
    return;
  }
  const latitude = Number(lat), longitude = Number(lon);
  if (!Number.isFinite(latitude) || !Number.isFinite(longitude) || Math.abs(latitude) > 90 || Math.abs(longitude) > 180) {
    showToast(format('error.settings.invalidLat', lat) + ' / ' + format('error.settings.invalidLon', lon), true);
    return;
  }
  currentConfig.cities.push({name, region, timezone, latitude, longitude});
  ['new-city-name', 'new-city-region', 'new-city-tz', 'new-city-lat', 'new-city-lon'].forEach(id => { el(id).value = ''; });
  clearCityAutofill();
  renderCityList();
});

function clearCityAutofill() {
  citySearchGeneration++;
  autoFilled = false;
  el('city-location-status').hidden = true;
  ['new-city-tz', 'new-city-lat', 'new-city-lon'].forEach(id => { el(id).value = ''; });
}
['new-city-name', 'new-city-region'].forEach(id => el(id).addEventListener('input', clearCityAutofill));
['sel-provider', 'input-api-key'].forEach(id => el(id).addEventListener('change', clearCityAutofill));

function fillCity(city) {
  el('new-city-name').value = city.name;
  el('new-city-region').value = city.region;
  el('new-city-tz').value = city.timezone;
  el('new-city-lat').value = city.latitude;
  el('new-city-lon').value = city.longitude;
  autoFilled = true;
}

el('btn-locate-city').addEventListener('click', async () => {
  if (!window.confirm(t('settings.locations.locatePrivacy'))) return;
  clearCityAutofill();
  const generation = citySearchGeneration;
  const button = el('btn-locate-city');
  button.disabled = true;
  try {
    const result = await window.goLocateCity();
    if (generation !== citySearchGeneration) return;
    fillCity(result.city);
    if (result.ip) {
      el('city-location-status').textContent = t('settings.locations.locateIP');
      el('city-location-status').hidden = false;
    }
  } catch (err) {
    if (generation === citySearchGeneration) showToast(format('settings.locations.locateFailed', err), true);
  } finally {
    button.disabled = false;
  }
});

el('btn-search-city').addEventListener('click', async () => {
  clearCityAutofill();
  const name = el('new-city-name').value.trim(), region = el('new-city-region').value.trim();
  if (!name) { showToast(t('error.settings.cityNameRequiredSearch'), true); return; }
  if (!region) { showToast(t('settings.windows.autofillRequired'), true); return; }
  if (!el('input-api-key').value.trim()) { showToast(t('error.settings.apiKeyRequired'), true); return; }
  const generation = citySearchGeneration;
  const button = el('btn-search-city');
  button.disabled = true;
  try {
    const city = await window.goSearchCity(name, region,
      el('sel-provider').value, el('input-api-key').value.trim(), selectedLocale);
    if (generation !== citySearchGeneration) return;
    fillCity(city);
  } catch (err) {
    if (generation === citySearchGeneration) showToast(format('error.settings.searchFailed', err), true);
  } finally {
    button.disabled = false;
  }
});

function updateOpacityHint() { el('opacity-hint').textContent = `${t('settings.transparency.title')} (${el('slider-opacity').value}%)`; }
el('slider-opacity').addEventListener('input', updateOpacityHint);

let testConnectionGeneration = 0;
function clearTestResult() {
  testConnectionGeneration++;
  el('test-result').textContent = '';
}

let apiKeyVisible = false;
function maskApiKey(key) {
  if (!key) return '';
  return key.replace(/[^-]/g, '•');
}
let qrRenderSeq = 0;
function refreshActivationQR(key) {
  const img = el('activation-qr-img');
  const qrCard = el('activation-qr-card');
  if (!img || !qrCard) return;
  if (!key || typeof window.goGetImportQR !== 'function') {
    qrCard.hidden = true;
    img.removeAttribute('src');
    return;
  }
  const seq = ++qrRenderSeq;
  const locale = (currentConfig && currentConfig.locale) || 'en-GB';
  const cities = (currentConfig && Array.isArray(currentConfig.cities)) ? currentConfig.cities : [];
  window.goGetImportQR(locale, cities, key)
    .then((dataURI) => {
      if (seq !== qrRenderSeq) return;
      if (dataURI) {
        img.src = dataURI;
        qrCard.hidden = false;
      }
    })
    .catch(() => {
      if (seq !== qrRenderSeq) return;
      qrCard.hidden = true;
    });
}
function updateActivationCard() {
  const key = el('input-api-key').value.trim();
  const isProProvider = el('sel-provider').value === 'easyweatherwidget';
  const showCard = key.length > 0 || isProProvider;
  el('activation-row').hidden = !showCard;
  const keyEl = el('activation-key');
  if (key.length > 0) {
    keyEl.hidden = false;
    keyEl.textContent = apiKeyVisible ? key : maskApiKey(key);
    refreshActivationQR(key);
  } else {
    keyEl.hidden = true;
    keyEl.textContent = '';
    refreshActivationQR('');
  }
}
el('btn-toggle-api-key').addEventListener('click', () => {
  apiKeyVisible = !apiKeyVisible;
  el('input-api-key').classList.toggle('masked', !apiKeyVisible);
  el('btn-toggle-api-key').setAttribute('aria-pressed', String(apiKeyVisible));
  el('icon-key-show').hidden = apiKeyVisible;
  el('icon-key-hide').hidden = !apiKeyVisible;
  updateActivationCard();
});
el('input-api-key').addEventListener('input', () => {
  clearTestResult();
  updateActivationCard();
  updateDemoBanner();
  updatePollutionControls();
});
el('input-api-key').addEventListener('change', clearTestResult);
el('sel-provider').addEventListener('change', () => {
  clearTestResult();
  if (el('sel-provider').value === 'demo') {
    applyDemoModeResetUI();
  } else {
    el('input-api-key').disabled = false;
  }
  updateActivationCard();
  updateDemoBanner();
  updatePollutionControls();
  updateWeatherMetricsControls();
});

el('link-get-pro-api').addEventListener('click', async e => {
  e.preventDefault();
  clearTestResult();
  try {
    const clientRef = await window.goGetProAPI(el('input-api-key').value.trim());
    el('sel-provider').value = 'easyweatherwidget';
    el('input-api-key').value = clientRef;
    clearTestResult();
    if (currentConfig) {
      currentConfig.apiConfig = {...currentConfig.apiConfig, provider: 'easyweatherwidget', apiKey: clientRef};
      currentConfig.dataSource = 'remote_api';
      delete currentConfig.databaseConfig;
    }
    updateActivationCard();
    updateDemoBanner();
    updatePollutionControls();
  } catch (err) {
    showToast(format('settings.windows.error', err), true);
  }
});

el('link-get-free-api').addEventListener('click', async e => {
  e.preventDefault();
  try {
    await window.goOpenURL('https://openweathermap.org/');
  } catch (err) {
    showToast(format('settings.windows.error', err), true);
  }
});

document.querySelectorAll('#tab-about .about-links a').forEach(link => {
  link.addEventListener('click', async e => {
    e.preventDefault();
    try { await window.goOpenURL(link.href); } catch (_) {}
  });
});

function updateLanguageSelection() {
  el('language-list').querySelectorAll('button').forEach(button => button.setAttribute('aria-checked', String(button.dataset.locale === selectedLocale)));
}
function renderLanguages(locales) {
  const list = el('language-list');
  const order = ['en-GB', 'es-ES', 'fr-FR', 'de-DE', 'it-IT', 'pt-BR', 'nl-NL', 'pl-PL', 'tr-TR', 'ta-IN', 'ja-JP', 'zh-CN'];
  locales.sort((a, b) => {
    const ai = order.indexOf(a.Code), bi = order.indexOf(b.Code);
    return (ai < 0 ? order.length : ai) - (bi < 0 ? order.length : bi);
  }).forEach(locale => {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'language-choice';
    button.dataset.locale = locale.Code;
    button.setAttribute('role', 'radio');
    const flag = document.createElement('img');
    flag.src = locale.Flag;
    flag.alt = '';
    const text = document.createElement('span');
    const nativeName = document.createElement('strong');
    const englishName = document.createElement('small');
    nativeName.textContent = locale.DisplayName;
    englishName.textContent = new Intl.DisplayNames(['en'], {type: 'language'}).of(locale.Code.split('-')[0]);
    text.append(nativeName, englishName);
    button.append(flag, text);
    button.addEventListener('click', async () => {
      list.inert = true;
      el('btn-save').disabled = true;
      el('btn-cancel').disabled = true;
      try {
        await applyLanguage(locale.Code);
        selectedLocale = locale.Code;
        updateLanguageSelection();
        el('toast').classList.add('hidden');
      } catch (err) { showToast(format('settings.windows.error', err), true); }
      finally {
        list.inert = false;
        el('btn-save').disabled = false;
        el('btn-cancel').disabled = false;
      }
    });
    list.append(button);
  });
  updateLanguageSelection();
}

let customPos = null;

async function moveWidgetTo(x, y) {
  if (!Number.isFinite(x) || !Number.isFinite(y)) return;
  x = Math.round(x); y = Math.round(y);
  try {
    await window.goMoveWidget(x, y);
    customPos = {x, y};
    el('pos-x').value = x;
    el('pos-y').value = y;
  } catch (err) { showToast(format('settings.windows.error', err), true); }
}

function currentPos() {
  return [parseInt(el('pos-x').value, 10), parseInt(el('pos-y').value, 10)];
}
el('btn-pos-apply').addEventListener('click', () => moveWidgetTo(...currentPos()));
['pos-x', 'pos-y'].forEach(id => el(id).addEventListener('keydown', e => {
  if (e.key === 'Enter') moveWidgetTo(...currentPos());
}));
document.querySelectorAll('.btn-nudge').forEach(button => button.addEventListener('click', () => {
  const [x, y] = currentPos();
  moveWidgetTo(x + Number(button.dataset.dx), y + Number(button.dataset.dy));
}));
['sel-corner', 'sel-monitor'].forEach(id => el(id).addEventListener('change', () => { customPos = null; }));

function collectConfigFromUI() {
  const cfg = structuredClone(currentConfig);
  cfg.viewMode = el('sel-view-mode').value;
  cfg.opacity = Number(el('slider-opacity').value);
  cfg.noBackground = el('chk-no-bg').checked;
  cfg.telemetryOptOut = el('chk-telemetry-optout').checked;
  cfg.temperatureUnit = el('sel-temp-unit').value;
  cfg.windSpeedUnit = el('sel-wind-unit').value;
  cfg.timeFormat = el('sel-time-format').value;
  cfg.dateFormat = el('sel-date-format').value;
  cfg.cornerPosition = el('sel-corner').value;
  cfg.monitorIndex = Number(el('sel-monitor').value);
  if (cfg.cornerPosition !== currentConfig.cornerPosition || cfg.monitorIndex !== currentConfig.monitorIndex) {
    delete cfg.customX;
    delete cfg.customY;
  }
  if (customPos) {
    cfg.customX = customPos.x;
    cfg.customY = customPos.y;
  }

  cfg.iconTheme = el('sel-icon-theme').value;
  cfg.locale = selectedLocale;
  cfg.widgetScale = Number(el('sel-widget-scale').value);
  cfg.fontSizeCityTime = Number(el('font-city').value);
  cfg.fontSizeTempIcon = Number(el('font-temp').value);
  cfg.fontSizeConditions = Number(el('font-conditions').value);
  cfg.refreshInterval = Number(el('sel-refresh-interval').value);
  cfg.dataSource = 'remote_api';
  delete cfg.databaseConfig;
  const provVal = el('sel-provider').value;
  if (provVal === 'demo') {
    cfg.apiConfig = {...cfg.apiConfig, provider: 'easyweatherwidget', apiKey: 'free'};
    cfg.cities = structuredClone(DEMO_CITIES);
  } else {
    cfg.apiConfig = {...cfg.apiConfig, provider: provVal, apiKey: el('input-api-key').value.trim()};
  }
  if (cfg.viewMode === 'health' && !allowsHealthViewUI()) {
    cfg.viewMode = 'enhanced';
  }
  cfg.displayFields = {...cfg.displayFields, gridMode: el('sel-grid-mode').value};
  Object.entries(displayFields).forEach(([id, key]) => { cfg.displayFields[key] = el(id).checked; });
  const anyProfile = el('prof-everyday').checked || el('prof-active').checked || el('prof-family').checked || el('prof-sensitive').checked || el('prof-ventilation').checked;
  cfg.pollutionFields = {...cfg.pollutionFields, tickerProfile: anyProfile ? 'custom' : 'none'};
  Object.entries(pollutionFields).forEach(([id, key]) => { cfg.pollutionFields[key] = el(id).checked; });
  Object.entries(tickerFields).forEach(([id, key]) => { cfg.pollutionFields[key] = el(id).checked; });
  return cfg;
}

let previewTimer;
let previewInFlight = Promise.resolve();
document.querySelectorAll('#tab-appearance input, #tab-appearance select, #tab-display input, #tab-display select, #tab-ticker input, #tab-ticker select').forEach(input => {
  input.addEventListener('change', () => {
    if (!currentConfig) return;
    clearTimeout(previewTimer);
    previewTimer = setTimeout(() => {
      const config = JSON.stringify(collectConfigFromUI());
      previewInFlight = previewInFlight.then(() => window.goPreviewConfig(config))
        .catch(err => showToast(format('settings.windows.error', err), true));
    }, 150);
  });
});

el('btn-save').addEventListener('click', async () => {
  if (!currentConfig) return;
  clearTimeout(previewTimer);
  const button = el('btn-save');
  button.disabled = true;
  el('btn-cancel').disabled = true;
  document.querySelector('.content-area').inert = true;
  try {
    await previewInFlight;
    const cfg = collectConfigFromUI();
    await window.goSaveConfig(JSON.stringify(cfg));
    currentConfig = cfg;
    updateDemoBanner();
    updatePollutionControls();
    showToast(t('settings.dialog.savedMsg'));
  } catch (err) {
    showToast(format('error.settings.saveFailed', err), true);
  } finally {
    button.disabled = false;
    el('btn-cancel').disabled = false;
    document.querySelector('.content-area').inert = false;
  }
});
el('btn-cancel').addEventListener('click', async () => {
  clearTimeout(previewTimer);
  el('btn-cancel').disabled = true;
  await previewInFlight;
  try { await window.goCloseSettings(); }
  catch (err) {
    el('btn-cancel').disabled = false;
    showToast(format('settings.windows.error', err), true);
  }
});
el('btn-test-connection').addEventListener('click', async () => {
  const gen = ++testConnectionGeneration;
  const result = el('test-result');
  result.textContent = t('settings.provider.checkingConnection');
  try {
    await window.goTestConnection(JSON.stringify(collectConfigFromUI()));
    if (gen === testConnectionGeneration) {
      result.textContent = t('settings.provider.connectionSuccessTitle');
    }
  } catch (err) {
    if (gen === testConnectionGeneration) {
      result.textContent = format('error.settings.connectionFailed', err);
    }
  }
});
el('chk-autostart').addEventListener('change', async e => {
  try {
    await window.goSetAutoStart(e.target.checked);
  } catch (err) {
    e.target.checked = !e.target.checked;
    showToast(format('error.settings.autoStartFailed', err), true);
  }
});
window.addEventListener('DOMContentLoaded', async () => {
  try {
    const [json, locales, monitors, autostart, ver] = await Promise.all([
      window.goGetConfig(), window.goGetLocales(), window.goGetMonitors(), window.goGetAutoStart(),
      window.goGetAppVersion ? window.goGetAppVersion() : Promise.resolve('')
    ]);
    if (ver) appVersion = ver;
    renderLanguages(locales);
    for (let i = 0; i < monitors; i++) el('sel-monitor').add(new Option(String(i + 1), String(i)));
    populateUI(JSON.parse(json));
    el('chk-autostart').checked = autostart;
    const [px, py] = await window.goGetPosition();
    el('pos-x').value = px;
    el('pos-y').value = py;
    await applyLanguage(selectedLocale);
  } catch (err) {
    showToast(format('settings.windows.error', err), true);
  }
});
