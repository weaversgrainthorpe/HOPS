// The New scan page's targets (Settings › Discovery › New scan): a chip's exclusion marker, and the
// number of addresses the scan will try, worked out as the server does it. Twin of the server's
// expandTargets (backend/internal/discovery/orchestrator.go); shared cases:
// backend/internal/discovery/testdata/target_count_cases.json.

// Strip a leading `!` or `NOT ` exclusion marker — used by both the
// chip parser and the validator. Returns `{exclude, body}` so the
// caller can validate the IP form without the marker in the way and
// re-apply the prefix to the chip text.
export function parseTarget(v: string): { exclude: boolean; body: string } {
  let s = v.trim();
  if (s.startsWith('!')) return { exclude: true, body: s.slice(1).trim() };
  if (/^not\s/i.test(s)) return { exclude: true, body: s.replace(/^not\s+/i, '').trim() };
  return { exclude: false, body: s };
}

// ---- effective-host-count math ----------------------------------------
// Expand each chip to a set of 32-bit IPv4 integers and compute
// (union of includes) − (union of excludes). Mirrors the backend's
// expandTargets so the user sees the same count the scan will use.

export function ipToInt(ip: string): number {
  const parts = ip.split('.');
  // As the server reads one: each number plain digits, 0 to 255, with no extra zeros in front.
  if (parts.length !== 4 || parts.some((p) => !/^(0|[1-9]\d{0,2})$/.test(p) || Number(p) > 255)) return NaN;
  const [a, b, c, d] = parts.map(Number);
  // Force unsigned 32-bit so |0 doesn't turn bit 31 negative.
  return ((a << 24) | (b << 16) | (c << 8) | d) >>> 0;
}

/** The most addresses one scan can have (the server's maxScanHosts). */
const MAX_HOSTS = 65536;

const intToIp = (n: number) => [n >>> 24, (n >>> 16) & 255, (n >>> 8) & 255, n & 255].join('.');

/** "192.168.1.0/24" as its first and last address. */
function network(cidr: string): [number, number] {
  const [base, prefix] = cidr.split('/');
  const size = 2 ** (32 - Number(prefix));
  const first = ipToInt(base);
  return [first, first + size - 1];
}
const within = (nets: [number, number][], ip: number) => nets.some(([first, last]) => ip >= first && ip <= last);

// Twin of the server's IsHomeIP (backend/internal/discovery/fileaddrs.go) and netguard.Blocked
// (backend/internal/netguard/netguard.go), IPv4 only; shared cases:
// backend/internal/discovery/testdata/target_problem_cases.json.
const HOME = ['10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', '100.64.0.0/10', '127.0.0.0/8'].map(network);
const NEVER = ['0.0.0.0/8', '169.254.0.0/16', '224.0.0.0/4', '240.0.0.0/4', '100.100.100.200/32', '192.0.0.192/32'].map(network);

const WONT_SCAN = "so HOPS won't scan it. Check it for a typing mistake. To add internet sites, use Settings › Discovery › Sites from a file.";
const partOnInternet = (typed: string, ip: number) => `${typed} includes addresses on the internet, such as ${intToIp(ip)}, ${WONT_SCAN}`;

/** What one chip covers: its first and last address, or why HOPS can't use it (the server's words, expandOneTarget). */
function span(chipText: string): { first: number; last: number } | { problem: string } {
  const s = parseTarget(chipText).body;
  const notAddress = (a: string) =>
    ({ problem: `${a} isn't an address HOPS can scan. It must be 4 numbers from 0 to 255, like 192.168.1.5.` });
  // Too many addresses for one scan: said as on the internet first, or a smaller one would only be refused for that next.
  const tooBig = (words: string, first: number, last: number) => {
    const out = parseTarget(chipText).exclude ? undefined : [first, last].find((ip) => !within(HOME, ip) && !within(NEVER, ip));
    return { problem: out === undefined ? words : partOnInternet(s, out) };
  };
  if (!s) return { problem: '! needs an address after it, e.g. !192.168.1.50.' };
  if (s.includes('/')) {
    const [baseText, prefixText] = [s.slice(0, s.indexOf('/')).trim(), s.slice(s.indexOf('/') + 1)];
    const base = ipToInt(baseText);
    if (isNaN(base)) return notAddress(baseText);
    const prefix = /^\d{1,2}$/.test(prefixText) ? Number(prefixText) : NaN;
    const notNetwork = `${s} isn't a network HOPS can scan. Write it like 192.168.1.0/24, with a number from 16 to 32 after the /.`;
    if (!(prefix >= 0 && prefix <= 32)) return { problem: notNetwork };
    const size = 2 ** (32 - prefix);
    const start = base - (base % size);
    if (size > MAX_HOSTS) return tooBig(notNetwork, start, start + size - 1);
    // The network's own address and its broadcast one are left out, but for /31 and /32.
    return prefix >= 31 ? { first: start, last: start + size - 1 } : { first: start + 1, last: start + size - 2 };
  }
  if (s.includes('-')) {
    const [startText, endText] = [s.slice(0, s.indexOf('-')).trim(), s.slice(s.indexOf('-') + 1).trim()];
    const first = ipToInt(startText);
    if (isNaN(first)) return notAddress(startText);
    if (!endText) return { problem: `The range ${s} has no end. Write it like 192.168.1.10-50.` };
    let last = ipToInt(endText);
    if (/^\d+$/.test(endText)) {
      if (Number(endText) > 255) {
        return { problem: `The range ${s} can't end at ${endText}. Its last number must be 0 to 255, like 192.168.1.10-50.` };
      }
      last = first - (first % 256) + Number(endText);
    }
    if (isNaN(last)) return notAddress(endText);
    if (last < first) return { problem: `The range ${s} runs backwards. Put the lower address first.` };
    if (last - first + 1 > MAX_HOSTS) {
      return tooBig(`The range ${s} has more than 65,536 addresses, the most one scan can have. Choose a smaller range.`, first, last);
    }
    return { first, last };
  }
  const single = ipToInt(s);
  return isNaN(single) ? notAddress(s) : { first: single, last: single };
}

