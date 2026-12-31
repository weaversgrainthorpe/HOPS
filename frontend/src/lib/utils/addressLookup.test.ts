import { describe, it, expect } from 'vitest';
import { SIGNED_OUT_TEXT } from './errors';
import { FOUND_ICON_NOTE, ICON_NONE_USABLE, PAGE_ICON_NOT_FOR_ROW, applyLookup, foundIcon, lookupIcon, settleAddLookup, addLookupFailedMessage, lookupMessage, lookupTarget, shouldLookUp, lookupFailedMessage, lookupStillApplies, withHttps, type LookupResult } from './addressLookup';

const app: LookupResult = { host: 'pi.lan', reached: true, name: 'Pi-hole', nameSource: 'app', app: 'Pi-hole', iconUrl: '/api/icons/dashboard/pi-hole.svg', iconRef: 'app:pi-hole' };
const title: LookupResult = { host: 'nas.lan', reached: true, name: 'My NAS', nameSource: 'title' };
const host: LookupResult = { host: 'nas.lan', reached: true, name: 'Nas', nameSource: 'host' };
const down: LookupResult = { host: 'nas.lan', reached: false, error: 'no answer within 5 seconds' };
const empty = { name: '', icon: '' };

describe('what is looked up', () => {
  it('an absolute http(s) address with a host, when it changed since the last lookup', () => {
    expect(lookupTarget('http://nas.lan:5000/x')).toEqual({ url: 'http://nas.lan:5000/x', host: 'nas.lan' });
    expect(lookupTarget('https://[fd00::1]/')?.host).toBe('fd00::1');
    for (const bad of ['', 'nas.lan', 'ftp://x/', 'ssh://pi@nas', 'javascript:alert(1)', 'http://']) expect(lookupTarget(bad)).toBeNull();
    expect(shouldLookUp('http://a.lan/', '')).toBe(true);
    expect(shouldLookUp('http://a.lan/', 'http://a.lan/')).toBe(false);
    expect(shouldLookUp(' http://a.lan/ ', 'http://a.lan/')).toBe(false);
    expect(shouldLookUp('http://b.lan/', 'http://a.lan/')).toBe(true);
    expect(shouldLookUp('nas', '')).toBe(false);
  });
});

