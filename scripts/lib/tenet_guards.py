#!/usr/bin/env python3
"""HOPS's own guards: the mechanical checks behind TENETS.md and its Rulings.

    scripts/check-tenets.sh [--staged] [--build] [--public] [--only NAME,...] [--list]
    scripts/check-tenets.sh --history RANGE        # pre-push: the commits about to be pushed
    scripts/check-tenets.sh --commit-msg FILE      # commit-msg hook

Exit codes: 0 every guard passed · 1 a guard found a breach · 2 a guard could not check, or a
guard is broken (a canary failed). "Couldn't check" is never a pass.

THE CONTRACT (the family's GUARDS.md, G1-G7, applied to HOPS 2026-11-25, Task 0):
  - G1: every guard proves it can still fail, on every run, before it looks at the tree. Each one
    has canaries: planted breaches it MUST flag and clean samples it must NOT, run through the SAME
    scan function the real tree goes through. A guard whose canary fails prints GUARD BROKEN and
    its verdict on the tree is not trusted (exit 2). The runner refuses a guard with no canary.
  - G2: every guard prints what it covered ("over 812 files"), so a pass over nothing looks
    different from a pass over everything.
  - G3: a guard that can't check something (no build, no tool, a file it can't read) FAILS with
    exit 2. It never prints "skipping" and passes.
  - G5: every guard says what it does NOT cover.
  - Waivers: a breach that a LATER, named task owns is listed in scripts/guard-waivers.txt, with
    its guard, its exact breach, its count, its task and its date. Every waiver is printed on every
    run. A waiver that no longer matches exactly (fewer or more than its count) FAILS, so a waiver
    can't outlive its breach or hide a new one.

Before this file, scripts/check-tenets.sh had 8 greps: 6 had proven gaps, none had canaries or
printed coverage, one passed when there was no build, and one ("tenet 12 present") failed only
when a file was deleted. The planted-breach results that shaped each guard below are in the Task 0
report.
"""
from __future__ import annotations

import argparse
import fnmatch
import gzip
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from dataclasses import dataclass, field
from pathlib import Path
from typing import Callable

REPO = Path(__file__).resolve().parents[2]
WAIVERS_FILE = REPO / "scripts" / "guard-waivers.txt"
# Local, never committed: patterns for the owner's private names (domain, home path, user names,
# machine names). Public code must not spell them out, so they live beside the local rules.
PRIVATE_PATTERNS_FILE = REPO / ".superpowers" / "private-patterns.txt"

TEXT_SKIP_DIRS = {"node_modules", ".git", ".svelte-kit", "build", "dist", "__pycache__", "test-results",
                  "census-out", "playwright-report", "design", ".superpowers", "local"}


# ---------------------------------------------------------------------------------------------
# Results
# ---------------------------------------------------------------------------------------------

@dataclass
class Finding:
    file: str
    line: int
    cat: str
    text: str


@dataclass
class Outcome:
    findings: list = field(default_factory=list)
    coverage: str = ""
    couldnt: str = ""          # non-empty: the guard could not check (exit 2)
    notes: list = field(default_factory=list)
    used_waivers: set = field(default_factory=set)   # for delegated guards that apply waivers themselves


@dataclass
class Guard:
    name: str
    rules: str
    scans: str
    not_covered: str
    scan: Callable          # scan(root: Path, opts) -> Outcome
    must_flag: list         # [(why, {relpath: content}, extra-opts dict or None)]
    must_not_flag: list
    remedy: str
    delegated: bool = False  # its canaries are run by the tool it calls (vitest, go test, family runner)
    local_only: bool = False  # needs the local private files: NOT RUN (loudly) with --public


# ---------------------------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------------------------

def is_git(root: Path) -> bool:
    return (root / ".git").exists()


_ls_cache: dict = {}


def repo_files(root: Path) -> list[str]:
    """Every file the repo has or is about to have: tracked, plus new files not ignored."""
    if root in _ls_cache:
        return _ls_cache[root]
    if is_git(root):
        r = subprocess.run(["git", "-C", str(root), "ls-files", "-co", "--exclude-standard", "-z"],
                           capture_output=True, text=True)
        if r.returncode != 0:
            raise RuntimeError(f"git ls-files failed: {r.stderr.strip()}")
        out = sorted({p for p in r.stdout.split("\0") if p and (root / p).is_file()})
    else:
        out = []
        for dp, dn, fn in os.walk(root):
            dn[:] = [d for d in dn if d not in TEXT_SKIP_DIRS]
            for f in fn:
                out.append(os.path.relpath(os.path.join(dp, f), root))
        out.sort()
    _ls_cache[root] = out
    return out


def pick(root: Path, dirs: list[str] | None, exts: tuple, exclude: re.Pattern | None = None) -> list[str]:
    out = []
    for p in repo_files(root):
        if dirs is not None and not any(p == d or p.startswith(d.rstrip("/") + "/") for d in dirs):
            continue
        if exts and not p.endswith(exts):
            continue
        if exclude and exclude.search(p):
            continue
        out.append(p)
    return out


def read(root: Path, rel: str) -> list[str]:
    return (root / rel).read_text(encoding="utf-8", errors="replace").split("\n")


TEST_FILE = re.compile(r"(_test\.go|\.(test|spec)\.[cm]?[jt]sx?)$")
COMMENT_LINE = re.compile(r"^\s*(//|#|\*|/\*|<!--)")
GO = (".go",)
WEB = (".ts", ".svelte", ".js", ".mjs")
USER_DOCS_EXCLUDE = {"CHANGELOG.md", "CODE_OF_CONDUCT.md", "THIRD_PARTY_NOTICES.md", "TENETS.md",
                     "RULES-FOR-AGENTS.md", "CONTRIBUTING.md", "ROADMAP.md"}


def user_docs(root: Path, include_changelog: bool = False) -> list[str]:
    """The docs a HOPS user reads: the root guides and the site (docs/)."""
    out = []
    for p in repo_files(root):
        if "/" not in p and p.endswith(".md"):
            if p in USER_DOCS_EXCLUDE and not (include_changelog and p == "CHANGELOG.md"):
                continue
            out.append(p)
        elif p.startswith("docs/") and p.endswith((".md", ".html")):
            out.append(p)
    return out


def grep(root: Path, files: list[str], rules: list[tuple[str, re.Pattern]], skip_comments=True,
         allow: re.Pattern | None = None) -> list[Finding]:
    out = []
    for rel in files:
        for n, line in enumerate(read(root, rel), 1):
            if skip_comments and COMMENT_LINE.match(line):
                continue
            if allow and allow.search(line):
                continue
            for cat, pat in rules:
                if pat.search(line):
                    out.append(Finding(rel, n, cat, line.strip()[:140]))
                    break
    return out


def cover(files: list[str], what: str = "") -> str:
    return f"{len(files)} files" + (f" ({what})" if what else "")


def tool_env() -> dict:
    """The process environment, with HOPS's private Node first (as scripts/lib/node.sh does) and the
    Go toolchain the module names (so an older system Go switches to it)."""
    env = dict(os.environ)
    node = Path.home() / ".local" / "hops-node" / "bin"
    if node.is_dir():
        env["PATH"] = f"{node}:{env.get('PATH', '')}"
    m = re.search(r"^go (\S+)", (REPO / "backend" / "go.mod").read_text(), re.M)
    if m and "GOTOOLCHAIN" not in env:
        env["GOTOOLCHAIN"] = f"go{m.group(1)}"
    return env


# ---------------------------------------------------------------------------------------------
# Guard: no-config-files (tenet 1)
# ---------------------------------------------------------------------------------------------

CONFIG_LIB = re.compile(r'"(github\.com/BurntSushi/toml|github\.com/pelletier/go-toml[^"]*|gopkg\.in/ini\.v1|'
                        r'github\.com/go-ini/ini|github\.com/hashicorp/hcl[^"]*|github\.com/spf13/viper|'
                        r'github\.com/joho/godotenv)"')
YAML_LIB = re.compile(r'"(gopkg\.in/yaml\.v\d|sigs\.k8s\.io/yaml|github\.com/goccy/go-yaml)"')
# Reading YAML is how HOPS imports another dashboard's file (Homer, Dashy) that the user uploads in
# the GUI. Only these files may parse it; a new one must be checked to be an upload, not a config.
YAML_IMPORTERS = ("backend/internal/converters/", "backend/internal/api/handlers.go",
                  "backend/internal/api/import_choices.go", "backend/tools/")
CONFIG_READ = re.compile(r'\bos\.(ReadFile|Open|OpenFile)\([^)]*\.(ya?ml|toml|ini|env)["`]')
DOC_ENV = re.compile(r"(\bexport\s+HOPS_[A-Z0-9_]+|Environment=[\"']?HOPS_|(^|[\s`(])HOPS_[A-Z0-9_]+=|-e\s+HOPS_)")
DOC_EDIT = re.compile(r"\b(edit|open|change)\s+(the\s+|your\s+)?[`*]*[\w./-]*\.(ya?ml|toml|ini|env)\b", re.I)


def scan_no_config_files(root: Path, opts) -> Outcome:
    go = pick(root, ["backend", "helper"], GO, TEST_FILE)
    docs = user_docs(root)
    f = []
    for rel in go:
        for n, line in enumerate(read(root, rel), 1):
            if COMMENT_LINE.match(line):
                continue
            if CONFIG_LIB.search(line):
                f.append(Finding(rel, n, "config-file-library", line.strip()))
            elif YAML_LIB.search(line) and not rel.startswith(YAML_IMPORTERS):
                f.append(Finding(rel, n, "yaml-outside-imports", line.strip()))
            elif CONFIG_READ.search(line):
                f.append(Finding(rel, n, "config-file-read", line.strip()))
    f += grep(root, docs, [("doc-env-setting", DOC_ENV), ("doc-edit-a-file", DOC_EDIT)], skip_comments=False)
    extra = ""
    if opts.canary or family_runner() is None:
        # Where the family's shared config-env checks can't run (CI, a public clone), the env-var reads
        # check-tenets always did in CI still run here, so CI loses nothing. With the runner present
        # they are the shared check's job (one implementation, G6).
        f += [x for x in grep(root, go, [("env-read", ENV_READ)]) if not ENV_ALLOW.search(x.text)]
        extra = ", env-var reads (the shared runner isn't here)"
    return Outcome(f, f"{len(go)} Go files, {len(docs)} user docs{extra}")


