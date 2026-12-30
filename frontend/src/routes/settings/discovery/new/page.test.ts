import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, fireEvent } from '@testing-library/svelte';
import { writable } from 'svelte/store';

// Task 110: scans no longer guess app names under a home domain. Task 140: the form has a Your domain box,
// which starts with the domain the last network scan used; the scan carries it, and the server checks it.

const state = vi.hoisted(() => ({ url: new URL('http://localhost/settings/discovery/new') }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$app/state', () => ({
  page: {
    params: {},
    get url() {
      return state.url;
    },
  },
}));
vi.mock('#lib/stores/auth.ts', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  startScan: vi.fn(),
  suggestDiscoveryCIDR: vi.fn(),
  listSettings: vi.fn(),
}));

import * as api from '#lib/utils/api.ts';
import { goto } from '$app/navigation';
import { DOMAIN_HELP } from '#lib/settings/domainLinks.ts';
import Page from './+page.svelte';
import { get } from 'svelte/store';
import { pageUnsaved } from '#lib/stores/editSession.ts';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;
const remembered = (value: string) => ({
  settings: [{ key: 'discovery.domain', type: 'domain', value, default: '', restartRequired: false, description: 'x' }],
});
const box = () => document.getElementById('domain') as HTMLInputElement;
const start = () => screen.getByRole('button', { name: /Start scan/ });

beforeEach(() => {
  m.startScan.mockReset();
  m.suggestDiscoveryCIDR.mockReset();
  m.listSettings.mockReset();
  m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24' });
  m.startScan.mockResolvedValue({ scan: { state: 'running' } });
  m.listSettings.mockResolvedValue(remembered(''));
  vi.mocked(goto).mockClear();
  state.url = new URL('http://localhost/settings/discovery/new');
});

// Phase 3.7c c8: the lede says a new scan replaces the latest scan or check, and where its results show.
describe('New discovery scan: the lede', () => {
  it('says a new scan replaces the latest scan or check, and that its results show on Settings › Discovery', async () => {
    render(Page);
    await waitFor(() => expect(document.querySelector('.lede')).toBeTruthy());
    expect((document.querySelector('.lede')?.textContent ?? '').replace(/\s+/g, ' ').trim()).toBe(
      'Choose the addresses to scan and how thoroughly. HOPS runs the scan itself, so you can leave this page. A new ' +
      'scan replaces your latest scan or check; its results show on Settings › Discovery.');
  });
});

describe('New discovery scan: no home domain', () => {
  it('has no home domain field and no guessing text; an empty Your domain is sent as none', async () => {
    render(Page);
    await waitFor(() => expect(document.body.textContent).toContain('192.0.2.0/24'));
    const text = document.body.textContent ?? '';
    expect(text).not.toMatch(/home domain/i);
    expect(text).not.toMatch(/1,900/);
    expect(document.getElementById('internal-domain')).toBeNull();
    expect(screen.queryByTestId('old-domain-note')).toBeNull();
    await fireEvent.click(start());
    await waitFor(() => expect(m.startScan).toHaveBeenCalledTimes(1));
    const sent = m.startScan.mock.calls[0][0];
    expect(sent).toEqual({ ranges: '192.0.2.0/24', intensity: 'light', domain: '' });
    expect('internalDomain' in sent).toBe(false);
    // HOPS keeps one scan, the latest: its page is where a started scan is shown.
    await waitFor(() => expect(goto).toHaveBeenCalledWith('/settings/discovery'));
  });

  // Phase 3.7b: HOPS keeps one scan, so there is no label to tell scans apart (the scan has nowhere to keep one,
  // and a box whose words were dropped would be a silent loss).
  it('has no Label box, and an old label in the address is not sent', async () => {
    state.url = new URL('http://localhost/settings/discovery/new?targets=192.0.2.0%2F24&intensity=full&label=Main');
    render(Page);
    await waitFor(() => expect(m.suggestDiscoveryCIDR).toHaveBeenCalled());
    expect(document.getElementById('label')).toBeNull();
    expect(screen.queryByText(/Label \(optional\)/)).toBeNull();
    expect(document.body.textContent).not.toMatch(/tell scans apart/);
    await fireEvent.click(start());
    await waitFor(() => expect(m.startScan).toHaveBeenCalledTimes(1));
    expect(m.startScan.mock.calls[0][0]).toEqual({ ranges: '192.0.2.0/24', intensity: 'full', domain: '' });
  });

  it('an old home domain in the address is not used: Edit & re-scan carries only the scan\'s own Your domain', async () => {
    state.url = new URL('http://localhost/settings/discovery/new?targets=192.0.2.0%2F24&intensity=light&internalDomain=Example.LAN');
    render(Page);
    await waitFor(() => expect(document.body.textContent).toContain('192.0.2.0/24'));
    expect(box()).toHaveValue('');
    expect(document.body.textContent).not.toMatch(/older HOPS|home domain/i);
    await fireEvent.click(start());
    await waitFor(() => expect(m.startScan).toHaveBeenCalledTimes(1));
    expect(m.startScan.mock.calls[0][0]).toEqual({ ranges: '192.0.2.0/24', intensity: 'light', domain: '' });
  });
});

