'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

function settings() {
  const source = fs.readFileSync(path.join(__dirname, 'web', 'app.js'), 'utf8');
  const declarations = source.slice(source.indexOf('const gridMetricIds'), source.indexOf('const pollutionFields'));
  const update = source.slice(source.indexOf('function updateWeatherMetricsControls()'), source.indexOf("el('sel-grid-mode').addEventListener"));
  const ids = ['df-humidity', 'df-wind', 'df-gust', 'df-dew', 'df-pressure', 'df-uv',
    'df-sunrise', 'df-sunset', 'df-clouds', 'df-visibility', 'df-precip-rate'];
  const elements = {
    'sel-grid-mode': { value: 'live' },
    'sel-view-mode': { value: 'enhanced' },
    'weather-metrics-controls': {},
    'grid-metric-count': { setAttribute() {} }
  };
  for (const id of ids) {
    const classes = new Set();
    elements[id] = {
      checked: false,
      setAttribute() {},
      parentElement: { classList: { toggle(name, on) { on ? classes.add(name) : classes.delete(name); } }, classes }
    };
  }
  const context = vm.createContext({ el: id => elements[id], t: key => key });
  vm.runInContext(declarations + update, context);
  return { ids, elements, refresh: () => vm.runInContext('updateWeatherMetricsControls()', context) };
}

test('enhanced live grid prevents a seventh choice and reopens it after deselection', () => {
  const { ids, elements: e, refresh } = settings();
  ids.slice(0, 6).forEach(id => { e[id].checked = true; });
  refresh();
  assert.equal(e['grid-metric-count'].textContent, '6 / 6');
  assert.equal(e[ids[0]].disabled, false);
  assert.equal(e[ids[6]].disabled, true);
  e[ids[0]].checked = false;
  refresh();
  assert.equal(e['grid-metric-count'].textContent, '5 / 6');
  assert.equal(e[ids[6]].disabled, false);
});

test('existing overflow is marked in display order without discarding selections', () => {
  const { ids, elements: e, refresh } = settings();
  ids.slice(0, 8).forEach(id => { e[id].checked = true; });
  refresh();
  assert.equal(e['grid-metric-count'].textContent, '8 / 6');
  assert.equal(e[ids[5]].parentElement.classes.has('is-overflow'), false);
  assert.equal(e[ids[6]].parentElement.classes.has('is-overflow'), true);
  assert.equal(e[ids[7]].disabled, false);
  e[ids[0]].checked = false;
  refresh();
  assert.equal(e[ids[6]].parentElement.classes.has('is-overflow'), false);
  assert.equal(e[ids[7]].parentElement.classes.has('is-overflow'), true);
});

test('classic and forecast modes do not impose the enhanced live limit', () => {
  const { ids, elements: e, refresh } = settings();
  ids.slice(0, 7).forEach(id => { e[id].checked = true; });
  e['sel-view-mode'].value = 'simple';
  refresh();
  assert.equal(e['grid-metric-count'].hidden, true);
  assert.equal(e[ids[7]].disabled, false);
  e['sel-view-mode'].value = 'enhanced';
  e['sel-grid-mode'].value = 'today';
  refresh();
  assert.equal(e['weather-metrics-controls'].disabled, true);
  assert.equal(e['grid-metric-count'].hidden, true);
  assert.equal(e[ids[6]].checked, true);
  e['sel-grid-mode'].value = 'live';
  refresh();
  assert.equal(e[ids[6]].parentElement.classes.has('is-overflow'), true);
});
