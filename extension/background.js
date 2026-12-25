importScripts('shared.js');

const SCRIPT_FILES = ['before-engine.js', 'engine/darkreader.js', 'logos.js', 'content.js'];

async function getSettings() {
  return {...DEFAULTS, ...(await chrome.storage.local.get(DEFAULTS))};
}

/* ---------- Site specific corrections ---------- */

let fixesPromise;
const loadFixes = () =>
  (fixesPromise ??= fetch(chrome.runtime.getURL('engine/site-fixes.json')).then((r) => r.json()));

const patternCache = new Map();
const escapeRe = (t) => t.replace(/[.+?^${}()|[\]\\]/g, '\\$&');

function patternToRegExp(p) {
  let re = patternCache.get(p);
  if (re) return re;
  try {
    if (p.length > 2 && p.startsWith('/') && p.endsWith('/')) {
      re = new RegExp(p.slice(1, -1), 'i');
    } else {
      const clean = p.replace(/^\^?(\*|https?):\/\//, '').replace(/^\^/, '').replace(/^www\./, '');
      const exactEnd = clean.endsWith('$');
      const body = exactEnd ? clean.slice(0, -1) : clean;
      const slash = body.indexOf('/');
      const host = slash < 0 ? body : body.slice(0, slash);
      const path = slash < 0 ? '' : body.slice(slash).replace(/\/$/, '');
      const hostRe = host.startsWith('*.')
        ? '(?:[^/]+\\.)?' + escapeRe(host.slice(2)).replace(/\*/g, '[^/]+')
        : escapeRe(host).replace(/\*/g, '[^/]+');
      const pathRe = escapeRe(path).replace(/\*/g, '.*');
      re = new RegExp('^' + hostRe + pathRe + (exactEnd ? '/?$' : '(?:[/?#]|$)'), 'i');
    }
  } catch {
    re = /$^/;
  }
  patternCache.set(p, re);
  return re;
}

async function fixesFor(url) {
  const res = {invert: [], css: '', ignoreInlineStyle: [], ignoreImageAnalysis: [], ignoreCSSUrl: []};
  const add = (f) => {
    for (const k of Object.keys(res)) if (f[k]) res[k] = k === 'css' ? res.css + '\n' + f.css : res[k].concat(f[k]);
  };
  try {
    const all = await loadFixes();
    const target = url.replace(/^[a-z]+:\/\/(www\.)?/i, '');
    let best = null;
    let bestLength = 0;
    for (const f of all) {
      if (f.u[0] === '*') {
        add(f);
        continue;
      }
      for (const p of f.u) {
        if (p.length > bestLength && patternToRegExp(p).test(p.startsWith('/') ? url : target)) {
          best = f;
          bestLength = p.length;
        }
      }
    }
    if (best) add(best);
  } catch (e) {
    console.warn('site fixes unavailable', e);
  }
  res.css += '\nembed[type="application/pdf"][src="about:blank"] { filter: invert(100%) contrast(85%); }';
  return res;
}

/* ---------- Turning the scripts on and off ---------- */

async function register(s) {
  const old = await chrome.scripting.getRegisteredContentScripts();
  if (old.length) await chrome.scripting.unregisterContentScripts();
  const pages = ['http://*/*', 'https://*/*', 'file:///*'];
  const off = s.offSites.flatMap((h) => (/^[\d.]+$|^\[|^[^.]+$/.test(h) ? [`*://${h}/*`] : [`*://*.${h}/*`]));
  const light = s.on ? off : pages;
  if (s.builtIn && light.length) {
    await chrome.scripting.registerContentScripts([{id: 'light', css: ['stay-light.css'], matches: light, allFrames: true, runAt: 'document_start'}]);
  }
  if (!s.on) return;
  const common = {
    matches: pages,
    excludeMatches: off,
    allFrames: true,
    matchOriginAsFallback: false,
    runAt: 'document_start',
    persistAcrossSessions: true,
  };
  await chrome.scripting.registerContentScripts([
    {...common, id: 'page', js: ['engine/page-proxy.js'], world: 'MAIN'},
    {...common, id: 'dark', js: SCRIPT_FILES, css: ['first-paint.css']},
  ]);
}

async function updateTab(tab, s) {
  if (!/^(https?|file):/.test(tab.url || '')) return;
  const active = s.on && !isSiteOff(s, tab.url);
  const target = {tabId: tab.id, allFrames: true};
  try {
    const light = {target, files: ['stay-light.css']};
    await chrome.scripting.removeCSS(light);
    if (!active && s.builtIn) await chrome.scripting.insertCSS(light);
    const frames = await chrome.scripting.executeScript({
      target,
      injectImmediately: true,
      func: () => (globalThis.__lightkiller ? (globalThis.__lightkiller.refresh(), true) : false),
    });
    const missing = frames.filter((f) => !f.result).map((f) => f.frameId);
    if (!active || !missing.length) return;
    const t = {tabId: tab.id, frameIds: missing};
    await chrome.scripting.executeScript({target: t, injectImmediately: true, world: 'MAIN', files: ['engine/page-proxy.js']});
    await chrome.scripting.executeScript({target: t, injectImmediately: true, files: SCRIPT_FILES});
  } catch {
    // Browser-owned pages (web store, error pages) refuse scripts.
  }
}

async function applyNow() {
  const s = await getSettings();
  await register(s);
  const tabs = await chrome.tabs.query({});
  await Promise.all(tabs.map((t) => updateTab(t, s)));
}

// Changes run one after another, so quick slider moves never overlap.
let running = null;
let again = false;
function apply() {
  if (running) {
    again = true;
    return running;
  }
  running = (async () => {
    do {
      again = false;
      await applyNow().catch((e) => console.error(e));
    } while (again);
    running = null;
  })();
  return running;
}

chrome.storage.onChanged.addListener((c) => (c.on || c.builtIn || c.offSites) && apply());

/* ---------- The LightKiller app decides when it is dark ---------- */

let port = null;
let linking = false;
let tries = 0;

async function link() {
  if (port || linking) return;
  linking = true;
  // The app looks for this mark on the disk to learn which profile this is.
  const mark = crypto.randomUUID();
  await chrome.storage.local.set({mark});
  linking = false;
  const p = (port = chrome.runtime.connectNative('com.lightkiller.host'));
  p.onMessage.addListener((m) => {
    tries = 0;
    if (m.version !== chrome.runtime.getManifest().version && m.version !== triedVersion) {
      triedVersion = m.version; // the app was updated, and this folder with it
      chrome.storage.local.set({triedVersion}).then(() => chrome.runtime.reload());
      return;
    }
    chrome.storage.local.set({linked: true, on: m.on, main: m.main, own: m.own, profile: m.profile, builtIn: m.builtIn});
  });
  p.onDisconnect.addListener(() => {
    const missing = /not found/i.test(chrome.runtime.lastError?.message || '');
    port = null;
    chrome.storage.local.set(missing ? {linked: false, on: false, main: false} : {linked: false});
    if (tries++ < 5) setTimeout(link, 3000); // the app is being updated
  });
  p.postMessage({mark, browser: /Edg\//.test(navigator.userAgent) ? 'edge' : navigator.brave ? 'brave' : /Vivaldi/.test(navigator.userAgent) ? 'vivaldi' : 'chrome'});
}

let triedVersion = '';
chrome.storage.local.get('triedVersion').then((x) => {
  triedVersion = x.triedVersion || '';
  link();
});
chrome.alarms.create('link', {periodInMinutes: 1});
chrome.alarms.onAlarm.addListener(link);
chrome.runtime.onStartup.addListener(apply);
chrome.runtime.onInstalled.addListener(apply);

/* ---------- Requests from pages ---------- */

async function init(sender) {
  const s = await getSettings();
  const url = sender.url || '';
  if (!s.on || isSiteOff(s, sender.tab?.url || url)) return {active: false};
  return {active: true, theme: THEME, fixes: await fixesFor(url)};
}

// Stylesheets and background images on other hosts, which the page itself may not read.
async function download({url, responseType}) {
  if (!/^https?:/.test(url)) throw new Error('Unsupported address');
  const r = await fetch(url, {cache: 'force-cache', credentials: 'omit', signal: AbortSignal.timeout(15000)});
  if (!r.ok) throw new Error('HTTP ' + r.status);
  const type = r.headers.get('content-type') || '';
  if (responseType !== 'data-url') {
    if (!/^text\/css/i.test(type)) throw new Error('Not a stylesheet');
    return r.text();
  }
  if (!/^image\//i.test(type)) throw new Error('Not an image');
  const bytes = new Uint8Array(await r.arrayBuffer());
  let bin = '';
  for (let i = 0; i < bytes.length; i += 32768) bin += String.fromCharCode(...bytes.subarray(i, i + 32768));
  return `data:${type};base64,${btoa(bin)}`;
}

chrome.runtime.onMessage.addListener((msg, sender, reply) => {
  if (sender.id !== chrome.runtime.id) return;
  if (msg?.toApp && sender.url?.startsWith(chrome.runtime.getURL(''))) port?.postMessage(msg.toApp);
  if (msg?.lightkiller === 'init') {
    init(sender).then(reply, () => reply(null));
    return true;
  }
  if (msg?.lightkiller === 'download') {
    download(msg.request).then(
      (data) => reply({data}),
      (e) => reply({error: String(e.message || e)})
    );
    return true;
  }
});