ENV_READ = re.compile(r"\b(os\.(Getenv|LookupEnv|ExpandEnv)|syscall\.Getenv)\s*\(|\bos\.Environ\(\)")
ENV_ALLOW = re.compile(r"config-guard:\s*allow\s+\w|\.Env\s*=\s*(append\()?os\.Environ|syscall\.Exec\(.*os\.Environ")


# ---------------------------------------------------------------------------------------------
# Guard: no-cgo (tenet 4)
# ---------------------------------------------------------------------------------------------

SHIPPED_BUILDS = ["scripts/build.sh", "scripts/build-rc.sh", "Dockerfile", ".github/workflows/release.yml",
                  "helper/scripts/build-release.sh"]


def scan_no_cgo(root: Path, opts) -> Outcome:
    go = pick(root, ["backend", "helper"], GO, TEST_FILE)
    f = grep(root, go, [("cgo", re.compile(r'^\s*import\s+"C"|^\s*"C"\s*$|//\s*#cgo'))], skip_comments=False)
    builds = [p for p in SHIPPED_BUILDS if (root / p).is_file()]
    f += grep(root, builds, [("cgo-enabled", re.compile(r"CGO_ENABLED\s*[:=]\s*[\"']?1"))])
    return Outcome(f, f"{len(go)} Go files, {len(builds)} shipped build files")


# ---------------------------------------------------------------------------------------------
# Guard: no-telemetry (tenet 10)
# ---------------------------------------------------------------------------------------------

TELEMETRY = re.compile(
    r"sentry\.io|@sentry/|\bposthog\b|google-analytics\.com|googletagmanager\.com|\bgtag\(|mixpanel\.com|"
    r"\bmixpanel\b|amplitude\.com|@amplitude/|plausible\.io|umami\.is|api\.segment\.io|cdn\.segment\.com|"
    r"datadoghq\.com|@datadog/|newrelic\.com|nr-data\.net|@newrelic/|bugsnag\.com|@bugsnag/|rollbar\.com|"
    r"\bRollbar\b|hotjar\.com|matomo\.(js|php)|clarity\.ms|logrocket\.com|fullstory\.com|heapanalytics\.com|"
    r"honeybadger\.io|appsignal\.com|statsig\.com|launchdarkly\.com|openreplay\.com|smartlook\.com|"
    r"mouseflow\.com|mc\.yandex\.ru")
GITHUB_API = re.compile(r"api\.github\.com/repos")
# Generated icon-name lists hold icon NAMES ("mdi:google-analytics"), not hosts.
ICON_NAME_LISTS = re.compile(r"^frontend/src/lib/icons/(icon-names\.ts|set-categories-[a-z-]+\.ts)$")
# ...and the generated offline icon bundle holds icon drawings (path data), which tracker names can appear in.
ICON_DATA = re.compile(r"^frontend/src/lib/icons/offline-bundle\.ts$")


def scan_no_telemetry(root: Path, opts) -> Outcome:
    files = [p for p in pick(root, ["backend", "helper", "frontend/src"], GO + WEB, TEST_FILE)
             if not ICON_NAME_LISTS.match(p) and not ICON_DATA.match(p)]
    f = []
    for rel in files:
        for n, line in enumerate(read(root, rel), 1):
            if TELEMETRY.search(line):
                f.append(Finding(rel, n, "telemetry-host", line.strip()[:140]))
            elif GITHUB_API.search(line) and rel != "backend/internal/updatecheck/updatecheck.go":
                f.append(Finding(rel, n, "update-check-outside-its-file", line.strip()[:140]))
    return Outcome(f, cover(files, "backend, helper, frontend/src"))


# ---------------------------------------------------------------------------------------------
# Guards: no-outside-assets-src / -build (Ruling R1; tenets 3 and 10)
# ---------------------------------------------------------------------------------------------

# Anything the browser would FETCH to draw: a picture, a font, a script, a style, a request.
PICTURE_CTX = re.compile(
    r"""\b(src|srcset|poster|href)\s*=\s*\{?\s*["'`]https?://|url\(\s*["']?https?://|@import\s+(url\()?\s*["']?https?://|"""
    r"""\bfetch\(\s*["'`]https?://|new\s+(Image|EventSource|WebSocket|Worker)\([^)]*["'`]https?://|"""
    r"""<(link|script|img|source|video|audio)\b[^>]*\b(href|src)\s*=\s*["']https?://""", re.I)
# Icon APIs, CDNs and font hosts: never named in code at all, not even in a comment.
CDN_HOST = re.compile(r"api\.iconify\.design|api\.simplesvg\.com|api\.unisvg\.com|\bcdn\.[a-z0-9-]+\.[a-z]|unpkg\.com|"
                      r"jsdelivr\.net|cdnjs\.cloudflare|fonts\.googleapis|fonts\.gstatic|use\.fontawesome|"
                      r"kit\.fontawesome|gravatar\.com|bootstrapcdn\.com|ajax\.googleapis", re.I)
URL_HOST = re.compile(r"https?://([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+|localhost)\b")
# Addresses that are never drawn: links that leave HOPS for its own project pages and licences, the
# SVG/XML namespace, and documentation/example addresses (RFC 2606/6761/5737, made-up .lan names).
LEAVING_HOPS = {"github.com", "fontawesome.com", "simpleicons.org", "svelte.dev", "www.w3.org"}
EXAMPLE_HOST = re.compile(r"^(localhost|127\.0\.0\.1|(.+\.)?example(\.(com|org|net|lan))?|.+\.(lan|invalid|test|"
                          r"localhost|ts\.net)|192\.168\.\d+\.\d+|192\.0\.2\.\d+|198\.51\.100\.\d+|203\.0\.113\.\d+|"
                          r"10\.0\.0\.\d+)$", re.I)


def outside_findings(rel: str, lines: list[str], is_code: Callable[[str], bool]) -> list[Finding]:
    out = []
    for n, line in enumerate(lines, 1):
        line = line.replace("\n", " ")
        if CDN_HOST.search(line):
            hit = CDN_HOST.search(line).group(0).lower()
            out.append(Finding(rel, n, "cdn" if hit.startswith("cdn.") else hit, line.strip()[:140]))
            continue
        if not is_code(line):
            continue
        if PICTURE_CTX.search(line):
            hosts = [h for h in URL_HOST.findall(line) if not EXAMPLE_HOST.match(h)]
            # A link that leaves HOPS (<a href="https://github.com/...">) is a destination, not a
            # picture: only <a>'s own href is let through, never src=, url() or fetch().
            if hosts and not (re.search(r"<a\b[^>]*\bhref\s*=", line, re.I) and not re.search(
                    r"\b(src|srcset|poster)\s*=|url\(|@import|fetch\(", line, re.I)
                    and all(h in LEAVING_HOPS for h in hosts)):
                out.append(Finding(rel, n, "outside-picture", line.strip()[:140]))
                continue
        for h in URL_HOST.findall(line):
            if h.lower() not in LEAVING_HOPS and not EXAMPLE_HOST.match(h):
                out.append(Finding(rel, n, "unlisted-outside-host", f"{h}: {line.strip()[:110]}"))
                break
    return out


def scan_outside_src(root: Path, opts) -> Outcome:
    files = pick(root, ["frontend/src", "frontend/static"],
                 WEB + (".css", ".html", ".json", ".webmanifest", ".svg", ".txt"), TEST_FILE)
    files = [p for p in files if not p.startswith("frontend/src/test/") and not ICON_NAME_LISTS.match(p)]
    f = []
    for rel in files:
        f += outside_findings(rel, read(root, rel), lambda l: not COMMENT_LINE.match(l))
    return Outcome(f, cover(files, "frontend/src, frontend/static"))


BUILD_TEXT = (".js", ".css", ".html", ".json", ".webmanifest", ".svg", ".txt", ".map")


def build_files(build: Path) -> list[Path]:
    out = []
    for dp, _, fn in os.walk(build):
        for f in fn:
            base = f[:-3] if f.endswith(".gz") else f
            if base.endswith(BUILD_TEXT):
                out.append(Path(dp) / f)
    return sorted(out)


def build_is_stale(root: Path) -> str:
    index = root / "frontend" / "build" / "index.html"
    if not index.is_file():
        return "there is no frontend build (frontend/build/index.html)"
    built = index.stat().st_mtime
    fe = root / "frontend"
    newest, which = 0.0, ""
    for base in [fe / "src", fe / "static"]:
        for dp, dn, fn in os.walk(base):
            for f in fn:
                t = os.stat(os.path.join(dp, f)).st_mtime
                if t > newest:
                    newest, which = t, os.path.join(dp, f)
    for f in ["package.json", "package-lock.json", "svelte.config.js", "vite.config.ts"]:
        p = fe / f
        if p.is_file() and p.stat().st_mtime > newest:
            newest, which = p.stat().st_mtime, str(p)
    if newest > built:
        return f"the frontend build is older than {os.path.relpath(which, root)}"
    return ""


def rebuild_frontend(root: Path) -> str:
    """Build the UI as scripts/build.sh does, minus regenerating the committed icon bundle (that is
    `npm run icons:check`'s business, and a hook must not rewrite tracked files)."""
    r = subprocess.run(["bash", "-c", "source scripts/lib/node.sh && cd frontend && npx vite build && "
                                      "node scripts/pack-gzip.mjs build"],
                       cwd=root, capture_output=True, text=True, env=tool_env())
    if r.returncode != 0:
        return "the frontend build failed: " + (r.stderr or r.stdout).strip()[-400:]
    return ""


def scan_outside_build(root: Path, opts) -> Outcome:
    build = root / "frontend" / "build"
    if not opts.canary:
        stale = build_is_stale(root)
        if stale and opts.build:
            print(f"    … {stale}: building it first (vite build)")
            err = rebuild_frontend(root)
            if err:
                return Outcome(couldnt=err)
            stale = build_is_stale(root)
        if stale:
            return Outcome(couldnt=f"{stale}, so the built UI can't be checked. Run `npm run build` in frontend/ "
                                   f"(or pass --build).")
    files = build_files(build)
    if not files:
        return Outcome(couldnt="frontend/build holds no built text files")
    f = []
    for p in files:
        rel = os.path.relpath(p, root)
        try:
            data = p.read_bytes()
            if p.name.endswith(".gz"):
                data = gzip.decompress(data)
        except (OSError, EOFError, gzip.BadGzipFile) as ex:
            return Outcome(couldnt=f"{rel} can't be read: {ex}")
        text = data.decode("utf-8", errors="replace")
        # Built files are one long line: split on statement ends so findings stay readable.
        f += outside_findings(rel, re.split(r"(?<=[;}])", text) if len(text) > 2000 else text.split("\n"),
                              lambda l: True)
    return Outcome(f, f"{len(files)} built files (frontend/build, .gz read unpacked)")