describe('the overwrite rule: never what the admin typed or picked', () => {
  it('fills an empty name and no icon', () => {
    const r = applyLookup(empty, null, app);
    // The app's icon as the pointer a tile holds: its key (phase 3.2b step 12).
    expect(r.fields).toEqual({ name: 'Pi-hole', icon: 'app:pi-hole' });
    expect(r.filled).toEqual({ name: true, icon: true });
    expect(r.suggested).toEqual({ name: 'Pi-hole', icon: 'app:pi-hole' });
  });

  it('keeps a typed name and a picked icon', () => {
    const r = applyLookup({ name: 'My router', icon: 'mdi:router' }, null, app);
    expect(r.fields).toEqual({ name: 'My router', icon: 'mdi:router' });
    expect(r.filled).toEqual({ name: false, icon: false });
  });

  it("replaces HOPS's own previous suggestion (the address changed), never an edited one", () => {
    const first = applyLookup(empty, null, app);
    const second = applyLookup(first.fields, first.suggested, { ...app, host: 'jf.lan', name: 'Jellyfin', app: 'Jellyfin', iconUrl: '/api/icons/dashboard/jellyfin.svg', iconRef: 'app:jellyfin' });
    expect(second.fields).toEqual({ name: 'Jellyfin', icon: 'app:jellyfin' });
    // The admin edits the name: the next lookup keeps it, but may still replace the icon it suggested.
    const edited = { ...second.fields, name: 'Films' };
    const third = applyLookup(edited, second.suggested, app);
    expect(third.fields.name).toBe('Films');
    expect(third.fields.icon).toBe('app:pi-hole');
    expect(third.filled).toEqual({ name: false, icon: true });
  });

  it('a title or host name fills only the name; the icon is left as it is', () => {
    const r = applyLookup({ name: '', icon: 'mdi:nas' }, null, title);
    expect(r.fields).toEqual({ name: 'My NAS', icon: 'mdi:nas' });
    expect(r.filled).toEqual({ name: true, icon: false });
  });

  // Task 9.30, A30-4: as Add to HOPS (settleAddLookup): an icon HOPS filled in for the address before never stays for
  // another site that has none, and the line says to pick one.
  it("an icon HOPS filled in for the address before goes when the new site has none, and the line says so", () => {
    const nas: LookupResult = { host: 'nas.lan', reached: true, name: 'My NAS', nameSource: 'title', iconUrl: 'data:image/png;base64,AAAA', iconSource: 'page' };
    const printer: LookupResult = { host: 'printer.lan', reached: true, name: 'Printer', nameSource: 'title' };
    const says = `Name filled in from the page title. ${ICON_NONE_USABLE}`;
    for (const before of [nas, app]) {
      const first = applyLookup(empty, null, before);
      const r = applyLookup(first.fields, first.suggested, printer);
      expect(r.fields).toEqual({ name: 'Printer', icon: '' });
      expect(r.suggested).toEqual({ name: 'Printer' });
      expect(lookupMessage(printer, r.filled)).toBe(says);
      expect(settleAddLookup(first.fields, first.fields, printer).fields).toEqual(r.fields); // the same by both routes
    }
    // The new site is an app HOPS knows but has no icon for: never "your icon was kept".
    const own: LookupResult = { host: 'x.lan', reached: true, name: 'Lab', nameSource: 'app', app: 'Lab' };
    const first = applyLookup(empty, null, app);
    expect(lookupMessage(own, applyLookup(first.fields, first.suggested, own).filled)).toBe(`Name filled in from x.lan (Lab). ${ICON_NONE_USABLE}`);
    const named = { ...first.fields, name: 'Mine' };
    expect(lookupMessage(own, applyLookup(named, first.suggested, own).filled)).toBe(`Lab recognised at x.lan; your name was kept. ${ICON_NONE_USABLE}`);
    // Not reached: nothing changes. One the admin picked: kept.
    expect(applyLookup(first.fields, first.suggested, down).fields).toEqual(first.fields);
    expect(applyLookup({ name: 'My NAS', icon: 'mdi:nas' }, { name: 'My NAS', icon: 'app:pi-hole' }, printer).fields).toEqual({ name: 'Printer', icon: 'mdi:nas' });
  });

  it('a public site with a shipped icon (google.com) fills the icon too, never over a picked one', () => {
    const site: LookupResult = { host: 'www.google.com', reached: true, name: 'Google', nameSource: 'title', iconUrl: '/api/icons/dashboard/google.svg', iconRef: 'app:google' };
    const r = applyLookup(empty, null, site);
    expect(r.fields).toEqual({ name: 'Google', icon: 'app:google' });
    expect(r.filled).toEqual({ name: true, icon: true });
    expect(lookupMessage(site, r.filled)).toBe('Name filled in from the page title; icon filled in');
    const kept = applyLookup({ name: '', icon: 'mdi:magnify' }, null, site);
    expect(kept.fields.icon).toBe('mdi:magnify');
    expect(lookupMessage(site, kept.filled)).toBe('Name filled in from the page title; your icon was kept');
  });

  it('an existing tile whose address changes: its own name and icon are kept', () => {
    const r = applyLookup({ name: 'Router', icon: 'yours:4' }, null, app);
    expect(r.fields).toEqual({ name: 'Router', icon: 'yours:4' });
  });

  // Phase 3.4 (R3.2b step 12 carry-over): a page's own icon is offered again, as the page's own icon (`found`, a
  // data: address), never as a pointer; it becomes one of your icons (`yours:<id>`) only when the tile is saved.
  it("a page's own icon is offered as the page's own (found), not as a pointer, and said where it goes", () => {
    const page: LookupResult = { host: 'box.example.lan', reached: true, name: 'Box', nameSource: 'title',
      iconUrl: 'data:image/png;base64,AAAA', iconSource: 'page' };
    expect(lookupIcon(page)).toBe('');
    expect(foundIcon(page)).toBe('data:image/png;base64,AAAA');
    const r = applyLookup(empty, null, page);
    expect(r.fields).toEqual({ name: 'Box', icon: '', found: 'data:image/png;base64,AAAA' });
    expect(r.filled).toEqual({ name: true, icon: true });
    expect(lookupMessage(page, r.filled)).toBe(`Name filled in from the page title; icon: ${FOUND_ICON_NOTE}`);
    expect(FOUND_ICON_NOTE).toBe("the page's own icon, added to Discovered in Settings › Icons when the tile is saved");
    // A later lookup with a set icon or an app's replaces it; one the admin chose is never replaced.
    const next = applyLookup(r.fields, r.suggested, app);
    expect(next.fields.icon).toBe('app:pi-hole');
    expect(next.fields.found ?? '').toBe('');
    const kept = applyLookup({ name: '', icon: 'mdi:server' }, null, page);
    expect(kept.fields).toEqual({ name: 'Box', icon: 'mdi:server' });
    expect(kept.filled.icon).toBe(false);
  });

  it("a page's own icon that isn't a picture in the answer (not reached, not data:image) is never offered", () => {
    const odd: LookupResult = { host: 'box.example.lan', reached: true, name: 'Box', nameSource: 'title',
      iconUrl: 'https://box.example.lan/favicon.ico', iconSource: 'page' };
    expect(foundIcon(odd)).toBe('');
    const r = applyLookup(empty, null, odd);
    expect(r.fields).toEqual({ name: 'Box', icon: '' });
    expect(lookupMessage(odd, r.filled)).toBe(`Name filled in from the page title. ${ICON_NONE_USABLE}`);
    expect(foundIcon({ ...odd, reached: false, iconUrl: 'data:image/png;base64,AAAA' })).toBe('');
  });

  it('lookupIcon: the server\'s own pointer (iconRef), as sent; none when not reached', () => {
    expect(lookupIcon({ ...app, iconUrl: undefined, icon: 'mdi:pi-hole', iconRef: 'mdi:pi-hole' })).toBe('mdi:pi-hole');
    expect(lookupIcon(app)).toBe('app:pi-hole');
    expect(lookupIcon({ host: 'x', reached: false, icon: 'mdi:x', iconRef: 'mdi:x' })).toBe('');
  });

  it('not reached: nothing is filled', () => {
    const r = applyLookup(empty, null, down);
    expect(r.fields).toEqual(empty);
    expect(r.filled).toEqual({ name: false, icon: false });
  });

  it('an Iconify icon replaces an app icon it suggested, and the other way round', () => {
    const first = applyLookup(empty, null, { ...app, iconUrl: undefined, icon: 'mdi:pi-hole', iconRef: 'mdi:pi-hole' });
    expect(first.fields).toEqual({ name: 'Pi-hole', icon: 'mdi:pi-hole' });
    const second = applyLookup(first.fields, first.suggested, app);
    expect(second.fields).toEqual({ name: 'Pi-hole', icon: 'app:pi-hole' });
  });
});