// Task 140: Your domain is typed for each scan, here.
describe('New discovery scan: Your domain', () => {
  it('is a box with the help text and the example, filled with the domain the last scan used', async () => {
    m.listSettings.mockResolvedValue(remembered('example.com'));
    render(Page);
    await waitFor(() => expect(box()).toHaveValue('example.com'));
    expect(screen.getByLabelText('Your domain (optional)')).toBe(box());
    expect(box()).toHaveAttribute('placeholder', 'e.g. example.com');
    expect(screen.getByTestId('domain-hint').textContent).toContain(DOMAIN_HELP);
    await fireEvent.click(start());
    await waitFor(() => expect(m.startScan).toHaveBeenCalledTimes(1));
    expect(m.startScan.mock.calls[0][0].domain).toBe('example.com');
  });

  it('comes before Scan intensity (owner 2026-11-23)', async () => {
    render(Page);
    const intensityLabel = screen.getByText('Scan intensity');
    expect(box().compareDocumentPosition(intensityLabel) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('cleared, the scan is sent with none (which clears the memory on the server)', async () => {
    m.listSettings.mockResolvedValue(remembered('example.com'));
    render(Page);
    await waitFor(() => expect(box()).toHaveValue('example.com'));
    await fireEvent.input(box(), { target: { value: '' } });
    await fireEvent.click(start());
    await waitFor(() => expect(m.startScan).toHaveBeenCalledTimes(1));
    expect(m.startScan.mock.calls[0][0].domain).toBe('');
  });

  it('is sent as the server keeps it: trimmed, lower-cased, without a final dot', async () => {
    render(Page);
    await waitFor(() => expect(m.listSettings).toHaveBeenCalled());
    await fireEvent.input(box(), { target: { value: '  Lab.Example.COM. ' } });
    await fireEvent.click(start());
    await waitFor(() => expect(m.startScan).toHaveBeenCalledTimes(1));
    expect(m.startScan.mock.calls[0][0].domain).toBe('lab.example.com');
  });

  it("a bad value: the server's words under the box, no scan, and Start off until it is changed", async () => {
    const why = 'Type only the domain, without https:// in front: for example example.com.';
    m.startScan.mockRejectedValue(new api.FieldError(why, 'domain'));
    render(Page);
    await waitFor(() => expect(m.listSettings).toHaveBeenCalled());
    await fireEvent.input(box(), { target: { value: 'https://example.com' } });
    await fireEvent.click(start());
    expect((await screen.findByTestId('domain-error')).textContent).toBe(why);
    expect(box()).toHaveAttribute('aria-invalid', 'true');
    expect(box().classList.contains('invalid')).toBe(true);
    expect(goto).not.toHaveBeenCalled();
    expect(document.querySelector('.error')).toBeNull();
    expect(start()).toBeDisabled();
    await fireEvent.input(box(), { target: { value: 'example.com' } });
    expect(screen.queryByTestId('domain-error')).toBeNull();
    expect(start()).not.toBeDisabled();
  });

  it("Edit & re-scan carries the scan's own domain, or none", async () => {
    state.url = new URL('http://localhost/settings/discovery/new?targets=192.0.2.0%2F24&intensity=full&domain=example.com');
    m.listSettings.mockResolvedValue(remembered('other.example.org'));
    const r = render(Page);
    await waitFor(() => expect(box()).toHaveValue('example.com'));
    expect(screen.queryByTestId('old-domain-note')).toBeNull();
    r.unmount();

    state.url = new URL('http://localhost/settings/discovery/new?targets=192.0.2.0%2F24&intensity=full');
    render(Page);
    await waitFor(() => expect(m.suggestDiscoveryCIDR).toHaveBeenCalled());
    expect(box()).toHaveValue('');
    expect(m.listSettings).not.toHaveBeenCalled();
  });

  it('the remembered domain unreadable: said under the box, and the form still starts a scan', async () => {
    m.listSettings.mockRejectedValue(new Error('busy'));
    render(Page);
    expect((await screen.findByTestId('domain-memory-error')).textContent).toContain("HOPS couldn't read the domain your last scan used");
    expect(box()).toHaveValue('');
    await fireEvent.click(start());
    await waitFor(() => expect(m.startScan).toHaveBeenCalledTimes(1));
  });

  it('a domain the server could not remember is said after the scan starts', async () => {
    m.startScan.mockResolvedValue({ scan: { state: 'running' }, domainNotRemembered: "The scan started, but HOPS couldn't remember its domain." });
    const { toast } = await import('#lib/stores/toast.ts');
    const warn = vi.spyOn(toast, 'warning');
    render(Page);
    await waitFor(() => expect(m.listSettings).toHaveBeenCalled());
    await fireEvent.click(start());
    await waitFor(() => expect(warn).toHaveBeenCalledWith("The scan started, but HOPS couldn't remember its domain."));
    warn.mockRestore();
  });

  it("a scan that started but couldn't be read back says so, and its page is still opened", async () => {
    const why = "HOPS is scanning, but couldn't load the scan to show it here. Open Settings › Discovery to see it.";
    m.startScan.mockResolvedValue({ messages: [why] });
    const { toast } = await import('#lib/stores/toast.ts');
    const warn = vi.spyOn(toast, 'warning');
    render(Page);
    await waitFor(() => expect(m.listSettings).toHaveBeenCalled());
    await fireEvent.click(start());
    await waitFor(() => expect(warn).toHaveBeenCalledWith(why));
    expect(goto).toHaveBeenCalledWith('/settings/discovery');
    warn.mockRestore();
  });

  it("a refused start says the server's words and goes nowhere", async () => {
    m.startScan.mockRejectedValue(new Error('A scan is already running. Wait for it to finish, or click Cancel scan on Settings › Discovery, then start yours.'));
    render(Page);
    await waitFor(() => expect(m.listSettings).toHaveBeenCalled());
    await fireEvent.click(start());
    await waitFor(() => expect(document.querySelector('.error')?.textContent).toBe(
      "Couldn't start the scan: A scan is already running. Wait for it to finish, or click Cancel scan on Settings › Discovery, then start yours."
    ));
    expect(goto).not.toHaveBeenCalled();
  });
});

// Task 7.26: a Listen only scan asks each address a question too, so its card says it, and that it tries no web ports.
describe('New discovery scan: what Listen only does', () => {
  it('says it listens, asks each address one question, and tries no web ports', async () => {
    render(Page);
    const card = (await screen.findByRole('radio', { name: /Listen only/ })).closest('label')!;
    expect(card.querySelector('.card-body')!.textContent!.replace(/\s+/g, ' ').trim()).toBe(
      'Listens for devices that announce themselves, and asks each address one simple question, which many printers and switches ' +
        'answer. Tries no web ports, so it misses most web apps.'
    );
  });
});

// Task 116: the count includes this computer's gateway when the scan adds it (outside the range),
// never for Listen only, a range that already has it, one that skips it with !, or one that covers
// only this computer.
describe('New discovery scan: the gateway in the count', () => {
  const countText = async () => {
    await waitFor(() => expect(document.querySelector('.count-good')).not.toBeNull());
    return document.querySelector('.count-good')!.textContent!.replace(/\s+/g, ' ').trim();
  };

  it('outside the range: counted, and named', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', gateway: '192.168.1.1' });
    render(Page);
    await waitFor(async () =>
      expect(await countText()).toBe(
        "255 addresses will be scanned, including this computer's gateway, 192.168.1.1 (usually your router), which is outside the range.",
      ),
    );
    expect(screen.getByRole('button', { name: 'Start scan (255 addresses)' })).toBeInTheDocument();
  });

  it('Listen only: not counted', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', gateway: '192.168.1.1' });
    render(Page);
    await waitFor(async () => expect(await countText()).toContain('255 addresses'));
    await fireEvent.click(screen.getByRole('radio', { name: /Listen only/ }));
    await waitFor(async () => expect(await countText()).toBe('254 addresses will be scanned.'));
  });

  it('in the range, skipped with !, or a range of this computer only: not counted', async () => {
    for (const [targets, want] of [
      ['192.168.1.0%2F24', '254 addresses will be scanned.'],
      ['192.0.2.0%2F24,!192.168.1.1', '254 addresses will be scanned.'],
      ['127.0.0.1', '1 address will be scanned.'],
    ]) {
      state.url = new URL(`http://localhost/settings/discovery/new?targets=${targets}&intensity=light`);
      m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', gateway: '192.168.1.1' });
      const r = render(Page);
      await waitFor(() => expect(m.suggestDiscoveryCIDR).toHaveBeenCalled());
      await waitFor(async () => expect(await countText()).toBe(want));
      r.unmount();
      m.suggestDiscoveryCIDR.mockClear();
    }
  });
});

describe('New discovery scan: the gateway kind and an unknown gateway', () => {
  const countText = async () => {
    await waitFor(() => expect(document.querySelector('.count-good')).not.toBeNull());
    return document.querySelector('.count-good')!.textContent!.replace(/\s+/g, ' ').trim();
  };

  it('a Docker host is never called the router', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', gateway: '172.17.0.1', gatewayKind: 'docker-host' });
    render(Page);
    await waitFor(async () =>
      expect(await countText()).toBe(
        "255 addresses will be scanned, including this computer's gateway, 172.17.0.1 (the computer Docker runs on), which is outside the range.",
      ),
    );
  });

  it('routes that could not be read, or a failed ask on a filled-in form: the count says it may be one short', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', gatewayUnknown: true });
    const r = render(Page);
    await waitFor(async () => expect(await countText()).toContain("HOPS couldn't find this computer's gateway, so it may check one more address than this."));
    r.unmount();

    state.url = new URL('http://localhost/settings/discovery/new?targets=192.0.2.0%2F24&intensity=light');
    m.suggestDiscoveryCIDR.mockRejectedValue(new Error('busy'));
    render(Page);
    await waitFor(async () => expect(await countText()).toBe("254 addresses will be scanned. HOPS couldn't find this computer's gateway, so it may check one more address than this."));
  });
});

