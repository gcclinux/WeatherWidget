'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

function setup(locate, confirm = true) {
  const source = fs.readFileSync(path.join(__dirname, 'web', 'app.js'), 'utf8');
  const code = source.slice(source.indexOf('function clearCityAutofill()'), source.indexOf('function updateOpacityHint()'));
  const elements = {};
  const el = id => elements[id] ||= {
    value: '', disabled: false,
    addEventListener(event, handler) { this[event] = handler; }
  };
  const notices = [];
  const context = vm.createContext({
    el, window: { confirm: () => confirm, goLocateCity: locate },
    t: key => key, format: (key, err) => `${key}: ${err}`,
    showToast: (...args) => notices.push(args), selectedLocale: 'en-GB'
  });
  vm.runInContext('let citySearchGeneration = 0; let autoFilled = false;\n' + code, context);
  return { elements, notices, context, el };
}

test('location fills every field and marks an IP estimate', async () => {
  const s = setup(async () => ({
    ip: true, city: { name: 'London', region: 'GB', timezone: 'Europe/London', latitude: 51.5, longitude: -0.1 }
  }));
  await s.el('btn-locate-city').click();
  assert.equal(s.el('new-city-name').value, 'London');
  assert.equal(s.el('new-city-region').value, 'GB');
  assert.equal(s.el('new-city-tz').value, 'Europe/London');
  assert.equal(s.el('new-city-lat').value, 51.5);
  assert.equal(s.el('new-city-lon').value, -0.1);
  assert.equal(vm.runInContext('autoFilled', s.context), true);
  assert.equal(s.el('city-location-status').hidden, false);
  assert.equal(s.el('city-location-status').textContent, 'settings.locations.locateIP');
});

test('editing the form discards a pending location result', async () => {
  let resolve;
  const s = setup(() => new Promise(r => { resolve = r; }));
  const pending = s.el('btn-locate-city').click();
  s.el('new-city-name').value = 'Paris';
  s.el('new-city-name').input();
  resolve({ ip: false, city: { name: 'London', region: 'GB', timezone: 'Europe/London', latitude: 51.5, longitude: -0.1 } });
  await pending;
  assert.equal(s.el('new-city-name').value, 'Paris');
  assert.equal(vm.runInContext('autoFilled', s.context), false);
});

test('declining the privacy notice does not request location', async () => {
  let called = false;
  const s = setup(() => { called = true; }, false);
  await s.el('btn-locate-city').click();
  assert.equal(called, false);
});