describe('the status line: never silent', () => {
  it('says what was filled and from where', () => {
    expect(lookupMessage(app, { name: true, icon: true })).toBe('Name and icon filled in from pi.lan');
    expect(lookupMessage(title, { name: true, icon: false })).toBe('Name filled in from the page title');
    expect(lookupMessage(app, { name: false, icon: false })).toBe('Pi-hole recognised at pi.lan; your name and icon were kept');
  });

  it('"could not reach" and "reached, nothing recognised" are different lines', () => {
    expect(lookupMessage(down, { name: false, icon: false })).toBe(
      "Couldn't reach nas.lan — fill in the name and icon yourself. (no answer within 5 seconds)"
    );
    expect(lookupMessage(host, { name: true, icon: false })).toBe("Reached nas.lan but didn't recognise it — name filled in from its host name");
  });

  // Task 5.A8b, W1 and W3: "couldn't reach", "sends visitors to a place that doesn't answer" and "answered, but not
  // over https" are three different lines; the address keeps its port.
  it('names the port it couldn\'t reach, and never says "Couldn\'t reach" of an address that answered', () => {
    expect(lookupMessage({ host: '127.0.0.1', address: '127.0.0.1:8123', reached: false, error: 'nothing is listening at that address' }, { name: false, icon: false }))
      .toBe("Couldn't reach 127.0.0.1:8123 — fill in the name and icon yourself. (nothing is listening at that address)");
    const sentOn: LookupResult = { host: '127.0.0.1', address: '127.0.0.1:5000', reached: false, answered: true,
      error: '127.0.0.1:5000 sends visitors to http://127.0.0.1:8999 (port 8999), which didn\'t answer (nothing is listening at that address); check that the service at that address is running' };
    expect(lookupMessage(sentOn, { name: false, icon: false })).toBe(`${sentOn.error} — fill in the name and icon yourself.`);
    const plain: LookupResult = { host: '127.0.0.1', address: '127.0.0.1:3000', reached: false, answered: true,
      error: '127.0.0.1:3000 answered, but not over https; start the address with http://' };
    expect(lookupMessage(plain, { name: false, icon: false })).toBe('127.0.0.1:3000 answered, but not over https; start the address with http:// — fill in the name and icon yourself.');
    expect(lookupMessage(plain, { name: false, icon: false })).not.toMatch(/Couldn't reach/);
    const empty = { name: '', icon: '' };
    expect(settleAddLookup(empty, empty, plain).message).toBe('127.0.0.1:3000 answered, but not over https; start the address with http://. Choose a name and icon yourself.');
  });

  it('says which step of the name order gave the name: a host name (in full), or only the address', () => {
    expect(lookupMessage({ host: '192.0.2.5', reached: true, name: 'Nas', nameSource: 'host', nameDetail: 'nas.home.lan' }, { name: true, icon: false }))
      .toBe("Reached 192.0.2.5 but didn't recognise it — name filled in from its host name, nas.home.lan");
    expect(lookupMessage({ host: '192.0.2.5', reached: true, name: '192.0.2.5', nameSource: 'address' }, { name: true, icon: false }))
      .toBe("Reached 192.0.2.5 but didn't recognise it, and found no title or host name — name filled in from the address");
    // HOPS couldn't ask DNS: never "no host name"; the reason is said.
    expect(lookupMessage({ host: '192.0.2.5', reached: true, name: '192.0.2.5', nameSource: 'address', warnings: ["The address's host name couldn't be looked up (DNS didn't answer in time)"] }, { name: true, icon: false }))
      .toBe("Reached 192.0.2.5 but didn't recognise it, and found no title — name filled in from the address (Not every check could run: The address's host name couldn't be looked up (DNS didn't answer in time))");
  });

  it('a check that could not run is said too', () => {
    expect(lookupMessage({ ...title, warnings: ['The detectors could not be read: x'] }, { name: true, icon: false })).toContain(
      'Not every check could run: The detectors could not be read: x'
    );
  });

  it('a failed request is not a failed reach', () => {
    expect(lookupFailedMessage('nas.lan', new Error('Too many address lookups'))).toBe("Couldn't look up nas.lan: Too many address lookups");
  });
});

// Recognising apps by their icon was removed (3.2): a recognised app is said one way, with no icon wording.
describe('the status line: no icon recognition', () => {
  it('a recognised app is "filled in from", never "Matched by its icon"', () => {
    const app: LookupResult = {
      host: 'media.example.lan', reached: true, name: 'Sonarr', nameSource: 'app', app: 'Sonarr',
      iconUrl: '/api/icons/dashboard/sonarr.svg', iconRef: 'app:sonarr', iconSource: 'app'
    };
    expect(lookupMessage(app, { name: true, icon: true })).toBe('Name and icon filled in from media.example.lan');
    expect(settleAddLookup(empty, empty, app).message).not.toMatch(/icon looks|Matched by its icon/);
  });
});

// A site icon HOPS couldn't get or read is said in plain words, in the same place the old icon check
// said it; a site with no icon (iconProblem absent) says nothing about its icon.
describe('the status line: an icon HOPS could not use', () => {
  const base: LookupResult = { host: 'box.example.lan', reached: true, name: 'Box', nameSource: 'title' };
  it('unfetched', () => {
    expect(lookupMessage({ ...base, iconProblem: 'unfetched' }, { name: true, icon: false })).toBe(
      "Name filled in from the page title. This site has no icon HOPS can use. Pick one under Icon below."
    );
  });
  it('unreadable', () => {
    expect(lookupMessage({ ...base, iconProblem: 'unreadable' }, { name: true, icon: false })).toBe(
      "Name filled in from the page title. This site has no icon HOPS can use. Pick one under Icon below."
    );
    expect(lookupMessage({ ...base, nameSource: 'host', nameDetail: 'box.example.lan', iconProblem: 'unreadable' }, { name: true, icon: false })).toBe(
      "Reached box.example.lan but didn't recognise it — name filled in from its host name, box.example.lan. This site has no icon HOPS can use. Pick one under Icon below."
    );
  });
  it('absent: nothing said about the icon', () => {
    expect(lookupMessage(base, { name: true, icon: false })).toBe('Name filled in from the page title');
  });
  it('not said when an icon (or No icon) is already set: there is nothing to choose', () => {
    expect(lookupMessage({ ...base, iconProblem: 'unreadable' }, { name: true, icon: false, iconSet: true })).toBe('Name filled in from the page title');
  });
});

// R3.7b (b17 owed): a Discovery row's Edit… never takes the looked-up page's own picture (Add uses only the icon of
// the page the scan found), so its status line never says the picture goes to Discovered when the tile is saved.
describe("a Discovery row's Edit…: a looked-up page's own icon isn't taken", () => {
  const page: LookupResult = { host: 'box.example.lan', reached: true, name: 'Box', nameSource: 'title',
    iconUrl: 'data:image/png;base64,AAAA', iconSource: 'page' };
  const row = { takesPageIcon: false };
  it('nothing is offered and the line says what to do instead', () => {
    const r = applyLookup(empty, null, page, row);
    expect(r.fields).toEqual({ name: 'Box', icon: '' });
    expect(r.filled).toEqual({ name: true, icon: false });
    const line = lookupMessage(page, r.filled, row);
    expect(line).toBe(`Name filled in from the page title. ${PAGE_ICON_NOT_FOR_ROW}`);
    expect(line).not.toContain('Discovered');
    expect(line).not.toContain('your icon was kept');
    expect(PAGE_ICON_NOT_FOR_ROW).toBe("HOPS can only use the icon of the page the scan found, not this address's own icon. Pick one under Icon below.");
  });
  it('an icon already set is kept, and nothing more is said', () => {
    const r = applyLookup({ name: '', icon: 'mdi:server' }, null, page, row);
    expect(r.fields.icon).toBe('mdi:server');
    expect(lookupMessage(page, { ...r.filled, iconSet: true }, row)).toBe('Name filled in from the page title; your icon was kept');
  });
  it("an icon HOPS has (an app's or a site's) is still filled in", () => {
    const r = applyLookup(empty, null, app, row);
    expect(r.fields).toEqual({ name: 'Pi-hole', icon: 'app:pi-hole' });
    expect(lookupMessage(app, r.filled, row)).toBe('Name and icon filled in from pi.lan');
  });
});

describe('a finished lookup still applies only to the same link address', () => {
  it('drops it when the address or the tile type changed meanwhile', () => {
    expect(lookupStillApplies('link', 'http://a.lan/', 'http://a.lan/')).toBe(true);
    expect(lookupStillApplies('link', ' http://a.lan/ ', 'http://a.lan/')).toBe(true);
    expect(lookupStillApplies('link', 'http://b.lan/', 'http://a.lan/')).toBe(false);
    expect(lookupStillApplies('link', 'http://a.la', 'http://a.lan/')).toBe(false);
    expect(lookupStillApplies('link', '', 'http://a.lan/')).toBe(false);
    expect(lookupStillApplies('note', 'http://a.lan/', 'http://a.lan/')).toBe(false);
    expect(lookupStillApplies('ssh', 'http://a.lan/', 'http://a.lan/')).toBe(false);
  });
});

describe('withHttps', () => {
  it('puts https:// before a bare address, a host:port, or a host:port/path', () => {
    expect(withHttps('nas.example.lan')).toBe('https://nas.example.lan');
    expect(withHttps('  nas.example.lan/admin ')).toBe('https://nas.example.lan/admin');
    expect(withHttps('nas.example.lan:5000')).toBe('https://nas.example.lan:5000');
    expect(withHttps('localhost:8080/admin')).toBe('https://localhost:8080/admin');
    expect(withHttps('192.0.2.7:81')).toBe('https://192.0.2.7:81');
  });

  it('leaves empty, whitespace and any address with a scheme as typed', () => {
    for (const v of [undefined, '', '   ', 'http://nas.example.lan', 'HTTPS://nas.example.lan', 'ssh://nas.example.lan',
      'javascript:alert(1)', 'mailto:me@example.invalid', 'localhost:', 'nas.example.lan:50a']) {
      expect(withHttps(v)).toBeNull();
    }
  });

  it('leaves a scheme typed without its colon, and a leading // or backslash, for the field to explain', () => {
    for (const v of ['http//192.0.2.1', 'HTTPS//nas.example.lan', '//nas.example.lan', '\\\\nas', '\\nas\\share']) {
      expect(withHttps(v)).toBeNull();
    }
  });
});

describe('Add to HOPS: the lookup decides, as in the tile dialog', () => {
  const page = { name: 'Proxmox Virtual Environment', icon: '' };
  const app: LookupResult = { host: 'pve.example.lan', reached: true, name: 'Proxmox', nameSource: 'app', app: 'Proxmox', iconUrl: '/api/icons/dashboard/proxmox.svg', iconRef: 'app:proxmox' };

  it("replaces the bookmark's title and icon with the lookup's", () => {
    const r = settleAddLookup(page, page, app);
    expect(r.fields).toEqual({ name: 'Proxmox', icon: 'app:proxmox' });
    expect(r.failed).toBe(false);
    expect(r.message).toBe('Name and icon filled in from pve.example.lan');
  });

  it('a page HOPS does not know gets the default icon, as in the tile dialog, and says so', () => {
    const r = settleAddLookup(page, page, { host: 'pve.example.lan', reached: true, name: 'PVE', nameSource: 'title' });
    expect(r.fields).toEqual({ name: 'PVE', icon: '' });
    expect(r.message).toContain("HOPS knows no icon for it and couldn't fetch one from the page, so the tile gets the default icon: choose one with Edit icon");
  });

  it("a page whose only icon is its own: offered as the page's own icon, said where it goes", () => {
    const own: LookupResult = { host: 'pve.example.lan', reached: true, name: 'PVE', nameSource: 'title',
      iconUrl: 'data:image/png;base64,AAAA', iconSource: 'page' };
    const r = settleAddLookup(page, page, own);
    expect(r.fields).toEqual({ name: 'PVE', icon: '', found: 'data:image/png;base64,AAAA' });
    expect(r.message).toBe(`Name filled in from the page title; icon: ${FOUND_ICON_NOTE}`);
    // No icon chosen: not offered.
    expect(settleAddLookup(page, page, own, true).fields.found ?? '').toBe('');
  });

  it('never overwrites what the admin changed, nor their No icon', () => {
    const typed = { name: 'My hypervisor', icon: 'mdi:server' };
    expect(settleAddLookup(typed, page, app).fields).toEqual(typed);
    expect(settleAddLookup(page, page, app, true).fields.icon).toBe(page.icon);
  });

  it('not reached: nothing changes, and the line says why in words', () => {
    const r = settleAddLookup(page, page, { host: 'pve.example.lan', reached: false, error: 'nothing answered on that port (connection refused)' });
    expect(r.fields).toEqual(page);
    expect(r.failed).toBe(true);
    expect(r.message).toBe("Couldn't look up this address: nothing answered on that port (connection refused). Choose a name and icon yourself.");
  });

  it('the request failing is said too', () => {
    expect(addLookupFailedMessage(new Error('HTTP 502'))).toBe("Couldn't look up this address: HTTP 502. Choose a name and icon yourself.");
    expect(addLookupFailedMessage(new Error(SIGNED_OUT_TEXT))).toBe("Couldn't look up this address: you are signed out. Sign in again, then click in the Address field and click outside it to look it up again, or choose a name and icon yourself.");
    expect(lookupFailedMessage('nas', new Error(SIGNED_OUT_TEXT))).toBe("Couldn't look up nas: you are signed out. Sign in again to look it up.");
  });
});

describe('ICON_NONE_USABLE (Task 148)', () => {
  it('names no button (the Icon button reads Choose an icon or Edit icon), only where to pick', () => {
    expect(ICON_NONE_USABLE).toBe('This site has no icon HOPS can use. Pick one under Icon below.');
    expect(ICON_NONE_USABLE).not.toMatch(/Choose an icon|Edit icon|Click/);
  });
});