// Task 161 (H4): no home network found (or its addresses unreadable): the box stays empty and says why,
// never a made-up 192.168.1.0/24.
describe('New discovery scan: no guess is said, never made up', () => {
  it("the server's reason shows under an empty Addresses box", async () => {
    const why = "This computer has no address on a home network (like 192.168.x.x or 10.x.x.x), so HOPS can't suggest one. Type the addresses to scan, e.g. 192.168.1.0/24.";
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '', cidrProblem: why });
    render(Page);
    expect((await screen.findByTestId('cidr-problem')).textContent).toBe(why);
    expect(document.querySelector('.chip')).toBeNull();
  });
  it('the ask failed: the reason stays under the empty box, not only in a toast', async () => {
    m.suggestDiscoveryCIDR.mockRejectedValue(new Error('busy'));
    render(Page);
    expect((await screen.findByTestId('cidr-problem')).textContent).toBe("HOPS couldn't guess your home network's addresses. Type them in, e.g. 192.168.1.0/24.");
  });
  // Task 8.38: in a container on Docker's own network the server suggests nothing and says why (its words are in
  // suggest_cidr_test.go).
  it("in Docker the box starts empty and says why; a home range typed in is counted, and nothing false is said of it", async () => {
    const why = "HOPS runs in Docker, so it can't see your home network. Type the addresses to scan, e.g. 192.168.1.0/24.";
    m.suggestDiscoveryCIDR.mockResolvedValue({
      cidr: '', cidrProblem: why, inDocker: true, gateway: '172.18.0.1', gatewayKind: 'docker-host', ownNetworks: ['127.0.0.0/8', '172.18.0.0/16'],
    });
    render(Page);
    expect((await screen.findByTestId('cidr-problem')).textContent).toBe(why);
    expect(document.querySelector('.chip')).toBeNull();
    const before = () => (screen.getByTestId('before-you-scan').textContent ?? '').replace(/\s+/g, ' ');
    const dockerNote = "HOPS runs in Docker, so it can't see the HOPS server's address. Use the address of the computer Docker runs on.";
    expect(before()).toContain(dockerNote);

    await fireEvent.input(document.getElementById('target-input')!, { target: { value: '192.168.1.0/24' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Add/ }));
    expect(document.querySelector('.chip code')?.textContent).toBe('192.168.1.0/24');
    expect(screen.queryByTestId('cidr-problem')).toBeNull();
    expect(screen.queryByTestId('targets-problem')).toBeNull();
    expect(document.querySelector('.count-good')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
      "255 addresses will be scanned, including this computer's gateway, 172.18.0.1 (the computer Docker runs on), which is outside the range.");
    expect(before()).toContain(dockerNote);
    await fireEvent.click(start());
    await waitFor(() => expect(m.startScan).toHaveBeenCalledWith({ ranges: '192.168.1.0/24', intensity: 'light', domain: '' }));
  });
  it('a suggestion fills the box and says nothing', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24' });
    render(Page);
    await waitFor(() => expect(document.querySelector('.chip')).not.toBeNull());
    expect(screen.queryByTestId('cidr-problem')).toBeNull();
  });
});