# ---------------------------------------------------------------------------------------------
# Guard: csp-no-outside-hosts (Ruling R1) — delegated to the Go test, which reads the waivers
# ---------------------------------------------------------------------------------------------

def scan_csp(root: Path, opts) -> Outcome:
    if shutil.which("go") is None:
        return Outcome(couldnt="go is not installed, so the page security policy can't be checked")
    r = subprocess.run(["go", "test", "-count=1", "-run", "^TestGuardCSP", "-v", "./internal/api/"],
                       cwd=root / "backend", capture_output=True, text=True, env=tool_env())
    out = r.stdout + r.stderr
    used = set(re.findall(r"GUARD-WAIVER-USED (\S+)", out))
    cov = re.search(r"GUARD-COVERAGE (.+)", out)
    canary = "GUARD-CANARY ok" in out
    if r.returncode != 0:
        lines = [l.strip() for l in out.splitlines() if "reach outside HOPS" in l or "stale waiver" in l]
        if not canary or not lines:
            return Outcome(couldnt="the CSP guard test didn't run, or its canary failed:\n        "
                                   + "\n        ".join(out.splitlines()[-12:]))
        return Outcome([Finding("backend/internal/api/csp.go", 0, "csp", l) for l in lines[:20]],
                       cov.group(1) if cov else "", used_waivers=used)
    if not canary or not cov:
        return Outcome(couldnt="the CSP guard test passed without proving its canary or saying what it read")
    return Outcome([], cov.group(1), used_waivers=used)


# ---------------------------------------------------------------------------------------------
# Guard: one-time-zone (tenet 13)
# ---------------------------------------------------------------------------------------------

TZ_GO = [
    ("sqlite-unmarked-now", re.compile(r"datetime\('now'|CURRENT_TIMESTAMP")),
    ("server-local-format", re.compile(r"\btime\.Now\(\)\.Format\(")),
    ("server-local-zone", re.compile(r"\.Local\(\)|\btime\.Local\b")),
]
TZ_WEB = [("browser-zone", re.compile(r"\.get(Hours|Minutes|Seconds|Date|Day|Month|FullYear|TimezoneOffset)\(\)"))]
DATE_MODULE = "frontend/src/lib/utils/dateTime.ts"


def scan_one_time_zone(root: Path, opts) -> Outcome:
    go = pick(root, ["backend", "helper"], GO, TEST_FILE)
    f = grep(root, go, TZ_GO)
    # Outside the one date module, dateTimeGuard (vitest) refuses a Date's parts; inside it, the
    # browser's own-zone getters are what tenet 13 replaces with the HOPS time zone.
    web = [p for p in [DATE_MODULE] if (root / p).is_file()]
    f += grep(root, web, TZ_WEB)
    if not opts.canary and not web:
        return Outcome(couldnt=f"{DATE_MODULE} is missing, so the shown times can't be checked")
    return Outcome(f, f"{len(go)} Go files, {len(web)} date module")


# ---------------------------------------------------------------------------------------------
# Guards: nothing-private, sample-no-private (W4)
# ---------------------------------------------------------------------------------------------

HOME_NET = re.compile(r"(^|[^0-9])10\\?\.10\\?\.[0-9]{1,3}\\?\.[0-9]{1,3}")


def private_patterns(opts) -> tuple[list, str]:
    if opts.canary:
        return [("private-name", re.compile(r"zz-private-canary-host"))], ""
    if not PRIVATE_PATTERNS_FILE.is_file():
        return [], (f"the local private-name list ({os.path.relpath(PRIVATE_PATTERNS_FILE, REPO)}) is missing, so "
                    f"private names can't be checked")
    pats = []
    for n, line in enumerate(PRIVATE_PATTERNS_FILE.read_text().splitlines(), 1):
        if line.strip() and not line.lstrip().startswith("#"):
            try:
                pats.append(("private-name", re.compile(line.strip(), re.I)))
            except re.error as ex:
                return [], f"private-name list line {n} is not a valid pattern: {ex}"
    if not pats:
        return [], "the local private-name list has no patterns"
    return pats, ""


def scan_nothing_private(root: Path, opts) -> Outcome:
    files = [p for p in repo_files(root) if not p.startswith(("design/", ".superpowers/"))]
    if opts.public and not opts.canary:
        # A public clone (CI) has no private-name list: the home-network range is still checked, as it
        # always was in CI; the private names are NOT RUN, and said so.
        pats, err = [], ""
        print("    ! the private-name patterns are NOT RUN: --public (no local list in this clone). This is not a pass.")
    else:
        pats, err = private_patterns(opts)
    if err:
        return Outcome(couldnt=err)
    rules = [("home-network-address", HOME_NET)] + pats
    f = []
    for rel in files:
        try:
            raw = (root / rel).read_bytes()
        except OSError as ex:
            return Outcome(couldnt=f"{rel} can't be read: {ex}")
        if b"\0" in raw[:8000]:
            continue                     # binary (images, fonts)
        for n, line in enumerate(raw.decode("utf-8", errors="replace").split("\n"), 1):
            for cat, pat in rules:
                if pat.search(line):
                    f.append(Finding(rel, n, cat, "(not shown: it is private)"))
                    break
    return Outcome(f, cover(files, "every tracked file outside design/ and .superpowers/") +
                   f", {len(pats)} private-name patterns")


def scan_history(rng: str, opts) -> Outcome:
    if opts.public:
        pats, err = [], ""
        print("    ! the private-name patterns are NOT RUN: --public (no local list in this clone). This is not a pass.")
    else:
        pats, err = private_patterns(opts)
    if err:
        return Outcome(couldnt=err)
    r = subprocess.run(["git", "-C", str(REPO), "log", "-p", "--no-color", *rng.split()], capture_output=True,
                       text=True, errors="replace")
    if r.returncode != 0:
        return Outcome(couldnt=f"git log {rng} failed: {r.stderr.strip()}")
    rules = [("home-network-address", HOME_NET)] + pats + ATTRIBUTION
    # G1: the same parser, over a planted log, must catch both kinds before it judges the real one.
    canary = ("commit 1234567890abcdef\n    a message\n+on 10." + "10.3.3\n\ncommit abcdef1234567890\n"
              "    🤖 Generated with Claude Code\n")
    if {x.cat for x in history_findings(canary, rules)} != {"home-network-address", "attribution-line"}:
        return Outcome(couldnt="GUARD BROKEN: the history scan missed a planted breach")
    f = history_findings(r.stdout, rules)
    n = len(re.findall(r"^commit ", r.stdout, re.M))
    return Outcome(f, f"{n} commits in {rng} (messages and changes; canary caught)")


def history_findings(text: str, rules) -> list[Finding]:
    f, commit = [], "?"
    for line in text.split("\n"):
        if line.startswith("commit "):
            commit = line.split()[1][:10]
        for cat, pat in rules:
            if pat.search(line):
                f.append(Finding(f"commit {commit}", 0, cat, "(not shown: it is private)" if cat != "attribution-line"
                                 else line.strip()[:100]))
                break
    return f


SAMPLE = "backend/internal/database/sample.json"
SAMPLE_NUMERIC = re.compile(r'"(url|awayUrl)": *"[a-z]+://([^/@"]*@)?\[?[0-9a-fA-F.:]+\]?([:/"])|'
                            r'(^|[^0-9.])[0-9]{1,3}(\.[0-9]{1,3}){3}([^0-9.]|$)')


def scan_sample(root: Path, opts) -> Outcome:
    if not (root / SAMPLE).is_file():
        return Outcome(couldnt=f"{SAMPLE} is missing")
    f = grep(root, [SAMPLE], [("numeric-address", SAMPLE_NUMERIC)], skip_comments=False)
    t = root / "backend/internal/database/sample_test.go"
    text = t.read_text() if t.is_file() else ""
    for fn in ["TestSample_AddressesAreMadeUpOrWellKnown", "TestSample_NoPrivateTextAnywhere"]:
        if f"func {fn}(" not in text:
            f.append(Finding("backend/internal/database/sample_test.go", 0, "address-test-missing", fn))
    return Outcome(f, "sample.json and its two address tests")


# ---------------------------------------------------------------------------------------------
# Guard: no-dev-code (tenet 2)
# ---------------------------------------------------------------------------------------------

# Every file that runs `go build` is one of these. A new one fails until it is put in a list.
DEV_BUILDS = {
    "scripts/dev.sh": "the developer's own dev build",
    "scripts/deploy-local.sh": "the owner's dev-box deploy (its tags are dev-only extras)",
    "tests/prerelease/start-test-server.sh": "the test suite's dev build",
    "tests/prerelease/upgrade/build-new.sh": "the upgrade proof's dev build",
    "tests/prerelease/upgrade/prepare-old.sh": "the upgrade proof's old releases",
    ".github/workflows/ci.yml": "CI test builds (the release smoke builds untagged)",
    "scripts/hooks/pre-push": "a compile check to /dev/null",
}
NOT_A_BUILD = re.compile(r"(^scripts/lib/tenet_guards\.py$|^scripts/check-tenets\.sh$|\.md$|_test\.go$|"
                         r"\.test\.ts$|^backend/internal/web/web\.go$|^scripts/build-helper-bundle\.sh$)")
GO_BUILD = re.compile(r"\bgo\s+build\b")
TAGS = re.compile(r"(^|\s)-tags(\s|=)|GOFLAGS\s*[:=]")