/** Why HOPS can't use what is typed as one chip, or '' when it can. */
export function targetProblem(chipText: string): string {
  const r = span(chipText);
  return 'problem' in r ? r.problem : '';
}

function expandChip(chipText: string, out: Set<number>): void {
  const r = span(chipText);
  if ('problem' in r) return; // targetsProblem says it
  for (let ip = r.first; ip <= r.last; ip++) out.add(ip);
}

/**
 * What stops a scan of these chips, in the server's words ('' when nothing does). ownNetworks: the networks the HOPS
 * computer is on; not known (undefined) leaves an address on the internet to Start scan, which the server refuses.
 * Twin of the server's ValidateTargets and CheckHomeTargets (backend/internal/discovery); shared cases:
 * backend/internal/discovery/testdata/target_problem_cases.json.
 */
export function targetsProblem(targets: readonly string[], sets: { includes: Set<number>; excludes: Set<number> }, ownNetworks?: readonly string[]): string {
  if (targets.length === 0) return 'Add at least one address to scan.';
  for (const t of targets) {
    const problem = targetProblem(t);
    if (problem) return problem;
  }
  const { includes, excludes } = sets;
  if (includes.size === 0) return 'Everything listed is set to skip. Add at least one address to scan (without !).';
  if (includes.size > MAX_HOSTS) {
    return 'These addresses add up to more than 65,536, the most one scan can have. Remove some, or choose a smaller range.';
  }
  const own = (ownNetworks ?? []).map(network);
  let any = false;
  let never: number | undefined;
  let internet: number | undefined;
  const onInternet = (ip: number) => !excludes.has(ip) && !within(HOME, ip) && !within(own, ip);
  for (const ip of includes) { // in the order typed, as the server's
    if (excludes.has(ip)) continue;
    any = true;
    if (never === undefined && within(NEVER, ip)) never = ip;
    if (internet === undefined && onInternet(ip)) internet = ip;
  }
  if (!any) return 'The addresses to skip cover everything, so nothing would be scanned. Remove one that starts with !.';
  if (never !== undefined) {
    const a = intToIp(never);
    return `HOPS never scans ${a}: it is kept for special uses, not for a device on your network. Remove it, or add !${a} to skip it.`;
  }
  if (internet === undefined || !ownNetworks) return '';
  for (const t of targets) {
    const r = span(t);
    if (parseTarget(t).exclude || 'problem' in r || internet < r.first || internet > r.last) continue;
    const typed = parseTarget(t).body;
    for (let ip = r.first; ip <= r.last; ip++) {
      if (!onInternet(ip)) return partOnInternet(typed, internet);
    }
    return `${typed} is on the internet, not your home network, ${WONT_SCAN}`;
  }
  return '';
}

/** The included and excluded addresses of a list of chips, each as a whole number. */
export function targetSets(targets: readonly string[]): { includes: Set<number>; excludes: Set<number> } {
  const includes = new Set<number>();
  const excludes = new Set<number>();
  for (const t of targets) {
    const { exclude } = parseTarget(t);
    expandChip(t, exclude ? excludes : includes);
  }
  return { includes, excludes };
}

/** How many addresses the scan will try: the included ones that aren't excluded. */
export function effectiveHostCount(sets: { includes: Set<number>; excludes: Set<number> }): number {
  let count = 0;
  for (const ip of sets.includes) if (!sets.excludes.has(ip)) count++;
  return count;
}

/** One of the HOPS server's own addresses, and the network it is on ("192.168.1.0/24"). */
export interface OwnAddress { address: string; network: string }

/**
 * The HOPS server's addresses that the computers in the range see a scan come from: its address on the
 * network each one is on or, for a network it isn't on, its address on the gateway's network (the way out).
 * In the order of `own`. unsure: for some of the range it couldn't be worked out.
 */
export function scanSeenFrom(
  sets: { includes: Set<number>; excludes: Set<number> }, own: readonly OwnAddress[], gateway: string
): { addresses: string[]; unsure: boolean } {
  const nets = own.map(({ address, network }) => {
    const [base, prefix] = network.split('/');
    const size = 2 ** (32 - Number(prefix));
    return { address, ip: ipToInt(address), first: ipToInt(base), size };
  }).sort((a, b) => a.size - b.size); // the smallest network that holds an address is the one used
  const on = (ip: number) => nets.find((n) => ip >= n.first && ip < n.first + n.size)?.address;
  const wayOut = gateway ? on(ipToInt(gateway)) : undefined;
  const itself = new Set(nets.map((n) => n.ip));
  const seen = new Set<string>();
  let unsure = false;
  for (const ip of sets.includes) {
    if (sets.excludes.has(ip) || itself.has(ip) || ip >>> 24 === 127) continue; // this computer isn't blocked by itself
    const from = on(ip) ?? wayOut;
    if (from) seen.add(from);
    else unsure = true;
  }
  return { addresses: own.map((o) => o.address).filter((a) => seen.has(a)), unsure };
}