// Task 5.A8e (owner, 2026-12-23): a scan can make a computer's security software block the HOPS server, so New scan
// says so before one is started, names the address to allow, and says how to leave a computer out.
describe('New discovery scan: Before you scan', () => {
  const words = () => (screen.getByTestId('before-you-scan').textContent ?? '').replace(/\s+/g, ' ').trim();
  const own = [{ address: '192.0.2.10', network: '192.0.2.0/24' }, { address: '198.51.100.10', network: '198.51.100.0/24' }];

  it('comes before the addresses, and says what can happen, what to allow and how to leave a computer out', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', ownAddresses: own });
    render(Page);
    await waitFor(() => expect(words()).toContain('192.0.2.10'));
    expect(words()).toBe(
      'Before you scan ' +
      'A Light or Thorough scan checks many ports on each device. Security software may see this as a port scan and block ' +
      'the HOPS server (192.0.2.10). ' +
      "If that happens, the computer that blocked it can't reach HOPS or anything else on the HOPS server, even though the " +
      'rest of your network works normally. ' +
      'To avoid this, allow 192.0.2.10 in the firewall on any computer in the scan range, or leave that computer out: add ' +
      'its address below with ! in front, e.g. !192.168.1.50. ' +
      'Only scan networks you own or have permission to scan.');
    const note = screen.getByTestId('before-you-scan');
    expect(note.compareDocumentPosition(document.getElementById('target-input')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('names the address the range chosen will see, and each one when there are 2', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.0.2.0/24', ownAddresses: own });
    render(Page);
    await waitFor(() => expect(words()).toContain('allow 192.0.2.10 in the firewall'));
    await fireEvent.input(document.getElementById('target-input')!, { target: { value: '198.51.100.0/24' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Add/ }));
    await waitFor(() => expect(words()).toContain('allow 192.0.2.10 and 198.51.100.10 in the firewall'));
  });

  it('in Docker, says it is the address of the computer Docker runs on, which HOPS can\'t see', async () => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '172.17.0.0/24', inDocker: true });
    render(Page);
    await waitFor(() => expect(words()).toContain('Docker'));
    expect(words()).toContain('block the HOPS server.');
    expect(words()).toContain("allow the HOPS server's address in the firewall");
    expect(words()).toContain("HOPS runs in Docker, so it can't see the HOPS server's address. Use the address of the computer Docker runs on.");
    expect(words()).not.toContain('172.17');
  });

  it.each([
    ['the server couldn\'t read them', () => m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '', cidrProblem: 'x' })],
    ['the server couldn\'t be asked', () => m.suggestDiscoveryCIDR.mockRejectedValue(new Error('busy'))],
  ])('says it couldn\'t work the address out, and how to find it, when %s', async (_why, given) => {
    given();
    state.url = new URL('http://localhost/settings/discovery/new?targets=192.0.2.0%2F24&intensity=light');
    render(Page);
    await waitFor(() => expect(words()).toContain("HOPS couldn't work out the HOPS server's address."));
    expect(words()).toContain('To find it, open a terminal on the computer HOPS runs on and type hostname -I (Linux), ifconfig (macOS) or ipconfig (Windows).');
    expect(words()).toContain("allow the HOPS server's address in the firewall");
  });

  it('while HOPS is still being asked, never says it couldn\'t', async () => {
    m.suggestDiscoveryCIDR.mockReturnValue(new Promise(() => {}));
    render(Page);
    await waitFor(() => expect(m.suggestDiscoveryCIDR).toHaveBeenCalled());
    expect(words()).toContain("allow the HOPS server's address in the firewall");
    expect(words()).not.toContain("couldn't");
  });
});