def scan_no_dev_code(root: Path, opts) -> Outcome:
    f, seen = [], 0
    for rel in repo_files(root):
        if NOT_A_BUILD.search(rel):
            continue
        try:
            text = (root / rel).read_text(encoding="utf-8")
        except (OSError, UnicodeDecodeError):
            continue
        if not GO_BUILD.search(text):
            continue
        # Join continued lines, drop comments.
        joined = re.sub(r"\\\n", " ", text)
        cmds = [(n, l) for n, l in enumerate(joined.split("\n"), 1)
                if GO_BUILD.search(l) and not COMMENT_LINE.match(l)]
        if not cmds:
            continue
        seen += 1
        if rel in SHIPPED_BUILDS:
            for n, l in cmds:
                if TAGS.search(l):
                    f.append(Finding(rel, n, "shipped-build-sets-tags", l.strip()[:140]))
            for n, l in enumerate(joined.split("\n"), 1):
                if re.search(r"\bGOFLAGS\b", l) and not COMMENT_LINE.match(l):
                    f.append(Finding(rel, n, "shipped-build-sets-goflags", l.strip()[:140]))
        elif rel not in DEV_BUILDS:
            f.append(Finding(rel, cmds[0][0], "unclassified-build",
                             "runs `go build` but is in neither the shipped nor the dev list"))
    for rel in SHIPPED_BUILDS:
        if not opts.canary and not (root / rel).is_file():
            f.append(Finding(rel, 0, "shipped-build-missing", "listed as a shipped build but missing"))
    return Outcome(f, f"{seen} files that run go build ({len(SHIPPED_BUILDS)} shipped, {len(DEV_BUILDS)} dev)")


# ---------------------------------------------------------------------------------------------
# Guard: release-matrix (tenet 4)
# ---------------------------------------------------------------------------------------------

WANT_TARGETS = {("linux", "amd64"), ("linux", "arm64"), ("darwin", "amd64"), ("darwin", "arm64"),
                ("windows", "amd64")}


def scan_release_matrix(root: Path, opts) -> Outcome:
    rel = ".github/workflows/release.yml"
    if not (root / rel).is_file():
        return Outcome(couldnt=f"{rel} is missing")
    text = (root / rel).read_text()
    got = set(re.findall(r"-\s*os:\s*(\w+)\s*\n\s*arch:\s*(\w+)", text))
    f = [Finding(rel, 0, "target-missing", f"{o}/{a} is not built") for o, a in sorted(WANT_TARGETS - got)]
    f += [Finding(rel, 0, "32-bit-target", f"{o}/{a}: HOPS is 64-bit only") for o, a in sorted(got)
          if a in ("386", "arm", "armv7", "armv6")]
    return Outcome(f, f"{len(got)} release targets")


# ---------------------------------------------------------------------------------------------
# Wording guards over docs and visible strings (Rulings R5, R8, R12, R19, R21)
# ---------------------------------------------------------------------------------------------

def visible_sources(root: Path) -> list[str]:
    """Where HOPS's own words live: the UI, the server's messages, the helper's messages."""
    return pick(root, ["frontend/src", "backend/internal", "helper"], GO + WEB, TEST_FILE)


HIDDEN_EXTRAS = re.compile(r"\b(konami|easter[- ]?eggs?|party[- ]?(time|mode|cycle)|partytime|triple[- ]?click|"
                           r"hidden (extra|surprise|feature)s?|secret (code|mode))\b", re.I)


def scan_hidden_extras(root: Path, opts) -> Outcome:
    docs = user_docs(root, include_changelog=True) + [p for p in ["CONTRIBUTING.md", "ROADMAP.md", "TENETS.md",
                                                                  "RULES-FOR-AGENTS.md"] if (root / p).is_file()]
    ui = [p for p in pick(root, ["frontend/src/lib/components"], (".svelte",))
          if re.search(r"(Help|About|Tip|Whats?New)\w*\.svelte$", p)]
    f = grep(root, docs, [("hidden-extra-named", HIDDEN_EXTRAS)], skip_comments=False)
    f += grep(root, ui, [("hidden-extra-named", HIDDEN_EXTRAS)])
    return Outcome(f, f"{len(docs)} docs (CHANGELOG included), {len(ui)} Help/About/Tips components")


NEW_TAB_DOC = re.compile(r"(Settings\s*›|HOPS's own|this page).{0,80}\bnew (browser )?tab|"
                         r"\bnew (browser )?tab.{0,80}Settings\s*›|link in (that|this) (line|note).{0,40}new tab", re.I)


def scan_new_tab_docs(root: Path, opts) -> Outcome:
    docs = user_docs(root)
    return Outcome(grep(root, docs, [("hops-page-in-new-tab", NEW_TAB_DOC)], skip_comments=False),
                   cover(docs, "user docs"))


NO_ROOM = re.compile(r"not enough (room|space)|too small to show", re.I)
DISK = re.compile(r"\b(disk|drive|storage|free space|SD card|partition)\b", re.I)


def scan_no_room(root: Path, opts) -> Outcome:
    files = visible_sources(root)
    docs = user_docs(root)
    f = [x for x in grep(root, files + docs, [("no-room-wording", NO_ROOM)], skip_comments=True)
         if not DISK.search(x.text)]
    return Outcome(f, f"{len(files)} source files, {len(docs)} user docs")


COMING_SOON = re.compile(r"coming soon|coming in (v?\d|a later|the next)|in a (future|later|coming) "
                         r"(release|version|update)|not yet (available|implemented|supported)|"
                         r"\bplanned for (v?\d|a later|the next)|\bTODO: (ship|finish)", re.I)


def scan_coming_soon(root: Path, opts) -> Outcome:
    files = visible_sources(root)
    docs = user_docs(root)
    return Outcome(grep(root, files + docs, [("coming-soon", COMING_SOON)], skip_comments=True),
                   f"{len(files)} source files, {len(docs)} user docs (CHANGELOG and ROADMAP left out)")


BARE_ADMIN = re.compile(r"""["'`>][^"'`<]*\b(run (it |this |them |the \w+ )?as (an )?administrator|"""
                        r"""as an administrator|with administrator rights|(use|using|with) sudo)\b""", re.I)
HOW = re.compile(r"right-click|Start\b|search|Terminal|PowerShell|Command Prompt|sudo \S|click Yes|enter an "
                 r"administrator|paste", re.I)


def scan_bare_instruction(root: Path, opts) -> Outcome:
    files = visible_sources(root)
    f = [x for x in grep(root, files, [("bare-instruction", BARE_ADMIN)]) if not HOW.search(x.text)]
    return Outcome(f, cover(files, "frontend/src, backend/internal, helper"))


EDIT_WIDTH = re.compile(r"(min|max)-width:\s*(7[01][0-9]|72[0-9])px")
MEDIA_LITERAL = re.compile(r"matchMedia\(\s*['\"`][^'\"`]*width")
WIDTH_HOME = "frontend/src/lib/stores/phoneScreen.ts"


def scan_one_edit_width(root: Path, opts) -> Outcome:
    files = [p for p in pick(root, ["frontend/src"], WEB + (".css",), TEST_FILE) if p != WIDTH_HOME]
    f = grep(root, files, [("own-edit-width", EDIT_WIDTH), ("own-width-query", MEDIA_LITERAL)])
    if not opts.canary and "EDIT_QUERY" not in (root / WIDTH_HOME).read_text():
        f.append(Finding(WIDTH_HOME, 0, "edit-query-missing", "EDIT_QUERY, the one editing width, is gone"))
    return Outcome(f, cover(files, "frontend/src, phoneScreen.ts aside"))


# ---------------------------------------------------------------------------------------------
# Process guards (W5, W8, W12, W13, W19, D6)
# ---------------------------------------------------------------------------------------------

def scan_local_only(root: Path, opts) -> Outcome:
    files = repo_files(root) if is_git(root) else []
    if not opts.canary and not is_git(root):
        return Outcome(couldnt="not a git checkout")
    tracked = []
    if is_git(root):
        r = subprocess.run(["git", "-C", str(root), "ls-files", "--", "design", ".superpowers"],
                           capture_output=True, text=True)
        if r.returncode != 0:
            return Outcome(couldnt=f"git ls-files failed: {r.stderr.strip()}")
        tracked = [p for p in r.stdout.split("\n") if p]
        r = subprocess.run(["git", "-C", str(root), "diff", "--cached", "--name-only", "--", "design", ".superpowers"],
                           capture_output=True, text=True)
        tracked += [p for p in r.stdout.split("\n") if p and p not in tracked]
    f = [Finding(p, 0, "local-file-tracked", "design/ and .superpowers/ never go in the repo") for p in tracked]
    gi = (root / ".gitignore").read_text() if (root / ".gitignore").is_file() else ""
    for need in ["/design/", "/.superpowers/"]:
        if need not in gi.split("\n"):
            f.append(Finding(".gitignore", 0, "local-dir-not-ignored", f"{need} is not in .gitignore"))
    return Outcome(f, f"{len(files)} tracked files, .gitignore")


WEAKENED = [
    ("focused-test", re.compile(r"\b(it|test|describe)\.only\(|\bfit\(|\bfdescribe\(")),
    ("skipped-test", re.compile(r"\b(it|test|describe)\.(skip|fixme|todo)\(|\bxit\(|\bt\.Skip(f|Now)?\(")),
    ("forced-click", re.compile(r"\bforce:\s*true")),
    ("sleep", re.compile(r"\bwaitForTimeout\(|\btime\.Sleep\(|\bsetTimeout\([^,]*,\s*\d{3,}\)\s*\)?;?\s*$")),
]
WEAKENED_ALLOW = re.compile(r"weakened-test:\s*allow\s+\w")


def diff_text(root: Path, opts) -> tuple[str, str]:
    if opts.canary:
        return (root / "canary.diff").read_text(), "the canary diff"
    args = ["git", "-C", str(root), "diff", "--no-color", "-U0"] + (["--cached"] if opts.staged else ["HEAD"])
    r = subprocess.run(args, capture_output=True, text=True, errors="replace")
    if r.returncode != 0:
        raise RuntimeError(f"git diff failed: {r.stderr.strip()}")
    return r.stdout, ("the staged change" if opts.staged else "the change since the last commit")


def scan_weakened_tests(root: Path, opts) -> Outcome:
    try:
        text, what = diff_text(root, opts)
    except RuntimeError as ex:
        return Outcome(couldnt=str(ex))
    f, cur, n, added, tests = [], "", 0, 0, set()
    for line in text.split("\n"):
        if line.startswith("+++ "):
            cur = line[6:] if line.startswith("+++ b/") else ""
            continue
        m = re.match(r"^@@ -\d+(?:,\d+)? \+(\d+)", line)
        if m:
            n = int(m.group(1)) - 1
            continue
        if line.startswith("+") and not line.startswith("+++"):
            n += 1
            if not (TEST_FILE.search(cur) or cur.startswith("tests/")):
                continue
            added += 1
            tests.add(cur)
            if WEAKENED_ALLOW.search(line):
                continue
            for cat, pat in WEAKENED:
                if pat.search(line):
                    f.append(Finding(cur, n, cat, line[1:].strip()[:140]))
                    break
    return Outcome(f, f"{added} added test lines in {len(tests)} test files ({what})")


