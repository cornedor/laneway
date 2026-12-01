import { test } from 'node:test';
import assert from 'node:assert/strict';

globalThis.document = { activeElement: null, addEventListener() {} };
const { todayStart, ymd, hm } = await import('../static/js/lib/worktime.js');

test('todayStart ends now when it stays on today', () => {
  const now = new Date(2026, 10, 27, 14, 30, 0);
  const s = todayStart(2 * 3600, now);
  assert.equal(ymd(s), '2026-11-27');
  assert.equal(hm(s), '12:30');
});

test('todayStart clamps to midnight when duration crosses into yesterday', () => {
  const now = new Date(2026, 10, 27, 1, 15, 0);
  const s = todayStart(2 * 3600, now);
  assert.equal(ymd(s), '2026-11-27');
  assert.equal(hm(s), '00:00');
});