// Owner, 2026-12-24: a range that wasn't one (52.0.0.0-25.256.256.256) was taken into the list and blamed on addresses
// to skip, and one on the internet counted 16,777,216 addresses to scan. Both are said at once, in the server's words.
describe('New discovery scan: what is wrong with the addresses is said as they are typed', () => {
  const box = () => document.getElementById('target-input') as HTMLInputElement;
  const type = (value: string) => fireEvent.input(box(), { target: { value } });
  const add = () => screen.getByRole('button', { name: /^Add/ }) as HTMLButtonElement;
  const chips = () => [...document.querySelectorAll('.chip code')].map((c) => c.textContent);
  beforeEach(() => {
    m.suggestDiscoveryCIDR.mockResolvedValue({ cidr: '192.168.1.0/24', ownNetworks: ['127.0.0.0/8', '192.168.1.0/24'] });
  });

  it.each([
    ['52.0.0.0-25.256.256.256', "25.256.256.256 isn't an address HOPS can scan. It must be 4 numbers from 0 to 255, like 192.168.1.5."],
    ['52.0.0.1-52.255.255.255', "52.0.0.1-52.255.255.255 includes addresses on the internet, such as 52.0.0.1, so HOPS won't scan it. Check it for a typing mistake. To add internet sites, use Settings › Discovery › Sites from a file."],
  ])('%s is never taken into the list, and Start scan never leaves it out quietly', async (typed, why) => {
    render(Page);
    await waitFor(() => expect(chips()).toEqual(['192.168.1.0/24']));
    await type(typed);
    expect(screen.getByText(why)).toBeTruthy();
    expect(add().disabled).toBe(true);
    await fireEvent.click(screen.getByRole('button', { name: /^Start scan/ }));
    expect(m.startScan).not.toHaveBeenCalled();
    expect(screen.getAllByText(why)).toHaveLength(2); // under the box, and beside Start scan
    expect(chips()).toEqual(['192.168.1.0/24']);
  });

  it('an internet address in the list is said under it, in place of the count, and nothing starts', async () => {
    render(Page);
    await waitFor(() => expect(chips()).toEqual(['192.168.1.0/24']));
    await type('203.0.113.0/24');
    await fireEvent.click(add());
    expect(screen.getByTestId('targets-problem').textContent).toMatch(/^203\.0\.113\.0\/24 is on the internet, not your home network, so HOPS won't scan it\./);
    expect(document.querySelector('.count-good')).toBeNull();
    const start = screen.getByRole('button', { name: /^Start scan/ }) as HTMLButtonElement;
    expect([start.disabled, start.textContent?.trim()]).toEqual([true, 'Start scan']);
    // Taken out again, the rest can be scanned.
    await fireEvent.click(screen.getByRole('button', { name: 'Remove 203.0.113.0/24' }));
    expect(screen.queryByTestId('targets-problem')).toBeNull();
    expect([start.disabled, start.textContent?.trim()]).toEqual([false, 'Start scan (254 addresses)']);
  });
});

// Tenet 5 and 12: typed addresses are not lost without a question; what HOPS filled in itself isn't a change.
describe('New discovery scan: leaving with something typed', () => {
  const draftBox = () => document.getElementById('target-input') as HTMLInputElement;
  it("HOPS's own suggestion and the last domain are not unsaved; a typed address or a removed one is", async () => {
    m.listSettings.mockResolvedValue(remembered('example.com'));
    render(Page);
    await waitFor(() => expect(document.body.textContent).toContain('192.0.2.0/24'));
    await waitFor(() => expect(box()).toHaveValue('example.com'));
    expect(get(pageUnsaved)).toBe(false);
    await fireEvent.input(draftBox(), { target: { value: '192.0.2.9' } });
    expect(get(pageUnsaved)).toBe(true);
    await fireEvent.input(draftBox(), { target: { value: '' } });
    expect(get(pageUnsaved)).toBe(false);
    await fireEvent.click(screen.getByRole('button', { name: 'Remove 192.0.2.0/24' }));
    expect(get(pageUnsaved)).toBe(true);
  });
  it('a scan that starts goes to its page without asking', async () => {
    render(Page);
    await waitFor(() => expect(document.body.textContent).toContain('192.0.2.0/24'));
    await fireEvent.input(draftBox(), { target: { value: '192.0.2.9' } });
    let atGoto: boolean | undefined;
    vi.mocked(goto).mockImplementationOnce(async () => { atGoto = get(pageUnsaved); });
    await fireEvent.click(start());
    await waitFor(() => expect(goto).toHaveBeenCalled());
    expect(atGoto).toBe(false);
  });
});
