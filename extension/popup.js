const $ = (id) => document.getElementById(id);
let s, site;

async function show() {
  s = {...DEFAULTS, ...(await chrome.storage.local.get(DEFAULTS))};
  const [tab] = await chrome.tabs.query({active: true, currentWindow: true});
  site = siteOf(tab?.url);
  const off = !!site && isSiteOff(s, tab.url);
  $('title').textContent = s.on ? 'Dark mode is on' : s.main ? 'Light in this profile' : 'Dark mode is off';
  $('text').textContent = !s.linked ? 'Start the LightKiller app on this PC to use dark mode here.' : s.main && !s.on ? (s.profile ? `Profile “${s.profile}” stays light.` : 'This browser stays light.') : off ? `${site} stays light.` : 'The LightKiller app controls Windows and this browser together.';
  $('all').textContent = s.main ? 'Turn everything light' : 'Turn everything dark';
  $('all').hidden = $('app').hidden = !s.linked;
  const where = s.profile ? `profile “${s.profile}”` : 'this browser';
  $('here').hidden = !s.linked || !s.main;
  $('here').textContent = s.on ? `Keep ${where} light` : `Make ${where} dark`;
  $('site').hidden = !site || !s.on;
  $('site').textContent = off ? `Make ${site} dark` : `Keep ${site} light`;
}
$('all').addEventListener('click', () => chrome.runtime.sendMessage({toApp: {on: !s.main}}));
$('here').addEventListener('click', () => chrome.runtime.sendMessage({toApp: {here: !s.on}}));
$('app').addEventListener('click', () => chrome.runtime.sendMessage({toApp: {open: true}}));
$('site').addEventListener('click', () => chrome.storage.local.set({
  offSites: isSiteOff(s, `https://${site}`) ? s.offSites.filter((x) => site !== x && !site.endsWith('.' + x)) : [...s.offSites, site],
}));
chrome.storage.onChanged.addListener(show);
show();
