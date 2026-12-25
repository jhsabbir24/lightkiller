const THEME = {mode: 1, brightness: 100, contrast: 100, sepia: 0, darkSchemeBackgroundColor: '#181a1b', darkSchemeTextColor: '#e8e6e3'};
const DEFAULTS = {on: false, main: false, own: true, profile: '', linked: false, builtIn: false, offSites: []};

const siteOf = (url) => {
  try {
    const u = new URL(url);
    return /^https?:$/.test(u.protocol) ? u.hostname.replace(/^www\./, '') : '';
  } catch {
    return '';
  }
};

const isSiteOff = (s, url) => {
  const h = siteOf(url);
  return !!h && s.offSites.some((x) => h === x || h.endsWith('.' + x));
};
