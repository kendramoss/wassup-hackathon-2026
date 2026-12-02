import './render-support.mjs';
import assert from 'node:assert/strict';
import { afterEach, beforeEach, test } from 'node:test';
import { register } from 'node:module';
import { createElement as h } from 'react';
import { json } from './lib/hook-runtime.mjs';
import { deepMount } from './lib/deep-mount.mjs';

register('data:text/javascript,' + encodeURIComponent(`
export async function resolve(spec, ctx, next) {
  if (spec === 'next/navigation') return { url: 'data:text/javascript,' + encodeURIComponent("export const usePathname = () => globalThis.navPath; export const useSearchParams = () => new URLSearchParams(); export const useRouter = () => ({push(){},replace(){},refresh(){}}); export const useParams = () => ({});"), shortCircuit: true };
  return next(spec, ctx);
}`));
const { AppBar } = await import('../src/components/op/chrome.tsx');
const { NewCaseBar } = await import('../src/components/op/business/new-case-bar.tsx');
const { forget, put } = await import('../src/lib/page-cache.ts');
const demos = [{ id: 'heatgun', pinned_case_id: 'pinned' }, { id: 'unseeded' }];
let calls, apps;
beforeEach(() => {
  forget(); calls = []; apps = [];
  globalThis.window = new EventTarget();
  globalThis.document = new EventTarget();
  globalThis.navPath = '/';
  globalThis.fetch = async url => {
    const path = String(url); calls.push(path);
    if (path.endsWith('/demos')) return json({ demos });
    if (path.endsWith('/api/session')) return json({ email: null });
    throw new Error('Unexpected navigation request: ' + path);
  };
});
afterEach(() => apps.forEach(app => app.unmount()));
async function bar(path, props = {}) {
  globalThis.navPath = path;
  const app = deepMount(h(AppBar, props)); apps.push(app); app.refresh(); await app.flush(); return app;
}
const active = app => [...new Set(app.find(e => e.props?.['aria-current'] === 'page').map(e => e.props.href))];

for (const tab of ['', '/product', '/origin', '/plan', '/draft', '/scenarios', '/compare', '/checks']) {
  test(`pinned example keeps Examples active at /cases/pinned${tab}`, async () => {
    const app = await bar('/cases/pinned' + tab);
    assert.deepEqual(active(app), ['/examples']);
    assert.equal(calls.filter(p => p.endsWith('/demos')).length, 1);
    assert.ok(!calls.some(p => /\/cases(?:\/|$)/.test(p)), 'navigation never loads full cases or the case inventory');
  });
}
for (const path of ['/cases/own', '/cases/own/origin', '/cases/new', '/business/check', '/settings/privacy']) {
  test(`own checks and unrelated pages have no active top-level item: ${path}`, async () => {
    assert.deepEqual(active(await bar(path)), []);
    if (!path.startsWith('/cases/own')) assert.ok(!calls.some(p => p.endsWith('/demos')));
  });
}
test('the actual new-case bar does not mark Examples current', async () => {
  globalThis.navPath = '/cases/new';
  const app = deepMount(h(NewCaseBar)); apps.push(app); app.refresh(); await app.flush();
  assert.deepEqual(active(app), []);
  assert.ok(!calls.some(p => p.endsWith('/demos')));
});
test('delayed identity does not highlight an own case or leak a pinned highlight after navigation', async () => {
  let release;
  const pending = new Promise(resolve => { release = resolve; });
  globalThis.fetch = async url => { calls.push(String(url)); return String(url).endsWith('/demos') ? pending : json({email:null}); };
  const app = await bar('/cases/pinned/origin');
  assert.deepEqual(active(app), []);
  globalThis.navPath = '/cases/own/plan'; app.refresh();
  release(json({ demos })); await app.flush();
  assert.deepEqual(active(app), []);
  globalThis.navPath = '/cases/pinned/plan'; app.refresh(); await app.flush();
  assert.deepEqual(active(app), ['/examples']);
  assert.equal(calls.filter(p => p.endsWith('/demos')).length, 1);
  globalThis.navPath = '/cases/new'; app.refresh(); await app.flush();
  assert.deepEqual(active(app), []);
});
test('existing cached demo identity highlights immediately without fetching', async () => {
  put('examples:demos', demos);
  const app = deepMount(h(AppBar)); apps.push(app); globalThis.navPath = '/cases/pinned/origin'; app.refresh();
  assert.deepEqual(active(app), ['/examples']);
  await app.flush();
  assert.ok(!calls.some(p => p.endsWith('/demos')));
});
test('concurrent case bars share the lightweight identity request', async () => {
  let release;
  const pending = new Promise(resolve => { release = resolve; });
  globalThis.fetch = async url => { calls.push(String(url)); return String(url).endsWith('/demos') ? pending : json({email:null}); };
  const first = await bar('/cases/pinned/origin');
  const second = await bar('/cases/pinned/plan');
  assert.equal(calls.filter(p => p.endsWith('/demos')).length, 1);
  first.unmount();
  release(json({ demos })); await second.flush();
  assert.deepEqual(active(second), ['/examples']);
});
test('encoded pinned identities work and malformed routes remain unhighlighted', async () => {
  put('examples:demos', [{id:'encoded',pinned_case_id:'pin id'}, ...demos]);
  assert.deepEqual(active(await bar('/cases/pin%20id/origin')), ['/examples']);
  assert.deepEqual(active(await bar('/cases/%/origin')), []);
  assert.deepEqual(active(await bar('/cases/unseeded/origin')), []);
});
test('a failed demo list leaves a direct own route unhighlighted', async () => {
  globalThis.fetch = async url => String(url).endsWith('/demos') ? json({message:'unavailable'},503) : json({email:null});
  assert.deepEqual(active(await bar('/cases/own/origin')), []);
});
test('explicit sections and normal top-level routes retain their highlight', async () => {
  for (const [path, href] of [['/examples','/examples'], ['/triage','/examples'], ['/technical/method','/technical/method'], ['/technical/accuracy','/technical/accuracy']]) {
    assert.deepEqual(active(await bar(path)), [href]);
  }
  assert.deepEqual(active(await bar('/cases/pinned/origin', {active:'none'})), []);
});
