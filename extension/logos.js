// Dark logos on a transparent background vanish on a dark page. This finds them by their
// pixels and lifts only their dark parts, so brand colours stay as they are.
globalThis.__lightkillerLogos ??= (() => {
  const NS = 'http://www.w3.org/2000/svg';
  const FILTERS = `
    <filter id="lightkiller-lift" color-interpolation-filters="sRGB" x="0" y="0" width="1" height="1">
      <feColorMatrix type="matrix" values=".8 .7 .35 0 0  .8 .7 .35 0 0  .8 .7 .35 0 0  0 0 0 1 0"/>
      <feComponentTransfer result="lift">${['R', 'G', 'B'].map((c) => `<feFunc${c} type="table" tableValues=".92 .8 .64 .56 .22 0"/>`).join('')}</feComponentTransfer>
      <feBlend in="SourceGraphic" in2="lift" mode="screen"/>
      <feComposite in2="SourceGraphic" operator="in"/>
    </filter>
    <filter id="lightkiller-flip" color-interpolation-filters="sRGB" x="0" y="0" width="1" height="1">
      <feColorMatrix type="matrix" values="-1 0 0 0 1  0 -1 0 0 1  0 0 -1 0 1  0 0 0 1 0"/>
      <feColorMatrix type="hueRotate" values="180"/>
      <feComponentTransfer>${['R', 'G', 'B'].map((c) => `<feFunc${c} type="linear" slope=".9" intercept=".1"/>`).join('')}</feComponentTransfer>
    </filter>`;
  const answers = new Map(); // address -> what to do
  const changed = new Set();
  let send, holder, observer, on = false;

  const linear = (v) => (v <= 10.31 ? v / 3294.6 : ((v / 255 + 0.055) / 1.055) ** 2.4);

  function judge(source, w, h) {
    const scale = Math.min(1, 160 / Math.max(w, h));
    const cw = Math.max(1, Math.round(w * scale)), ch = Math.max(1, Math.round(h * scale));
    const cx = new OffscreenCanvas(cw, ch).getContext('2d', {willReadFrequently: true});
    cx.drawImage(source, 0, 0, cw, ch);
    const d = cx.getImageData(0, 0, cw, ch).data; // throws for images from other hosts
    let clear = 0, solid = 0, dark = 0, white = 0;
    const colours = new Map();
    for (let i = 0; i < d.length; i += 4) {
      if (d[i + 3] < 30) { clear++; continue; }
      if (d[i + 3] < 220) continue;
      solid++;
      const l = 0.2126 * linear(d[i]) + 0.7152 * linear(d[i + 1]) + 0.0722 * linear(d[i + 2]);
      if (l < 0.19) dark++;
      if (l > 0.88) white++;
      const c = (d[i] >> 5) << 6 | (d[i + 1] >> 5) << 3 | d[i + 2] >> 5;
      colours.set(c, (colours.get(c) || 0) + 1);
    }
    if (solid < 8) return '';
    const main = [...colours.values()].sort((a, b) => b - a).slice(0, 6).reduce((a, b) => a + b, 0) / solid;
    if (main < 0.8) return ''; // a photo or a drawing with many shades
    const all = cw * ch;
    if (clear / all > 0.1) return dark / solid > 0.1 ? 'lift' : '';
    const corner = (x, y) => { const i = 4 * (y * cw + x); return d[i + 3] > 220 && Math.min(d[i], d[i + 1], d[i + 2]) > 245; };
    const boxed = corner(0, 0) && corner(cw - 1, 0) && corner(0, ch - 1) && corner(cw - 1, ch - 1);
    return boxed && w / h > 1.5 && white / solid > 0.45 ? 'flip' : '';
  }

  // A logo can also be the background of an empty element.
  function backdrop(el) {
    if (el.firstElementChild || el.textContent.trim() || el.clientWidth < 12 || el.clientHeight < 12) return '';
    const image = getComputedStyle(el).backgroundImage;
    return image.startsWith('url("') && image.endsWith('")') && !image.includes(', url(') ? image.slice(5, -2) : '';
  }

  async function open(url) {
    const r = await send({lightkiller: 'download', request: {url, responseType: 'data-url'}});
    if (!r?.data) throw new Error('no image');
    const type = r.data.slice(5, r.data.indexOf(';'));
    if (!type.startsWith('image/svg')) {
      const bytes = Uint8Array.from(atob(r.data.slice(r.data.indexOf(',') + 1)), (c) => c.charCodeAt(0));
      return createImageBitmap(new Blob([bytes], {type}));
    }
    const img = new Image();
    img.src = r.data;
    await img.decode();
    return img;
  }

  async function decide(el, url) {
    let img = el;
    if (!(el instanceof HTMLImageElement)) {
      img = new Image();
      img.src = url;
      await img.decode().catch(() => {}); // the page may forbid it, then open() helps
      if (!img.naturalWidth) {
        const copy = await open(url);
        return judge(copy, copy.naturalWidth || copy.width || 100, copy.naturalHeight || copy.height || 100);
      }
    }
    const w = img.naturalWidth || img.width, h = img.naturalHeight || img.height;
    if (!w || !h) return '';
    try {
      return judge(img, w, h);
    } catch {
      if (!/^https?:/.test(url)) return '';
      const copy = await open(url);
      return judge(copy, copy.naturalWidth || copy.width || w, copy.naturalHeight || copy.height || h);
    }
  }

  function undo(img) {
    if (img.dataset.lightkillerLogo === undefined) return;
    img.style.removeProperty('filter');
    delete img.dataset.lightkillerLogo;
    changed.delete(img);
  }

  const address = (el) => (el instanceof HTMLImageElement ? el.currentSrc || el.src : backdrop(el));

  async function check(img) {
    if (!on || !img.isConnected || img instanceof HTMLImageElement && !img.complete) return;
    const url = address(img);
    if (!url || img.clientWidth > 700 || img.clientHeight > 260) return;
    let answer = answers.get(url);
    if (answer === undefined) {
      answer = decide(img, url).catch(() => '');
      if (answers.size > 500) answers.clear();
      answers.set(url, answer);
    }
    answer = await answer;
    if (!on || address(img) !== url) return;
    if (!answer) return undo(img);
    if (!holder?.isConnected) {
      holder = document.createElementNS(NS, 'svg');
      holder.setAttribute('width', 0);
      holder.setAttribute('height', 0);
      holder.setAttribute('aria-hidden', 'true');
      holder.style.cssText = 'position:absolute!important;width:0!important;height:0!important';
      holder.append(...new DOMParser().parseFromString(`<svg xmlns="${NS}">${FILTERS}</svg>`, 'image/svg+xml').documentElement.children);
      document.documentElement.append(holder);
    }
    img.dataset.lightkillerLogo = answer;
    img.style.setProperty('filter', `url("#lightkiller-${answer}")`, 'important');
    changed.add(img);
  }

  // Reading styles costs time, so empty elements wait for a quiet moment.
  let waiting = new Set();
  function later(root) {
    if (!waiting.size) requestIdleCallback(work, {timeout: 1500});
    waiting.add(root);
  }
  function work() {
    const roots = waiting;
    waiting = new Set();
    for (const r of roots) for (const el of [r, ...r.querySelectorAll('a, i, span, div, h1, button')]) {
      if (/^(A|I|SPAN|DIV|H1|BUTTON)$/.test(el.tagName) && !el.firstElementChild && backdrop(el)) check(el);
    }
  }

  const loaded = (e) => e.target instanceof HTMLImageElement && check(e.target);

  return (active, sender) => {
    send = sender || send;
    if (active === on) return;
    on = active;
    if (on) {
      document.addEventListener('load', loaded, true);
      const scan = () => {
        document.querySelectorAll('img').forEach(check);
        if (document.body) later(document.body);
      };
      if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', scan, {once: true});
      scan();
      addEventListener('load', scan, {once: true});
      setTimeout(scan, 2500); // styles that arrived late
      // Images from the cache can be complete before they are added to the page.
      observer = new MutationObserver((list) => {
        for (const m of list) for (const n of m.addedNodes) {
          if (n.nodeType !== 1) continue;
          if (n instanceof HTMLImageElement) check(n);
          else later(n);
          if (n.firstElementChild) n.querySelectorAll('img').forEach(check);
        }
      });
      observer.observe(document, {childList: true, subtree: true});
    } else {
      document.removeEventListener('load', loaded, true);
      observer?.disconnect();
      for (const img of [...changed]) undo(img);
      holder?.remove();
    }
  };
})();