def scan_npm_only(root: Path, opts) -> Outcome:
    files = repo_files(root)
    bad = [p for p in files if os.path.basename(p) in ("pnpm-lock.yaml", "pnpm-workspace.yaml", "yarn.lock",
                                                         "bun.lockb", "bun.lock")]
    return Outcome([Finding(p, 0, "not-npm", "HOPS uses npm only") for p in bad], cover(files))


ATTRIBUTION = [("attribution-line", re.compile(r"🤖|Generated with \[?Claude Code|generated by claude", re.I))]


def scan_commit_msg_text(text: str, where: str) -> list[Finding]:
    out = []
    for n, line in enumerate(text.split("\n"), 1):
        if line.startswith("#"):
            continue                       # git's own help lines
        for cat, pat in ATTRIBUTION:
            if pat.search(line):
                out.append(Finding(where, n, cat, line.strip()[:120]))
    return out


def scan_commit_message(root: Path, opts) -> Outcome:
    msg = opts.commit_msg or (str(root / "COMMIT_MSG") if opts.canary else "")
    if not msg:
        return Outcome([], "no commit message given (only checked by the commit-msg hook and --history)")
    try:
        text = Path(msg).read_text()
    except OSError as ex:
        return Outcome(couldnt=f"the commit message can't be read: {ex}")
    return Outcome(scan_commit_msg_text(text, "commit message"), "the commit message")


ENFORCED = re.compile(r"[Ee]nforced by:?\*{0,2}\s*(.+)")
TICKED = re.compile(r"`([^`]+)`")


def known_guard_names(root: Path) -> set[str]:
    names = {g.name for g in GUARDS}
    names |= {Path(p).name.replace(".test.ts", "") for p in pick(root, ["frontend/src"], (".test.ts",))}
    fg = REPO.parent / "family-guards" / "checks"
    if fg.is_dir():
        for p in fg.glob("*.py"):
            m = re.search(r'^NAME\s*=\s*"([^"]+)"', p.read_text(), re.M)
            if m:
                names.add(m.group(1))
    names |= {"config-env", "config-env-go", "config-env-web", "no-silent-failures", "no-silent-failures-go",
              "no-silent-failures-web", "family-guards"}
    return names


def scan_rulebook_guards(root: Path, opts) -> Outcome:
    docs = [p for p in ["TENETS.md", "RULES-FOR-AGENTS.md"] if (root / p).is_file()]
    if not opts.canary and len(docs) < 2:
        return Outcome(couldnt="TENETS.md or RULES-FOR-AGENTS.md is missing")
    names = known_guard_names(root) if not opts.canary else {g.name for g in GUARDS} | {"plainWordsGuard"}
    go_tests = None
    f, named = [], 0
    for rel in docs:
        for n, line in enumerate(read(root, rel), 1):
            m = ENFORCED.search(line)
            if not m:
                continue
            for tok in TICKED.findall(m.group(1)):
                named += 1
                if "/" in tok or tok.endswith((".sh", ".py", ".txt")):
                    if not opts.canary and not (root / tok).exists():
                        f.append(Finding(rel, n, "named-file-missing", tok))
                elif tok.endswith(".spec.ts"):
                    if not opts.canary and not list((root / "tests" / "prerelease").rglob(tok)):
                        f.append(Finding(rel, n, "named-spec-missing", tok))
                elif re.match(r"^Test[A-Z]\w+$", tok):
                    if go_tests is None:
                        go_tests = set()
                        for p in pick(root, ["backend", "helper"], ("_test.go",)):
                            go_tests |= set(re.findall(r"^func (Test\w+)\(", (root / p).read_text(), re.M))
                    if tok not in go_tests:
                        f.append(Finding(rel, n, "named-go-test-missing", tok))
                elif tok not in names:
                    f.append(Finding(rel, n, "named-guard-missing", tok))
    return Outcome(f, f"{named} guards named in {len(docs)} rulebooks")


# ---------------------------------------------------------------------------------------------
# Guard: consistency-guards (vitest), with planted-copy canaries
# ---------------------------------------------------------------------------------------------

VITEST_GUARDS = ["buttonVocabulary", "clipboardGuard", "dateTimeGuard", "dialogConsistency", "errorLookGuard",
                 "formControlConsistency", "gridUnitsGuard", "hoverPopupMarks", "iconVocabulary", "legacyRetired",
                 "linkGuard", "newTabGuard", "noUseGlobalButtonGuard", "oneCategoriesWay", "oneIconWay",
                 "picturesRightsWay", "plainWordsGuard", "roundedLook", "textLookGuard", "tickInsetTwin",
                 "wordingThemeGuard", "settings/settingsPages"]
Z = "src/lib/zzcanary/"
# (guard, the test that must fail, how to plant the breach). A plant writes a new file, appends to
# an existing one, or replaces text in one, inside a throwaway copy of frontend/src.
VITEST_CANARIES = [
    ("buttonVocabulary", 'busy and loading words end with', ("write", Z + "C1.svelte", "<p>Saving...</p>\n")),
    ("clipboardGuard", "navigator.clipboard appears only", ("write", Z + "c2.ts", "export const c = () => navigator.clipboard.writeText('x');\n")),
    ("dateTimeGuard", "formatted by the browser's locale", ("write", Z + "c3.ts", "export const s = new Date().toLocaleDateString();\n")),
    ("dialogConsistency", "builds its own dialog", ("write", Z + "C4.svelte", '<div role="dialog">x</div>\n')),
    ("errorLookGuard", "never \"Failed to\"", ("write", Z + "c5.ts", "export const m = 'Failed to load the list';\n")),
    ("formControlConsistency", "no toggle switch", ("write", Z + "C6.svelte", '<div role="switch" aria-checked="true"></div>\n')),
    ("gridUnitsGuard", "half-step", ("write", Z + "c7.ts", "export const t = 'two half-steps down';\n")),
    ("hoverPopupMarks", "only these components write one", ("write", Z + "C8.svelte", "<div data-hover-popup>x</div>\n")),
    ("iconVocabulary", "retired upload/download/tray glyphs", ("write", Z + "C9.svelte", '<Icon icon="mdi:cloud-upload" />\n')),
    ("legacyRetired", "references the legacy machinery", ("write", Z + "c10.ts", "export const x = 'mutateDashboard';\n")),
    ("linkGuard", "sets a colour or text-decoration on a link", ("write", Z + "C11.svelte", "<a href=\"/x\">x</a>\n<style>\n  a { color: red; }\n</style>\n")),
    ("newTabGuard", 'no target="_blank" next to a HOPS address', ("write", Z + "C12.svelte", '<a href="/settings" target="_blank" rel="noopener">x</a>\n')),
    ("noUseGlobalButtonGuard", "no source file under frontend/src has it", ("write", Z + "c13.ts", "export const w = 'Use the global setting';\n")),
    ("oneCategoriesWay", "no page builds its own list", ("write", Z + "C14.svelte", "<CategoryEditDialog />\n")),
    ("oneIconWay", "icon picker is opened only by", ("write", Z + "C15.svelte", "<IconPickerModal />\n")),
    ("picturesRightsWay", "nothing else spells it out", ("write", Z + "C16.svelte", "<p>Only add pictures you have the right to use.</p>\n")),
    ("plainWordsGuard", "Something went wrong", ("write", Z + "c17.ts", "export const e = 'Something went wrong';\n")),
    ("roundedLook", 'no "Plain" look', ("write", Z + "C18.svelte", "<b>Plain</b>\n")),
    ("textLookGuard", "text size below 1rem", ("write", Z + "C19.svelte", "<p class=\"x\">x</p>\n<style>\n  .x { font-size: 0.7rem; }\n</style>\n")),
    ("tickInsetTwin", "--tick-room is TICK_ROOM_PX", ("replace", "src/app.css", r"--tick-room:\s*\d+px;", "--tick-room: 999px;")),
    ("wordingThemeGuard", "never \"Disabled\"", ("append", "src/lib/components/admin/BlockedStatusChecks.svelte", "\n<p>These checks are Disabled</p>\n")),
    ("settings/settingsPages", "no page sets its own <title>", ("append", "src/routes/settings/global/+page.svelte", "\n<svelte:head><title>x</title></svelte:head>\n")),
]


def vitest_run(frontend: Path, files: list[str], out_json: Path) -> tuple[int, str]:
    r = subprocess.run(["npx", "vitest", "run", "--disableConsoleIntercept", "--reporter=default",
                        "--reporter=json", f"--outputFile={out_json}"] + files,
                       cwd=frontend, capture_output=True, text=True, env=tool_env())
    return r.returncode, r.stdout + r.stderr


def vitest_results(out_json: Path) -> dict:
    """{(test file name, full test title): status}"""
    data = json.loads(out_json.read_text())
    res = {}
    for tf in data.get("testResults", []):
        name = tf.get("name", "")
        for a in tf.get("assertionResults", []):
            res[(name, a.get("fullName") or a.get("title", ""))] = a.get("status")
    return res


def planted_copy(tmp: Path) -> Path:
    """A throwaway HOPS: frontend/src copied, everything else linked to the real tree (read only)."""
    hops = tmp / "hops"
    hops.mkdir()
    for e in REPO.iterdir():
        if e.name not in ("frontend", ".git"):
            (hops / e.name).symlink_to(e)
    fe = hops / "frontend"
    fe.mkdir()
    for e in (REPO / "frontend").iterdir():
        if e.name == "src":
            shutil.copytree(e, fe / "src", symlinks=True)
        elif e.name not in ("build", "test-results"):
            (fe / e.name).symlink_to(e)
    return fe


def apply_plant(fe: Path, plant) -> None:
    kind = plant[0]
    p = fe / plant[1]
    if kind == "write":
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(plant[2])
    elif kind == "append":
        p.write_text(p.read_text() + plant[2])
    elif kind == "replace":
        text = p.read_text()
        new, n = re.subn(plant[2], plant[3], text, count=1)
        if not n:
            raise RuntimeError(f"canary plant: {plant[2]!r} not found in {plant[1]}")
        p.write_text(new)


