import './render-support.mjs';
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
const { default: Page } = await import('../src/app/settings/privacy/page.tsx');

test('Settings distinguishes no data caching from active abuse-monitoring logging', () => {
  const html = renderToStaticMarkup(createElement(Page));
  assert.match(html, /Google Vertex AI data caching is off for this app\./);
  assert.match(html, /Abuse-monitoring prompt logging is still on\./);
  assert.doesNotMatch(html, /We do not keep your files|does not keep your data|zero data retention|guaranteed/i);
});

test('Data privacy is one read-only status line without controls or bullet claims', () => {
  const html = renderToStaticMarkup(createElement(Page));
  assert.equal((html.match(/<p\b/g) ?? []).length, 1);
  assert.doesNotMatch(html, /<(?:button|input|select|ul)\b/);
});
