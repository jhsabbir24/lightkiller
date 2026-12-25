(() => {
  if (globalThis.__lightkiller) return;
  const send = globalThis.__lightkillerSend;
  const root = () => document.documentElement;
  let state = '';

  // Marks the page as handled, which releases the first-paint style.
  const mark = () => {
    if (state && root() && root().getAttribute('data-lightkiller') !== state) root().setAttribute('data-lightkiller', state);
  };
  const observer = new MutationObserver(() => {
    mark();
    observe();
  });
  const observe = () => {
    observer.disconnect();
    observer.observe(document, {childList: true});
    if (root()) observer.observe(root(), {attributes: true, attributeFilter: ['data-lightkiller']});
  };

  DarkReader.Plugins = {
    fetch: async (request) => {
      const r = await send({lightkiller: 'download', request: {url: request.url, responseType: request.responseType}});
      if (!r || r.error) throw new Error(r?.error || 'Download failed');
      return r.data;
    },
  };

  // An older copy of this extension may still be running in this page after an update.
  document.dispatchEvent(new CustomEvent('__lightkiller__takeover'));
  document.addEventListener('__lightkiller__takeover', () => {
    observer.disconnect();
    DarkReader.disable();
    __lightkillerLogos(false);
  });

  // The first-paint style stays until every stylesheet has its dark version. Otherwise
  // a page whose styles come from another host shows white for a moment.
  const settled = new WeakSet();
  for (const type of ['load', 'error']) {
    document.addEventListener(type, (e) => e.target instanceof HTMLLinkElement && settled.add(e.target), true);
  }
  const stylesPending = () =>
    document.readyState === 'loading' ||
    DarkReader.isBusy() ||
    [...document.querySelectorAll('link[rel~="stylesheet" i]')].some(
      (l) => !l.sheet && !l.disabled && !settled.has(l) && matchMedia(l.media || 'all').matches
    );
  async function untilStyled(limit = 3000) {
    const step = 40;
    let calm = 0;
    for (let spent = 0; spent < limit && calm < 2; ) {
      await new Promise((ok) => setTimeout(ok, step));
      // Pages opened in the background are recoloured only once they are shown.
      if (document.hidden) continue;
      spent += step;
      calm = stylesPending() ? 0 : calm + 1;
    }
  }

  let turn = 0;
  async function refresh() {
    const mine = ++turn;
    let r = null;
    try {
      r = await Promise.race([send({lightkiller: 'init'}), new Promise((ok) => setTimeout(ok, 2000, null))]);
    } catch {}
    if (mine !== turn) return;
    if (!r) {
      if (state) return;
      // The background did not answer: use the standard look rather than a blank one.
      r = {active: true, theme: {mode: 1, darkSchemeBackgroundColor: '#181a1b', darkSchemeTextColor: '#e8e6e3'}, fixes: null};
    }
    try {
      if (r.active) DarkReader.enable(r.theme, r.fixes);
      else DarkReader.disable();
      __lightkillerLogos(r.active, send);
    } catch (e) {
      console.warn('LightKiller:', e);
    }
    if (r.active && state !== 'on') {
      await untilStyled();
      if (mine !== turn) return;
    }
    state = r.active ? 'on' : 'off';
    mark();
    observe();
  }

  globalThis.__lightkiller = {refresh};
  refresh();
})();