def scan_vitest_guards(root: Path, opts) -> Outcome:
    fe = REPO / "frontend"
    if not (fe / "node_modules" / ".bin" / "vitest").exists():
        return Outcome(couldnt="frontend/node_modules has no vitest (run `npm ci` in frontend/)")
    files = [f"src/lib/{g}.test.ts" for g in VITEST_GUARDS]
    missing = [f for f in files if not (fe / f).is_file()]
    if missing:
        return Outcome([Finding("frontend/" + m, 0, "guard-missing", "a consistency guard was deleted") for m in missing])
    covered = {c[0] for c in VITEST_CANARIES}
    no_canary = [g for g in VITEST_GUARDS if g not in covered]
    if no_canary:
        return Outcome(couldnt=f"guards with no canary (G1): {', '.join(no_canary)}")
    with tempfile.TemporaryDirectory(prefix="hops-guard-canary-") as td:
        td = Path(td)
        # G1 first: a throwaway copy with every breach planted; each named test must now FAIL.
        cfe = planted_copy(td)
        try:
            for c in VITEST_CANARIES:
                apply_plant(cfe, c[2])
        except (OSError, RuntimeError) as ex:
            return Outcome(couldnt=f"the canaries couldn't be planted: {ex}")
        rc, out = vitest_run(cfe, files, td / "canary.json")
        if not (td / "canary.json").is_file():
            return Outcome(couldnt="vitest didn't run in the planted copy:\n" + out[-800:])
        res = vitest_results(td / "canary.json")
        broken = []
        for g, title, _ in VITEST_CANARIES:
            hits = [s for (fn, t), s in res.items() if fn.endswith(f"/src/lib/{g}.test.ts") and title in t]
            if not hits:
                broken.append(f"{g}: no test named like '{title}' ran")
            elif "failed" not in hits:
                broken.append(f"{g}: MISSED its planted breach ('{title}' still passed)")
        if broken:
            return Outcome(couldnt="GUARD BROKEN (a canary failed):\n        " + "\n        ".join(broken))
        # Then the real tree.
        rc, out = vitest_run(fe, files, td / "real.json")
        if not (td / "real.json").is_file():
            return Outcome(couldnt="vitest didn't run:\n" + out[-800:])
        res = vitest_results(td / "real.json")
    cov = dict(re.findall(r"^\[guard\] ([\w/]+): (\d+) files scanned", out, re.M))
    nocov = [g for g in VITEST_GUARDS if g.split("/")[-1] not in cov]
    f = [Finding("frontend/" + fn.split("/frontend/")[-1], 0, "guard-test-failed", t)
         for (fn, t), s in res.items() if s == "failed"]
    if nocov and not f:
        return Outcome(couldnt=f"guards that didn't say what they scanned (G2): {', '.join(nocov)}")
    total = len(res)
    return Outcome(f, f"{len(VITEST_GUARDS)} guard files, {total} tests, {len(VITEST_CANARIES)} planted canaries; "
                      + ", ".join(f"{k} {v}" for k, v in sorted(cov.items())))


# ---------------------------------------------------------------------------------------------
# Guard: family-guards (the shared rules) — delegated to the family runner
# ---------------------------------------------------------------------------------------------

def family_runner() -> Path | None:
    r = subprocess.run(["git", "-C", str(REPO), "config", "--get", "hops.familyGuards"], capture_output=True, text=True)
    p = Path(r.stdout.strip()) if r.stdout.strip() else REPO.parent / "family-guards" / "run.py"
    return p if p.is_file() else None


def scan_family(root: Path, opts) -> Outcome:
    runner = family_runner()
    if runner is None:
        return Outcome(couldnt="the family's shared guard runner isn't next to this repo (../family-guards/run.py, "
                               "or `git config hops.familyGuards <path>`), so the shared rules weren't checked")
    r = subprocess.run([sys.executable, str(runner), str(REPO)], capture_output=True, text=True)
    lines = [l for l in r.stdout.splitlines() if l.strip()]
    for l in lines:
        print("      " + l)
    if r.returncode == 2:
        return Outcome(couldnt="the family runner couldn't check (see above)")
    passes = [l.strip() for l in lines if ": PASS (" in l]
    fails = [l.strip() for l in lines if ": FAIL" in l]
    if r.returncode == 1:
        return Outcome([Finding("family-guards.toml", 0, "shared-rule", l) for l in fails],
                       f"{len(passes) + len(fails)} shared checks (findings above)")
    return Outcome([], f"{len(passes)} shared checks passed (coverage above)")


# ---------------------------------------------------------------------------------------------
# The registry
# ---------------------------------------------------------------------------------------------

