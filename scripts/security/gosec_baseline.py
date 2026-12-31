#!/usr/bin/env python3
"""Compare gosec's JSON reports (one for each Go module) with the reviewed baseline (scripts/security/gosec-baseline.txt).

Usage: gosec_baseline.py REPORT.json [REPORT.json ...] BASELINE.txt REPO_ROOT
       gosec_baseline.py --draft REPORT.json REPO_ROOT   (prints baseline lines for the findings, reason "TODO")

Each finding is keyed by its rule, its file (relative to the repo) and two things that survive line moves: where it
is (the func, or the var/const/type block, it sits in) and its line's code (spaces squeezed, a trailing // comment
dropped). The baseline gives a count for each key and a reason.

Exit 0: every finding is in the baseline (stale entries, now gone, are listed: remove them).
Exit 1: a finding is new (not in the baseline, or more of them than it counts).
Exit 2: couldn't check: a report or the baseline can't be read, a baseline line is malformed or has no reason, or gosec
couldn't read part of the code (a "Golang error": that code was not checked at all).
Prints only repo-relative paths.
"""
import collections
import json
import os
import re
import sys

DECL = re.compile(r'^(func|var|const|type)\b(.*)$')
FUNC = re.compile(r'^func\s*(?:\(\s*\w*\s*\*?\s*([\w.]+)(?:\[[^\]]*\])?\s*\))?\s*(\w+)')
NAMED = re.compile(r'^(?:var|const|type)\s+(\w+)')
TRAILING_COMMENT = re.compile(r'\s+//(?:\s.*)?$')


def where(lines, n):
    """The func (Type.Name or Name) or var/const/type block that line n (1-based) sits in."""
    for i in range(min(n, len(lines)) - 1, -1, -1):
        m = DECL.match(lines[i])
        if not m:
            continue
        if m.group(1) == 'func':
            f = FUNC.match(lines[i])
            if f:
                return 'func ' + ((f.group(1) + '.') if f.group(1) else '') + f.group(2)
            return 'func'
        named = NAMED.match(lines[i])
        return m.group(1) + ' ' + (named.group(1) if named else '(block)')
    return 'file top'


def code_of(lines, n):
    if not 1 <= n <= len(lines):
        return '?'
    text = TRAILING_COMMENT.sub('', lines[n - 1].strip())
    return re.sub(r'\s+', ' ', text).strip()


def rel(path, root):
    p = os.path.relpath(os.path.realpath(path), os.path.realpath(root))
    return p.replace(os.sep, '/')


def read_report(path, root):
    with open(path, encoding='utf-8') as f:
        rep = json.load(f)
    errs = rep.get('Golang errors') or {}
    issues = rep.get('Issues')
    if issues is None:
        raise ValueError('the report has no list of findings')
    cache = {}
    keys = collections.Counter()
    for x in issues:
        file = x['file']
        if file not in cache:
            with open(file, encoding='utf-8', errors='replace') as f:
                cache[file] = f.read().split('\n')
        lines = cache[file]
        n = int(str(x['line']).split('-')[0])
        keys[(x['rule_id'], rel(file, root), where(lines, n), code_of(lines, n))] += 1
    return keys, {rel(k, root): len(v) for k, v in errs.items()}


def read_baseline(path):
    base, reasons, bad = collections.Counter(), {}, []
    with open(path, encoding='utf-8') as f:
        for i, line in enumerate(f, 1):
            line = line.rstrip('\n')
            if not line.strip() or line.startswith('#'):
                continue
            parts = line.split('\t')
            if len(parts) != 6 or not re.fullmatch(r'G\d+', parts[0]) or not re.fullmatch(r'x\d+', parts[4]) \
                    or len(parts[5].split()) < 3:
                bad.append(i)
                continue
            key = tuple(parts[:4])
            base[key] += int(parts[4][1:])
            reasons[key] = parts[5]
    return base, reasons, bad


def show(key):
    return f'{key[0]} {key[1]} in {key[2]}: {key[3]}'


def main(argv):
    if len(argv) == 3 and argv[0] == '--draft':
        keys, _ = read_report(argv[1], argv[2])
        for k in sorted(keys):
            print('\t'.join(k) + f'\tx{keys[k]}\tTODO')
        return 0
    if len(argv) < 3 or argv[0].startswith('-'):
        print(__doc__, file=sys.stderr)
        return 2
    *reports, baseline, root = argv
    found, errs = collections.Counter(), {}
    try:
        for report in reports:
            keys, bad_files = read_report(report, root)
            found += keys
            errs.update(bad_files)
    except (OSError, ValueError, KeyError) as e:
        print(f"gosec: couldn't read a report ({type(e).__name__}); nothing was checked against the baseline.")
        return 2
    try:
        base, _, bad = read_baseline(baseline)
    except OSError:
        print(f"gosec: couldn't read the baseline {rel(baseline, root)}.")
        return 2
    rc = 0
    if bad:
        print(f"gosec: baseline lines {', '.join(map(str, bad))} aren't 'rule<TAB>file<TAB>where<TAB>code<TAB>xN<TAB>reason' "
              "(a reason of three words or more).")
        rc = 2
    if errs:
        print("gosec: couldn't read part of the code, so it was NOT checked (is gosec built with an older Go than "
              "backend/go.mod needs? Rebuild it with that Go):")
        for f, n in sorted(errs.items()):
            print(f'  {f}: {n} error(s)')
        rc = 2
    new = [(k, found[k] - base.get(k, 0)) for k in sorted(found) if found[k] > base.get(k, 0)]
    stale = [(k, base[k] - found.get(k, 0)) for k in sorted(base) if base[k] > found.get(k, 0)]
    accepted = sum(min(found[k], base.get(k, 0)) for k in found)
    for k, n in new:
        print(f'NEW (fails): {show(k)}' + (f'  ({n} more than the baseline counts)' if base.get(k) else ''))
    for k, n in stale:
        print(f'stale, remove it from the baseline: {show(k)}' + (f'  ({n} fewer now)' if found.get(k) else ''))
    print(f'gosec: {sum(found.values())} findings: {accepted} in the baseline, {sum(n for _, n in new)} new; '
          f'{sum(n for _, n in stale)} baseline entries stale.')
    if new and rc == 0:
        rc = 1
    return rc


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