GO_FILE = "package x\n\n"
GUARDS: list[Guard] = [
    Guard("no-config-files", "tenet 1", "Go in backend/ and helper/; the user docs",
          "env-var reads (the shared config-env checks do those); whether a new setting is in the GUI",
          scan_no_config_files,
          [("a config library", {"backend/x.go": GO_FILE + 'import "github.com/spf13/viper"\n'}, None),
           ("a config file read", {"backend/x.go": GO_FILE + 'var b, _ = os.ReadFile("hops.yaml")\n'}, None),
           ("YAML outside the importers", {"backend/internal/api/x.go": GO_FILE + 'import "gopkg.in/yaml.v3"\n'}, None),
           ("a doc setting an env var", {"README.md": "Run `export HOPS_PORT=9000` first.\n"}, None),
           ("a doc saying edit a file", {"USER_GUIDE.md": "Then edit the hops.yaml file.\n"}, None),
           ("an env read (public fallback)", {"helper/x.go": GO_FILE + 'var p = os.Getenv("HOPS_PORT")\n'}, None)],
          [("YAML in an importer", {"backend/internal/converters/x.go": GO_FILE + 'import "gopkg.in/yaml.v3"\n'}, None),
           ("process env, waived with a reason", {"backend/x.go": GO_FILE + 'var s = os.Getenv("INVOCATION_ID") // config-guard: allow systemd sets it\n'}, None),
           ("a doc saying there is no file", {"README.md": "HOPS has no config file to edit.\n"}, None)],
          "Settings live in the GUI, stored in SQLite (TENETS.md tenet 1)."),
    Guard("no-cgo", "tenet 4", "Go in backend/ and helper/; the shipped build files", "cgo pulled in by a dependency",
          scan_no_cgo,
          [("import C", {"backend/x.go": GO_FILE + 'import "C"\n'}, None),
           ("a cgo directive", {"helper/x.go": GO_FILE + "// #cgo LDFLAGS: -lm\n"}, None),
           ("CGO on in a shipped build", {"scripts/build.sh": "CGO_ENABLED=1 go build ./cmd/hops\n"}, None)],
          [("CGO off", {"scripts/build.sh": "CGO_ENABLED=0 go build ./cmd/hops\n"}, None)],
          "Keep HOPS pure Go (CGO_ENABLED=0)."),
    Guard("no-telemetry", "tenet 10", "backend/, helper/, frontend/src", "a host built from parts at run time",
          scan_no_telemetry,
          [("sentry", {"frontend/src/x.ts": "init({ dsn: 'https://k@o1.ingest.sentry.io/1' });\n"}, None),
           ("a tracker's SDK", {"frontend/src/x.ts": "import posthog from 'posthog-js';\n"}, None),
           ("plausible", {"frontend/src/x.ts": "s.src = 'https://plausible.io/js/script.js';\n"}, None),
           ("the GitHub API elsewhere", {"backend/x.go": GO_FILE + 'const u = "https://api.github.com/repos/a/b"\n'}, None)],
          [("the version check's own file", {"backend/internal/updatecheck/updatecheck.go":
                                             GO_FILE + 'const u = "https://api.github.com/repos/a/b"\n'}, None),
           ("an icon NAME", {"frontend/src/lib/icons/icon-names.ts": "'mdi:google-analytics',\n"}, None),
           ("a scrollbar is not Rollbar", {"frontend/src/a.css": ".x::-webkit-scrollbar { width: 0; }\n"}, None),
           ("a brand colour", {"frontend/src/a.ts": "'simple-icons:newrelic': '#008C99',\n"}, None)],
          "HOPS never phones home (TENETS.md tenet 10)."),
    Guard("no-outside-assets-src", "Ruling R1; tenets 3 and 10", "frontend/src and frontend/static (code and markup)",
          "an address built at run time; pictures a user's own tile address points at (that is the tile's destination)",
          scan_outside_src,
          [("an outside <img>", {"frontend/src/A.svelte": '<img src="https://pics.example-cdn.net/a.png" alt="" />\n'}, None),
           ("an outside CSS url()", {"frontend/src/a.css": ".x { background: url(https://img.othersite.org/b.jpg); }\n"}, None),
           ("a font CDN", {"frontend/src/a.css": "@import url('https://fonts.googleapis.com/css2?family=Inter');\n"}, None),
           ("the icon API named", {"frontend/src/a.ts": "// falls back to api.iconify.design\n"}, None),
           ("an unlisted outside host", {"frontend/src/a.ts": "export const u = 'https://tracker.othersite.org/x';\n"}, None)],
          [("a link to the project", {"frontend/src/A.svelte": '<a href="https://github.com/weaversgrainthorpe/HOPS/issues">x</a>\n'}, None),
           ("an example address", {"frontend/src/a.ts": "const hint = 'https://nas.example.lan:5001';\n"}, None),
           ("the SVG namespace", {"frontend/src/a.ts": "const x = '<svg xmlns=\"http://www.w3.org/2000/svg\">';\n"}, None)],
          "Everything HOPS draws is HOPS's own copy (Ruling R1)."),
    Guard("no-outside-assets-build", "Ruling R1; tenets 3 and 10", "the built UI (frontend/build, .gz unpacked)",
          "what the page fetches at run time from an address it builds (the CSP and the e2e cover that)",
          scan_outside_build,
          [("a CDN script in a chunk", {"frontend/build/_app/c.js": 'import("https://cdn.example-cdn.net/x.js");\n'}, None),
           ("a Google font in CSS", {"frontend/build/_app/a.css": "@import url(https://fonts.googleapis.com/css);\n"}, None),
           ("the icon API, packed", {"frontend/build/_app/i.js.gz": "GZIP:const a='https://api.iconify.design';\n"}, None)],
          [("the project link", {"frontend/build/_app/c.js": 'const a="https://github.com/weaversgrainthorpe/HOPS";\n'}, None),
           ("an icon NAMED jsdelivr", {"frontend/build/_app/n.js": 'const s="jsdelivr\\njsfiddle";\n'}, None)],
          "Everything HOPS draws is HOPS's own copy (Ruling R1)."),
    Guard("csp-no-outside-hosts", "Ruling R1; tenets 3 and 10", "the page security policy HOPS sends (built by the Go code)",
          "frame-src (an outside page a tile opens is the user's destination: D8)", scan_csp, [], [],
          "Remove the outside source from csp.go.", delegated=True),
    Guard("one-time-zone", "tenet 13", "Go in backend/ and helper/; the one date module",
          "frontend formatting outside dateTime.ts (dateTimeGuard refuses it); times built from parts in SQL",
          scan_one_time_zone,
          [("SQLite now", {"backend/x.go": GO_FILE + "const q = `UPDATE t SET at = datetime('now')`\n"}, None),
           ("a column default", {"backend/x.go": GO_FILE + "const q = `at DATETIME DEFAULT CURRENT_TIMESTAMP`\n"}, None),
           ("the server's zone", {"helper/x.go": GO_FILE + 'var s = t.Local().Format("15:04")\n'}, None),
           ("the browser's zone", {DATE_MODULE: "export const h = (d: Date) => d.getHours();\n"}, None)],
          [("UTC, marked", {"backend/x.go": GO_FILE + "var s = time.Now().UTC().Format(time.RFC3339)\n"}, None)],
          "Store and send UTC marked with Z; show in the HOPS time zone (tenet 13)."),
    Guard("nothing-private", "Ruling W4 (RULES-FOR-AGENTS §8)", "every tracked file outside design/ and .superpowers/",
          "a private value that matches no pattern (keep the local list current); binary files",
          scan_nothing_private,
          [("a home-network address", {"README.md": "Open http://10." + "10.4.4:8080\n"}, None),  # split: this file is tracked
           ("a private name", {"docs/a.md": "on zz-private-canary-host\n"}, None)],
          [("a documentation address", {"README.md": "Open http://192.168.1.10:8080\n"}, None)],
          "Use documentation values (192.168.1.x, .example.lan)."),
    Guard("sample-no-private", "Ruling W4", "the shipped Sample dashboard", "the Sample's text (its Go tests cover that)",
          scan_sample,
          [("a numeric address", {SAMPLE: '{"url": "http://192.168.1.5:8080"}\n',
                                  "backend/internal/database/sample_test.go":
                                  "func TestSample_AddressesAreMadeUpOrWellKnown(\nfunc TestSample_NoPrivateTextAnywhere(\n"}, None),
           ("its tests gone", {SAMPLE: '{"url": "http://nas.lan"}\n'}, None)],
          [("made-up names", {SAMPLE: '{"url": "http://nas.lan"}\n', "backend/internal/database/sample_test.go":
                              "func TestSample_AddressesAreMadeUpOrWellKnown(\nfunc TestSample_NoPrivateTextAnywhere(\n"}, None)],
          "The Sample uses made-up .lan names."),
    Guard("no-dev-code", "tenet 2", "every file that runs `go build`", "a tag set through a variable defined elsewhere",
          scan_no_dev_code,
          [("a shipped build with -tags dev", {"scripts/build.sh": "go build -tags dev ./cmd/hops\n"}, None),
           ("GOFLAGS in a shipped build", {"scripts/build-rc.sh": "GOFLAGS=-tags=dev go build ./cmd/hops\n"}, None),
           ("a new build script nobody listed", {"scripts/new-build.sh": "go build -o x ./cmd/hops\n"}, None),
           ("a continued line", {"Dockerfile": "RUN go build \\\n  -tags partycycle ./cmd/hops\n"}, None)],
          [("the dev script", {"scripts/dev.sh": "go build -tags dev -o hops ./cmd/hops\n"}, None)],
          "Shipped builds set no tags (TENETS.md tenet 2)."),
    Guard("release-matrix", "tenet 4", "the release workflow's targets", "the helper's own targets", scan_release_matrix,
          [("a target dropped", {".github/workflows/release.yml":
                                 "        include:\n          - os: linux\n            arch: amd64\n"}, None),
           ("32-bit", {".github/workflows/release.yml": "".join(f"          - os: {o}\n            arch: {a}\n" for o, a in
                                                                sorted(WANT_TARGETS | {("linux", "386")}))}, None)],
          [("all five", {".github/workflows/release.yml": "".join(f"          - os: {o}\n            arch: {a}\n"
                                                                   for o, a in sorted(WANT_TARGETS))}, None)],
          "Build every 64-bit target (TENETS.md tenet 4)."),
    Guard("no-hidden-extras-in-docs", "Ruling (local rules: hidden extras)", "every doc and the Help/About/Tips components",
          "release notes written outside the repo; the site's screenshots", scan_hidden_extras,
          [("in the changelog", {"CHANGELOG.md": "- Added a Konami code.\n"}, None),
           ("in the guide", {"USER_GUIDE.md": "Try triple-click on the logo.\n"}, None)],
          [("a third-party note", {"README.md": "Third-party licences are listed.\n"}, None)],
          "Hidden extras are found, never announced: take the line out."),
    Guard("no-new-tab-in-docs", "Ruling R8", "the user docs", "code (newTabGuard covers it)", scan_new_tab_docs,
          [("a Settings page in a new tab", {"ICON_MANAGEMENT.md": "Go to **Settings › Icons** (the link in that line opens it in a new tab).\n"}, None)],
          [("a tile's own setting", {"USER_GUIDE.md": "- **In a new tab** (default): opens the address in a new browser tab.\n"}, None)],
          "HOPS's own pages open in the same tab; say where to go instead."),
    Guard("no-room-wording", "Ruling R12", "UI, server and helper strings; the user docs", "a disk-space message",
          scan_no_room,
          [("a folder note", {"frontend/src/a.ts": "export const n = 'Not enough room to show this folder.';\n"}, None)],
          [("a full disk", {"backend/x.go": GO_FILE + 'const m = "There is not enough space on the disk"\n'}, None)],
          "A folder is drawn at its saved size and pages; it never says there is no room."),
    Guard("no-coming-soon", "Ruling R21", "UI, server and helper strings; the user docs (not CHANGELOG/ROADMAP)",
          "a stub that says nothing", scan_coming_soon,
          [("coming soon", {"frontend/src/A.svelte": "<p>Coming soon!</p>\n"}, None),
           ("a later version", {"USER_GUIDE.md": "This will be added in a future release.\n"}, None)],
          [("a plain sentence", {"USER_GUIDE.md": "This shows soon after you save.\n"}, None)],
          "Finish it, or leave it out; never announce it."),
    Guard("bare-instruction", "Ruling R5", "UI, server and helper strings", "instructions other than admin/sudo ones",
          scan_bare_instruction,
          [("run as administrator, no how", {"frontend/src/a.ts": "export const m = 'Run it as administrator.';\n"}, None)],
          [("with the how", {"frontend/src/a.ts": "export const m = 'Open PowerShell as administrator (click Start, type PowerShell, right-click it).';\n"}, None)],
          "Say exactly how: which window, how to open it, what to type."),
    Guard("one-edit-width", "Ruling R11", "frontend/src", "widths written in a way these patterns don't read",
          scan_one_edit_width,
          [("its own edit width", {"frontend/src/A.svelte": "<style>@media (max-width: 720px) { .x { display: none; } }</style>\n"}, None),
           ("its own width query", {"frontend/src/a.ts": "const q = window.matchMedia('(max-width: 719px)');\n"}, None)],
          [("the shared constant", {"frontend/src/a.ts": "const q = window.matchMedia(EDIT_QUERY);\n"}, None)],
          "Use EDIT_QUERY / PHONE_QUERY from lib/stores/phoneScreen.ts."),
    Guard("local-only-dirs", "RULES-FOR-AGENTS §6, §8", "tracked and staged files; .gitignore", "copies under other names",
          scan_local_only,
          [("design/ not ignored", {".gitignore": "/.superpowers/\n"}, None)],
          [("both ignored", {".gitignore": "/design/\n/.superpowers/\n"}, None)],
          "design/ and .superpowers/ stay local: `git rm --cached` them."),
    Guard("no-weakened-tests", "RULES-FOR-AGENTS §5", "test lines added by the change (staged, or since the last commit)",
          "a raised timeout; a weakened assertion", scan_weakened_tests,
          [("a focused test", {"canary.diff": "+++ b/frontend/src/a.test.ts\n@@ -1,0 +2,1 @@\n+it.only('x', () => {});\n"}, None),
           ("a forced click", {"canary.diff": "+++ b/tests/prerelease/e2e/a.spec.ts\n@@ -1,0 +2,1 @@\n+await b.click({ force: true });\n"}, None),
           ("a sleep", {"canary.diff": "+++ b/backend/x_test.go\n@@ -1,0 +2,1 @@\n+\ttime.Sleep(2 * time.Second)\n"}, None)],
          [("product code", {"canary.diff": "+++ b/frontend/src/a.ts\n@@ -1,0 +2,1 @@\n+setTimeout(go, 1500);\n"}, None),
           ("allowed with a reason", {"canary.diff": "+++ b/backend/x_test.go\n@@ -1,0 +2,1 @@\n+\tt.Skip(\"windows\") // weakened-test: allow no symlinks on Windows\n"}, None)],
          "Find the real cause; never weaken a test. A genuine exception says why: `weakened-test: allow <reason>`."),
    Guard("npm-only", "RULES-FOR-AGENTS (toolchain)", "every file in the repo", "a global install", scan_npm_only,
          [("a pnpm lock", {"frontend/pnpm-lock.yaml": "lockfileVersion: 9\n"}, None)],
          [("npm's lock", {"frontend/package-lock.json": "{}\n"}, None)], "Use npm."),
    Guard("commit-message", "Ruling D6 (RULES-FOR-AGENTS §6)", "the commit message (commit-msg hook) and pushed commits",
          "pull-request text written outside the repo", scan_commit_message,
          [("the robot line", {"COMMIT_MSG": "fix: x\n\n🤖 Generated with [Claude Code](https://claude.com/claude-code)\n"}, None)],
          [("the trailer", {"COMMIT_MSG": "fix: x\n\nCo-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>\n"}, None)],
          "The Co-Authored-By trailer only: no 🤖 or 'Generated with Claude Code' line."),
    Guard("rulebook-guards-exist", "RULES-FOR-AGENTS §9", "every `Enforced by:` in TENETS.md and RULES-FOR-AGENTS.md",
          "names written without backticks", scan_rulebook_guards,
          [("a guard that doesn't exist", {"TENETS.md": "- *Enforced by:* `no-such-guard` | review checklist\n"}, None)],
          [("a real one", {"TENETS.md": "- *Enforced by:* `plainWordsGuard` | review checklist\n"}, None)],
          "Name a guard that exists, or build it."),
    Guard("consistency-guards", "tenet 12; Rulings R4, R6-R8, R10, R18, R24-R26",
          "the vitest guards under frontend/src/lib, each proving it fails on a planted breach",
          "the census and the e2e specs (run separately)", scan_vitest_guards, [], [],
          "Fix what the guard test reports.", delegated=True),
    Guard("family-guards", "Rulings R2 and tenet 1 (the family's shared rules)",
          "family-guards.toml's folders, through the family's shared runner",
          "what the shared checks state as not covered (printed above)", scan_family, [], [],
          "Fix the finding, or waive a genuine case inline with its reason.", delegated=True, local_only=True),
]


# ---------------------------------------------------------------------------------------------
# Waivers
# ---------------------------------------------------------------------------------------------

@dataclass
class Waiver:
    lineno: int
    guard: str
    file: str
    breach: str
    count: int
    task: str
    date: str
    matched: int = 0


def load_waivers() -> tuple[list[Waiver], list[str]]:
    if not WAIVERS_FILE.is_file():
        return [], [f"{os.path.relpath(WAIVERS_FILE, REPO)} is missing"]
    out, errs = [], []
    for n, line in enumerate(WAIVERS_FILE.read_text().splitlines(), 1):
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        parts = [p.strip() for p in line.split("|")]
        if len(parts) != 6 or not parts[3].isdigit() or not re.match(r"^Task \d+\w*$", parts[4]) \
                or not re.match(r"^\d{4}-\d{2}-\d{2}$", parts[5]):
            errs.append(f"waiver line {n} isn't 'guard | file | breach | count | Task N | YYYY-MM-DD': {line}")
            continue
        if parts[0] not in {g.name for g in GUARDS}:
            errs.append(f"waiver line {n} names no guard that exists: {parts[0]}")
            continue
        out.append(Waiver(n, parts[0], parts[1], parts[2], int(parts[3]), parts[4], parts[5]))
    return out, errs


def apply_waivers(g: Guard, o: Outcome, waivers: list[Waiver]) -> list[Finding]:
    mine = [w for w in waivers if w.guard == g.name]
    if g.delegated:
        for w in mine:
            w.matched = w.count if str(w.lineno) in o.used_waivers else 0
        return o.findings
    left = []
    for f in o.findings:
        w = next((w for w in mine if fnmatch.fnmatch(f.file, w.file) and f.cat == w.breach), None)
        if w:
            w.matched += 1
        else:
            left.append(f)
    return left


# ---------------------------------------------------------------------------------------------
# Running
# ---------------------------------------------------------------------------------------------

class Opts:
    def __init__(self, **kw):
        self.canary = False
        self.staged = False
        self.build = False
        self.public = False
        self.commit_msg = ""
        self.__dict__.update(kw)


def plant(td: Path, files: dict) -> None:
    for rel, content in files.items():
        p = td / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        if content.startswith("GZIP:"):
            p.write_bytes(gzip.compress(content[5:].encode()))
        else:
            p.write_text(content)


def self_check(g: Guard) -> list[str]:
    """G1: the guard's own scan, over planted trees. Returns what broke."""
    if g.delegated:
        return []
    if not g.must_flag:
        return [f"{g.name}: declares no planted breach: a guard never shown to fail may not run (G1)"]
    broken = []
    for expect, cases in (("flag", g.must_flag), ("pass", g.must_not_flag)):
        for why, files, extra in cases:
            with tempfile.TemporaryDirectory(prefix="hops-guard-") as td:
                td = Path(td)
                plant(td, files)
                _ls_cache.pop(td, None)
                o = g.scan(td, Opts(canary=True, **(extra or {})))
                _ls_cache.pop(td, None)
                if o.couldnt:
                    broken.append(f"{g.name}: couldn't run on its canary '{why}': {o.couldnt}")
                elif expect == "flag" and not o.findings:
                    broken.append(f"{g.name}: MISSED a planted breach it must catch: {why}")
                elif expect == "pass" and o.findings:
                    broken.append(f"{g.name}: FLAGGED a clean sample it must accept: {why}: {o.findings[0].text}")
    return broken


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description="HOPS's own guards (TENETS.md, Rulings).")
    ap.add_argument("--staged", action="store_true", help="no-weakened-tests reads the staged change (pre-commit)")
    ap.add_argument("--build", action="store_true", help="rebuild the UI first when the build is missing or stale")
    ap.add_argument("--public", action="store_true",
                    help="a clone without the local private files: the guards that need them are NOT RUN, said loudly")
    ap.add_argument("--only", default="", help="comma-separated guard names")
    ap.add_argument("--list", action="store_true")
    ap.add_argument("--history", default="", help="scan these commits (e.g. origin/main..HEAD) for private names")
    ap.add_argument("--commit-msg", default="", help="check a commit message file")
    a = ap.parse_args(argv)

    if a.list:
        for g in GUARDS:
            print(f"{g.name:26} {g.rules}\n{'':26} scans: {g.scans}")
        return 0

    waivers, werrs = load_waivers()
    if werrs:
        print("✗ GUARD BROKEN: the waivers file is wrong:")
        for e in werrs:
            print(f"    {e}")
        return 2

    opts = Opts(staged=a.staged, build=a.build, public=a.public, commit_msg=a.commit_msg)

    if a.commit_msg:
        g = next(x for x in GUARDS if x.name == "commit-message")
        broken = self_check(g)
        if broken:
            print("✗ GUARD BROKEN: " + "; ".join(broken))
            return 2
        o = g.scan(REPO, opts)
        if o.couldnt:
            print(f"✗ commit-message: couldn't check: {o.couldnt}")
            return 2
        for f in o.findings:
            print(f"✗ commit message line {f.line}: {f.text}\n  → {g.remedy}")
        return 1 if o.findings else 0

    if a.history:
        o = scan_history(a.history, opts)
        print(f"▸ nothing-private over the commits being pushed: {o.coverage or ''}")
        if o.couldnt:
            print(f"    ✗ COULDN'T CHECK: {o.couldnt}")
            return 2
        for f in o.findings:
            print(f"    ✗ {f.file} [{f.cat}] {f.text}")
        if o.findings:
            print("    → Nothing private goes public, history included: rewrite those commits before pushing.")
            return 1
        print("    ✓ PASS")
        return 0

    only = {x.strip() for x in a.only.split(",") if x.strip()}
    unknown = only - {g.name for g in GUARDS}
    if unknown:
        print(f"✗ no such guard: {', '.join(sorted(unknown))} (see --list)")
        return 2
    run = [g for g in GUARDS if not only or g.name in only]

    print(f"HOPS guards: {len(run)} of {len(GUARDS)} (TENETS.md, RULES-FOR-AGENTS.md; contract in scripts/lib/tenet_guards.py)")
    if waivers:
        print(f"\n!!! {len(waivers)} WAIVER(S) — known breaches a later task owns. Each must still match exactly:")
        for w in waivers:
            print(f"!!!   {w.guard}: {w.file} [{w.breach}] ×{w.count} — {w.task}, {w.date}")
        print()

    worst, summary = 0, []
    for g in run:
        print(f"▸ {g.name} ({g.rules}) — {g.scans}")
        if g.local_only and a.public:
            print("    ! NOT RUN: --public (this clone has no local private files / family runner). This is not a pass.")
            summary.append((g.name, "NOT RUN"))
            continue
        broken = self_check(g)
        if broken:
            print("    ✗ GUARD BROKEN — its verdict on the tree would mean nothing:")
            for b in broken:
                print(f"        {b}")
            worst = 2
            summary.append((g.name, "BROKEN"))
            continue
        if not g.delegated:
            print(f"    canaries: {len(g.must_flag)} planted breaches caught, {len(g.must_not_flag)} clean samples passed")
        try:
            o = g.scan(REPO, opts)
        except (OSError, RuntimeError, subprocess.SubprocessError) as ex:
            o = Outcome(couldnt=f"{type(ex).__name__}: {ex}")
        if o.couldnt:
            print(f"    ✗ COULDN'T CHECK (exit 2, never a pass): {o.couldnt}")
            worst = 2
            summary.append((g.name, "COULDN'T CHECK"))
            continue
        left = apply_waivers(g, o, waivers)
        waived = sum(w.matched for w in waivers if w.guard == g.name)
        if left:
            print(f"    ✗ FAIL — {len(left)} finding(s) over {o.coverage}" + (f", {waived} waived" if waived else ""))
            for f in left[:60]:
                print(f"        {f.file}{':' + str(f.line) if f.line else ''}  [{f.cat}]  {f.text}")
            if len(left) > 60:
                print(f"        … and {len(left) - 60} more")
            print(f"        → {g.remedy}")
            worst = max(worst, 1)
            summary.append((g.name, "FAIL"))
        else:
            print(f"    ✓ PASS — 0 findings over {o.coverage}" + (f" ({waived} waived, listed above)" if waived else ""))
            summary.append((g.name, "PASS"))
        print(f"    not covered: {g.not_covered}")

    # A waiver must match exactly: fewer means the breach shrank or moved (update or remove it); more
    # can't happen (extras are findings).
    stale = [w for w in waivers if any(g.name == w.guard for g in run) and w.matched != w.count
             and not (a.public and next(g for g in GUARDS if g.name == w.guard).local_only)]
    if stale:
        print("\n✗ STALE WAIVER(S) — a waiver that no longer matches exactly hides nothing and must go or be corrected:")
        for w in stale:
            print(f"    scripts/guard-waivers.txt line {w.lineno}: {w.guard} {w.file} [{w.breach}] says ×{w.count}, "
                  f"matched ×{w.matched}")
        worst = max(worst, 1)

    print("\nSummary: " + ", ".join(f"{n} {s}" for n, s in summary))
    if worst == 0:
        print("✓ every guard passed" + (f" ({len(waivers)} waivers, listed at the top)" if waivers else ""))
    elif worst == 1:
        print("✗ a guard found a breach of TENETS.md or RULES-FOR-AGENTS.md. Fix it; if the rule itself is being\n"
              "  redefined, that is the owner's decision, recorded in TENETS.md in the same change.")
    else:
        print("✗ a guard couldn't check, or is broken (exit 2). That is never a pass.")
    return worst


if __name__ == "__main__":
    sys.exit(main())
