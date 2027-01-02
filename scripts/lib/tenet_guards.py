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
when a file was deleted.
"""
from __future__ import annotations

import argparse
import fnmatch
import gzip
import json
import os
import posixpath
import re
import shlex
import shutil
import signal
import subprocess
import sys
import tempfile
import time
from dataclasses import dataclass, field
from pathlib import Path
from typing import Callable

REPO = Path(__file__).resolve().parents[2]
WAIVERS_FILE = REPO / "scripts" / "guard-waivers.txt"
# Local, never committed: patterns for the owner's private names (domain, home path, user names,
# machine names). Public code must not spell them out, so they live beside the local rules.
PRIVATE_PATTERNS_FILE = REPO / ".superpowers" / "private-patterns.txt"
# The rulebook the guards serve. It governs the development and is the maintainers' own: it is kept out of the
# repository (owner, 2026-12-29: "tenets and rules-for-agents are not public"), like design/ and .superpowers/.
# A maintainer's tree holds the two files (or links to them) at its top; a public clone has neither.
RULEBOOK = ("TENETS.md", "RULES-FOR-AGENTS.md")
# Test data that is other projects' own: what real apps answer to a scan, and real site icons. The tests that read
# them run only where the maintainers keep them (owner, 2026-12-29: on the maintainers' computer only); a public
# clone has neither folder, and those tests say so and are skipped there. folder -> (what it holds, the files that
# count, how many there must be at least).
LOCAL_TEST_DATA = {
    "backend/internal/discovery/testdata/real": ("the real apps' saved answers", "*/capture.json", 26),
    "backend/internal/icodecode/testdata/fav": ("the real site icons", "*", 39),
}

# What never goes to GitHub, by its path: in no commit (scan_local_only), and in none being pushed (scan_history).
LOCAL_ONLY = ("design", ".superpowers", *RULEBOOK, *LOCAL_TEST_DATA)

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
    must_flag: list         # [(why, {relpath: content}, extra-opts dict or None)]; a "line" in it is the line to name
    must_not_flag: list
    remedy: str
    delegated: bool = False  # its canaries are run by the tool it calls (vitest, go test, family runner)
    local_only: bool = False  # needs the local private files: NOT RUN (loudly) with --public


# ---------------------------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------------------------

def is_git(root: Path) -> bool:
    return (root / ".git").exists()


# The variables that tell git WHICH repository it is in. A hook runs with them set to the repo being
# committed to, and they beat `git -C <path>`: a guard that runs git in a scratch repo with them still
# set re-initialises the REAL repo and commits to it (Task 177: a canary run from a linked worktree set
# core.bare=true on the main repo and put two commits on the worktree's branch). This is git's own list
# (`git rev-parse --local-env-vars`, git 2.43), with the few git reads that it leaves out; git's list
# from the installed git is added to it when it can be read.
REPO_ENV_VARS = {"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
                 "GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE",
                 "GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX",
                 "GIT_SHALLOW_FILE", "GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_CEILING_DIRECTORIES",
                 "GIT_DISCOVERY_ACROSS_FILESYSTEM"}
_scratch_vars: set | None = None


def scratch_git_env() -> dict:
    """The environment for running git against a path that is NOT the repo being checked (a scratch,
    planted or temporary repo): this process's environment with every repo-locating variable removed,
    so `git -C <path>` really means <path>. Git against the repo being checked keeps the hook's
    environment instead (the staged index is in it)."""
    global _scratch_vars
    if _scratch_vars is None:
        r = subprocess.run(["git", "rev-parse", "--local-env-vars"], capture_output=True, text=True,
                           env={k: v for k, v in os.environ.items() if k not in REPO_ENV_VARS})
        _scratch_vars = REPO_ENV_VARS | ({l.strip() for l in r.stdout.splitlines() if l.strip()}
                                         if r.returncode == 0 else set())
    return {k: v for k, v in os.environ.items() if k not in _scratch_vars and not k.startswith("GIT_CONFIG_KEY_")
            and not k.startswith("GIT_CONFIG_VALUE_")}


def git_env(root: Path | None) -> dict | None:
    """The environment for `git -C root`: the hook's own (None) for the repo being checked, the scratch
    one for any other path."""
    return None if root is None or Path(root).resolve() == REPO else scratch_git_env()


_ls_cache: dict = {}


def repo_files(root: Path) -> list[str]:
    """Every file the repo has or is about to have: tracked, plus new files not ignored."""
    if root in _ls_cache:
        return _ls_cache[root]
    if is_git(root):
        r = subprocess.run(["git", "-C", str(root), "ls-files", "-co", "--exclude-standard", "-z"],
                           capture_output=True, text=True, env=git_env(root))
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

# Case-insensitive, and the bare names too, as the old CI grep was: an SDK is caught by its call
# (Mixpanel.init, PostHog.init, amplitude.getInstance, Sentry.init) as well as by its host.
TELEMETRY = re.compile(
    r"sentry\.io|@sentry/|\bsentry\.init\b|\bposthog\b|google-analytics|googletagmanager|\bgtag\(|\bmixpanel\b|"
    r"\bamplitude\b|plausible\.io|umami\.is|api\.segment\.io|cdn\.segment\.com|datadoghq\.com|@datadog/|"
    r"newrelic\.com|nr-data\.net|@newrelic/|\bbugsnag\b|\brollbar\b|\bhotjar\b|matomo\.(js|php)|clarity\.ms|"
    r"\blogrocket\b|\bfullstory\b|heapanalytics\.com|honeybadger\.io|appsignal\.com|\bstatsig\b|"
    r"\blaunchdarkly\b|\bopenreplay\b|\bsmartlook\b|\bmouseflow\b|mc\.yandex\.ru", re.I)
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
    r"""\b(src|srcset|poster|href)\s*=\s*\{?\s*["'`](https?:)?//|url\(\s*["']?(https?:)?//|@import\s+(url\()?\s*["']?(https?:)?//|"""
    r"""\bfetch\(\s*["'`]https?://|new\s+(Image|EventSource|WebSocket|Worker)\([^)]*["'`]https?://|"""
    r"""<(link|script|img|source|video|audio)\b[^>]*\b(href|src)\s*=\s*["']https?://""", re.I)
# Icon APIs, CDNs and font hosts: never named in code at all, not even in a comment.
CDN_HOST = re.compile(r"api\.iconify\.design|api\.simplesvg\.com|api\.unisvg\.com|\bcdn\.[a-z0-9-]+\.[a-z]|unpkg\.com|"
                      r"jsdelivr\.net|cdnjs\.cloudflare|fonts\.googleapis|fonts\.gstatic|use\.fontawesome|"
                      r"kit\.fontawesome|gravatar\.com|bootstrapcdn\.com|ajax\.googleapis", re.I)
URL_HOST = re.compile(r"https?://([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+|localhost)\b")
# Addresses that are never drawn: links that leave HOPS for its own project pages and licences, the
# SVG/XML namespace, and documentation/example addresses (RFC 2606/6761/5737, made-up .lan names).
LEAVING_HOPS = {"github.com", "fontawesome.com", "simpleicons.org", "svelte.dev"}
# A leaving-HOPS address is let through only where it IS a destination: an <a href>, a safeOpenUrl
# call, a .startsWith check of an answer, or a page-address constant (FOO_URL = '...') that names no
# picture, font, script or style. Anywhere else it may be drawn, so it is flagged.
LEAVING_CTX = re.compile(r"<a\b[^>]*\bhref\s*=|\bsafeOpenUrl\(|\.startsWith\(|\b[A-Z][A-Z0-9_]*_URL\s*=", re.I)
ASSET_URL = re.compile(r"https?://\S+?\.(png|jpe?g|gif|svg|webp|ico|avif|bmp|woff2?|ttf|otf|css|m?js)\b", re.I)
# The XML namespace is a name, never fetched: only beside xmlns / namespaceURI.
NAMESPACE_CTX = re.compile(r"xmlns|namespaceURI|createElementNS")
# Documentation and made-up addresses only: RFC 2606/6761 names, made-up .lan names, 192.168.1.x,
# RFC 5737, and the "your tailnet" placeholder (never a real tailnet host).
EXAMPLE_HOST = re.compile(r"^(localhost|127\.0\.0\.1|(.+\.)?example(\.(com|org|net|lan))?|.+\.(lan|invalid|test|"
                          r"localhost)|(.+\.)?(your-)?tailnet\.ts\.net|192\.168\.1\.\d+|192\.0\.2\.\d+|"
                          r"198\.51\.100\.\d+|203\.0\.113\.\d+)$", re.I)
PROTO_RELATIVE = re.compile(r"""\b(src|srcset|poster|href)\s*=\s*\{?\s*["'`]//[A-Za-z0-9]|url\(\s*["']?//[A-Za-z0-9]|@import\s+(url\()?\s*["']?//""", re.I)


def outside_findings(rel: str, lines: list[str], is_code: Callable[[str], bool], built: bool = False) -> list[Finding]:
    """built: minified output, where the code around an address is gone: a project or namespace address is
    let through there unless it names a picture, font, script or style (the source guard is the strict one)."""
    out = []
    for n, line in enumerate(lines, 1):
        line = line.replace("\n", " ")
        if CDN_HOST.search(line):
            hit = CDN_HOST.search(line).group(0).lower()
            out.append(Finding(rel, n, "cdn" if hit.startswith("cdn.") else hit, line.strip()[:140]))
            continue
        if not is_code(line):
            continue
        if PROTO_RELATIVE.search(line):
            out.append(Finding(rel, n, "outside-picture", line.strip()[:140]))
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
            hl = h.lower()
            if EXAMPLE_HOST.match(h):
                continue
            if hl == "www.w3.org" and (built or NAMESPACE_CTX.search(line)):
                continue
            if hl in LEAVING_HOPS and (built or LEAVING_CTX.search(line)) and not ASSET_URL.search(line):
                continue
            out.append(Finding(rel, n, "unlisted-outside-host" if hl not in LEAVING_HOPS else "outside-host-not-a-link",
                               f"{h}: {line.strip()[:110]}"))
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
    for f in ["package.json", "package-lock.json", "vite.config.ts"]:
        p = fe / f
        if p.is_file() and p.stat().st_mtime > newest:
            newest, which = p.stat().st_mtime, str(p)
    if newest > built:
        return f"the frontend build is older than {os.path.relpath(which, root)}"
    return ""


def rebuild_frontend(root: Path) -> str:
    """Build the UI as scripts/build.sh does, but for 2 of `npm run build`'s steps: the first, which makes the
    committed icon bundle again (that is `npm run icons:check`'s business, and a hook must not rewrite tracked
    files), and the last, scripts/check-old-browsers.mjs, which CI's own build runs."""
    r = subprocess.run(["bash", "-c", "source scripts/lib/node.sh && cd frontend && npx vite build && "
                                      "node scripts/pack-gzip.mjs build"],
                       cwd=root, capture_output=True, text=True, env=tool_env())
    if r.returncode != 0:
        return "the frontend build failed: " + (r.stderr or r.stdout).strip()[-400:]
    return ""


# How long the guard waits for another build: the hook that runs every guard has 5 minutes in all.
BUILD_LOCK_WAIT_S = 180


def lock_build(root: Path, wait_s: float = BUILD_LOCK_WAIT_S):
    """scripts/lib/ui-build.sh's lock (flock on the frontend folder), so this never builds, or reads, the page while a
    HOPS build is writing it: a build rewrites the icon lists first, which makes the finished page look stale, and a
    rebuild then mixes the 2 (Task 5.A8d). Answers the held descriptor (close it to let go), or None when the other build
    is still running after wait_s."""
    import fcntl
    fd = os.open(root / "frontend", os.O_RDONLY)
    until, said = time.monotonic() + wait_s, False
    while True:
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            return fd
        except BlockingIOError:
            if time.monotonic() >= until:
                os.close(fd)
                return None
            if not said:
                print("    … another HOPS build is running in this folder: waiting for it to finish", flush=True)
                said = True
            time.sleep(0.5)


def scan_outside_build(root: Path, opts) -> Outcome:
    if opts.canary:
        return scan_built_files(root, opts)
    lock = lock_build(root)
    if lock is None:
        return Outcome(couldnt=f"another HOPS build has been running in this folder for over {BUILD_LOCK_WAIT_S // 60} "
                               f"minutes, so the built UI can't be checked. Let it finish, then run the guards again.")
    try:
        return scan_built_files(root, opts)
    finally:
        os.close(lock)


def scan_built_files(root: Path, opts) -> Outcome:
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
                              lambda l: True, built=True)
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
# Guard: schema-shape (Ruling R31)
# ---------------------------------------------------------------------------------------------

def scan_schema_shape(root: Path, opts) -> Outcome:
    """Every table of the database a real fresh start makes (store.FreshInstall on an empty data folder, as cmd/hops's
    start runs it for a new install), and of each database a real upgrade (store.Upgrade) leaves from the data of HOPS
    2.2.1, 3.0.1 and 3.1.0, against the Go schema, by the store's own Go test (TestGuardSchemaShape), which runs its
    canaries first and prints GUARD-CANARY ok and GUARD-COVERAGE; each breach is a `schema-shape:` line naming its table
    and column (and, for an upgraded database, the release). Widened (owner, 2026-12-15) from the tables
    the store's Create makes, and (owner, 2026-12-17) to the upgraded databases; an upgrade that fails is "couldn't"."""
    if shutil.which("go") is None:
        return Outcome(couldnt="go is not installed, so the store's schema can't be checked")
    r = subprocess.run(["go", "test", "-count=1", "-run", "^TestGuardSchemaShape$", "-v", "./internal/store/"],
                       cwd=root / "backend", capture_output=True, text=True, env=tool_env())
    out = r.stdout + r.stderr
    cov = re.search(r"GUARD-COVERAGE (.+)", out)
    canary = "GUARD-CANARY ok" in out
    lines = [l.split("schema-shape:", 1)[1].strip() for l in out.splitlines() if "schema-shape:" in l]
    if r.returncode != 0:
        if not canary or not lines:
            return Outcome(couldnt="the schema-shape guard test didn't run, its canary failed, or a database it checks "
                                   "(the new install's, or an upgraded one) couldn't be made:\n        "
                                   + "\n        ".join(out.splitlines()[-12:]))
        return Outcome([Finding("backend/internal/store", 0, "schema-shape", l) for l in lines[:40]],
                       cov.group(1) if cov else "")
    if not canary or not cov:
        return Outcome(couldnt="the schema-shape guard test passed without proving its canary or saying what it read")
    return Outcome([], cov.group(1))


# ---------------------------------------------------------------------------------------------
# Guard: no-json-in-database (Ruling R31: no JSON in any column; owner's approval 2026-12-15)
# ---------------------------------------------------------------------------------------------

def scan_no_json_in_db(root: Path, opts) -> Outcome:
    """The store's own Go test (TestGuardNoJSONInDatabase) runs its canaries first and prints GUARD-CANARY ok and
    GUARD-COVERAGE; each breach is a `no-json-in-database:` line naming its file and line: a store file importing
    encoding/json that isn't on its list of files with reasons, or a value made by JSON sent to the database."""
    if shutil.which("go") is None:
        return Outcome(couldnt="go is not installed, so whether JSON reaches the database can't be checked")
    r = subprocess.run(["go", "test", "-count=1", "-run", "^TestGuardNoJSONInDatabase$", "-v", "./internal/store/"],
                       cwd=root / "backend", capture_output=True, text=True, env=tool_env())
    out = r.stdout + r.stderr
    cov = re.search(r"GUARD-COVERAGE (.+)", out)
    canary = "GUARD-CANARY ok" in out
    lines = [l.split("no-json-in-database:", 1)[1].strip() for l in out.splitlines() if "no-json-in-database:" in l]
    if r.returncode != 0:
        if not canary or not lines:
            return Outcome(couldnt="the no-json-in-database guard test didn't run, or its canary failed:\n        "
                                   + "\n        ".join(out.splitlines()[-12:]))
        f = []
        for l in lines[:40]:
            m = re.match(r"(\S+?):(\d+):\s*(.*)", l)
            f.append(Finding("backend/" + m.group(1), int(m.group(2)), "json-in-database", m.group(3)) if m else
                     Finding("backend/internal/store", 0, "json-in-database", l))
        return Outcome(f, cov.group(1) if cov else "")
    if not canary or not cov:
        return Outcome(couldnt="the no-json-in-database guard test passed without proving its canary or saying what it read")
    return Outcome([], cov.group(1))


# ---------------------------------------------------------------------------------------------
# Guard: data-folder-files (Ruling R31: the files of the data folder; owner's approval 2026-12-15)
# ---------------------------------------------------------------------------------------------

def scan_data_folder_files(root: Path, opts) -> Outcome:
    """HOPS's own steps (a new install's start, a save, a backup, an import, a restore staged and applied by the next
    start, an upgrade's start) run in a data folder of their own by cmd/hops's Go test (TestGuardDataFolderFiles),
    which runs its canaries first and prints GUARD-CANARY ok and GUARD-COVERAGE; each file left outside Ruling R31's
    list is a `data-folder-files:` line naming the file and the step."""
    if shutil.which("go") is None:
        return Outcome(couldnt="go is not installed, so the data folder's files can't be checked")
    r = subprocess.run(["go", "test", "-count=1", "-run", "^TestGuardDataFolderFiles$", "-v", "./cmd/hops/"],
                       cwd=root / "backend", capture_output=True, text=True, env=tool_env())
    out = r.stdout + r.stderr
    cov = re.search(r"GUARD-COVERAGE (.+)", out)
    canary = "GUARD-CANARY ok" in out
    lines = [l.split("data-folder-files:", 1)[1].strip() for l in out.splitlines() if "data-folder-files:" in l]
    if r.returncode != 0:
        if not canary or not lines:
            return Outcome(couldnt="the data-folder-files guard test didn't run, or its canary failed:\n        "
                                   + "\n        ".join(out.splitlines()[-12:]))
        return Outcome([Finding("the data folder", 0, "data-folder-file", l) for l in lines[:40]], cov.group(1) if cov else "")
    if not canary or not cov:
        return Outcome(couldnt="the data-folder-files guard test passed without proving its canary or saying what it read")
    return Outcome([], cov.group(1))


# ---------------------------------------------------------------------------------------------
# Guard: twins-generated (Ruling R28)
# ---------------------------------------------------------------------------------------------

def scan_twins_generated(root: Path, opts) -> Outcome:
    """The browser's lists (frontend/src/lib/generated, frontend/src/test/generated) are exactly what the
    Go lists make: backend/cmd/twinsgen's own Go test (TestGuardTwinsGenerated) runs its canaries first and
    prints GUARD-CANARY ok and GUARD-COVERAGE; each difference is a `twins-generated:` line."""
    if shutil.which("go") is None:
        return Outcome(couldnt="go is not installed, so the generated lists can't be compared with the Go lists")
    r = subprocess.run(["go", "test", "-count=1", "-run", "^TestGuardTwinsGenerated$", "-v", "./cmd/twinsgen/"],
                       cwd=root / "backend", capture_output=True, text=True, env=tool_env())
    out = r.stdout + r.stderr
    cov = re.search(r"GUARD-COVERAGE (.+)", out)
    canary = "GUARD-CANARY ok" in out
    lines = [l.split("twins-generated:", 1)[1].strip() for l in out.splitlines() if l.startswith("twins-generated:")]
    if r.returncode != 0:
        if not canary or not lines:
            return Outcome(couldnt="the twins-generated guard test didn't run, or its canary failed:\n        "
                                   + "\n        ".join(out.splitlines()[-12:]))
        return Outcome([Finding("frontend/src/lib/generated", 0, "twins-generated", l) for l in lines[:40]],
                       cov.group(1) if cov else "")
    if not canary or not cov:
        return Outcome(couldnt="the twins-generated guard test passed without proving its canary or saying what it read")
    return Outcome([], cov.group(1))


# ---------------------------------------------------------------------------------------------
# Guard: shared-rule-twins (Ruling R28, its one exception)
# ---------------------------------------------------------------------------------------------

TWIN_OF = re.compile(r"\btwin of\b", re.I)
SHARED_CASES = re.compile(r"shared cases:\s*([\w./-]+\.json)", re.I)
# A browser twin comment names the server's side (it is a Go/TypeScript twin): configdoc.X, a backend/ path,
# a .go file, "Go" or the server.
NAMES_SERVER = re.compile(r"configdoc\.|backend/|\.go\b|\bGo\b|\bserver(?:'s)?\b", re.I)
TWIN_SOURCES = re.compile(r"^(backend|helper)/.*(?<!_test)\.go$|^frontend/src/.*(?<!\.test)\.(ts|svelte)$")


LINE_COMMENT = re.compile(r"^\s*//")
# A quoted path in a test (Go "…" or `…`, TypeScript '…', "…" or `…`).
QUOTED_PATH = re.compile(r"""["'`]([\w./-]+\.json)["'`]""")


def opened_paths(rel: str, text: str) -> set[str]:
    """The case files a test opens, as repo paths: each quoted path outside comments, read relative to the
    test's own folder (Go's os.ReadFile, a TypeScript import), to frontend/ (process.cwd() in vitest), or to
    the repo. A path named only in a comment doesn't count, nor a file of the same name in another folder."""
    out, in_block = set(), False
    here = posixpath.dirname(rel)
    for line in text.split("\n"):
        code = line
        if in_block:
            if "*/" not in code:
                continue
            code, in_block = code.split("*/", 1)[1], False
        stripped = code.lstrip()
        if stripped.startswith("//") or stripped.startswith("*"):
            continue
        if stripped.startswith("/*"):
            if "*/" not in stripped:
                in_block = True
            continue
        for lit in QUOTED_PATH.findall(code):
            for base in (here, "frontend", ""):
                out.add(posixpath.normpath(posixpath.join(base, lit)))
    return out
COMMENT_MARK = re.compile(r"^\s*(//+|/\*\*?|\*/|\*|<!--)|\*/\s*$")


def comment_block(lines: list[str], i: int) -> str:
    """The whole comment line i is in: its run of // lines, or its /* … */ (JSDoc, CSS) block."""
    if "//" in lines[i] and "/*" not in lines[i]:
        a = b = i
        while a > 0 and LINE_COMMENT.match(lines[a - 1]):
            a -= 1
        while b + 1 < len(lines) and LINE_COMMENT.match(lines[b + 1]):
            b += 1
    else:
        a = i
        while a > 0 and "/*" not in lines[a] and "*/" not in lines[a - 1]:
            a -= 1
        b = i
        while b + 1 < len(lines) and "*/" not in lines[b]:
            b += 1
    return "\n".join(lines[a:b + 1])


def scan_shared_rule_twins(root: Path, opts) -> Outcome:
    """Every rule kept as two copies (Go and the browser's TypeScript) says so with a `Twin of` comment that
    names its shared file of cases (`shared cases: <path>.json`), and both sides' tests open that file: its path,
    quoted in the test's code (not a comment), read from the test's folder, frontend/ or the repo."""
    files = [p for p in repo_files(root) if TWIN_SOURCES.match(p)]
    tests = [p for p in repo_files(root) if p.endswith(("_test.go", ".test.ts"))]
    test_text: dict[str, set[str]] = {}
    f, twins, out_of_scope, named = [], 0, 0, set()
    for rel in files:
        lines = read(root, rel)
        seen_blocks = set()
        for n, line in enumerate(lines):
            if not TWIN_OF.search(line):
                continue
            block = comment_block(lines, n)
            if block in seen_blocks:
                continue
            seen_blocks.add(block)
            if not rel.endswith(".go") and not NAMES_SERVER.search(block):
                out_of_scope += 1          # a browser twin of CSS or a component, not of the server
                continue
            twins += 1
            # the comment's words, without its markers, so a path broken across lines still reads
            words = " ".join(COMMENT_MARK.sub("", l).strip() for l in block.split("\n"))
            m = SHARED_CASES.search(words)
            if not m:
                f.append(Finding(rel, n + 1, "twin-without-shared-cases", line.strip()[:140]))
                continue
            path = m.group(1)
            named.add(path)
            if not (root / path).is_file():
                f.append(Finding(rel, n + 1, "shared-cases-missing", f"{path} doesn't exist"))
                continue
            want = posixpath.normpath(path)
            sides = set()
            for t in tests:
                if t not in test_text:
                    test_text[t] = opened_paths(t, (root / t).read_text(encoding="utf-8", errors="replace"))
                if want in test_text[t]:
                    sides.add("go" if t.endswith(".go") else "ts")
            if sides != {"go", "ts"}:
                f.append(Finding(rel, n + 1, "shared-cases-one-sided",
                                 f"{path} is read by {' and '.join(sorted(sides)) or 'no'} tests; both the Go and the browser's tests must run it"))
    return Outcome(f, f"{len(files)} Go and browser source files; {twins} Go/browser twin comments naming "
                      f"{len(named)} shared case files; {out_of_scope} browser twins of CSS or a component left out")


# ---------------------------------------------------------------------------------------------
# Guard: one-time-zone (tenet 13)
# ---------------------------------------------------------------------------------------------

# SQL's own clock words, in every Go file, the one helper (hopstime) included (owner, 2026-12-15: "no SQL clock word
# anywhere, hopstime included"): a moment is written by HOPS's clock (hopstime.NowMillis), never read from the
# database's. The words: CURRENT_TIMESTAMP/DATE/TIME; 'now' (or "now", which SQLite reads as the same text) given to
# date, time, datetime, julianday, strftime or unixepoch; those with no time at all (date(), unixepoch(), and
# strftime with only its format), which SQLite reads as now; and the server's zone ('localtime').
TZ_SQL_CLOCK = [
    ("sql-clock-word", re.compile(r"\bCURRENT_(TIMESTAMP|DATE|TIME)\b|'localtime'|"
                                  r"(?<![.\w])(date|time|datetime|julianday|strftime|unixepoch)\s*\([^)]*['\"]now['\"]|"
                                  r"(?<![.\w])(date|time|datetime|julianday|unixepoch)\s*\(\s*\)|"
                                  r"(?<![.\w])strftime\s*\(\s*'[^']*'\s*\)", re.I)),
]
# Guard tests plant clock words on purpose, as their canaries (schema_shape_guard_test.go).
TZ_SQL_SKIP = re.compile(r"_guard_test\.go$")

TZ_GO = [
    ("server-local-format", re.compile(r"\btime\.Now\(\)\.Format\(")),
    ("server-local-zone", re.compile(r"\.Local\(\)|\btime\.Local\b")),
    # Every moment is written by the one helper (hopstime.Stamp, Clock, Words, FileStamp…): a time
    # formatted anywhere else, for a person or for storing, is refused.
    ("format-outside-helper", re.compile(r"\.Format\(\s*(time\.[A-Z]\w*|\"[^\"]*(2006|Jan|Mon|MST|Kitchen|15:04|03:04|3:04|:04:05)[^\"]*\")")),
    # AppendFormat takes the layout second: AppendFormat(dst, layout).
    ("format-outside-helper", re.compile(r"\.AppendFormat\([^,()]*(\([^()]*\))?[^,()]*,\s*(time\.[A-Z]\w*|\"[^\"]*(2006|Jan|Mon|MST|Kitchen|15:04|03:04|3:04|:04:05)[^\"]*\")")),
    # A time layout kept in a string (const layout = "15:04", then t.Format(layout)), anywhere outside
    # the helpers: the layout itself is the breach, whoever formats with it.
    ("time-layout-outside-helper", re.compile(r"\"[^\"]*(2006-01-02|01/02/2006|02/01/2006|15:04|03:04 ?PM|3:04 ?PM|Jan _?2|Mon Jan|Monday, )[^\"]*\"")),
    # Reading a stored moment goes through the one reader (hopstime.Parse), which knows every form.
    ("parse-outside-helper", re.compile(r"\btime\.Parse(InLocation)?\(")),
    # A Go time's own text: "2026-11-25 04:20:57.1 +0000 UTC m=+0.1".
    ("time-text-outside-helper", re.compile(r"\btime\.Now\(\)(\.(UTC|Add|Truncate|Round)\([^()]*\))*\.String\(\)|\bfmt\.\w+\([^\n]*%[vsq][^\n]*,\s*time\.Now\(\)(\.(UTC|Add|Truncate|Round)\([^()]*\))*\s*[,)]")),
]

# A Go name that holds a time.Time, in the file that declares it: a variable or parameter typed
# time.Time (or *time.Time), a field of that type, or a variable set from time.Now(). Its own text
# (.String(), %v / %s in fmt) is refused like any other formatting outside the helper.
GO_TIME_DECL = re.compile(r"\b([A-Za-z_]\w*)\s+\*?time\.Time\b|\b([A-Za-z_]\w*)\s*:?=\s*time\.Now\(\)")


def go_time_text(root: Path, files: list[str]) -> list[Finding]:
    out = []
    for rel in files:
        lines = read(root, rel)
        names = set()
        for line in lines:
            if COMMENT_LINE.match(line):
                continue
            for m in GO_TIME_DECL.finditer(line):
                n = m.group(1) or m.group(2)
                if n and n not in ("var", "func", "return", "type", "const"):
                    names.add(n)
        if not names:
            continue
        alt = "|".join(sorted(re.escape(n) for n in names))
        own_text = re.compile(r"(?<![\w.])(?:\w+\.)*(" + alt + r")\.String\(\)")
        in_fmt = re.compile(r"\bfmt\.\w+\(\s*(\"[^\"]*%[vsq][^\"]*\")([^\n]*)")
        for n, line in enumerate(lines, 1):
            if COMMENT_LINE.match(line):
                continue
            hit = own_text.search(line)
            if not hit:
                m = in_fmt.search(line)
                # The time itself as an argument (", at," or ", r.StartedAt)"), not inside another call.
                if m and re.search(r",\s*(?:\w+\.)*(" + alt + r")\s*[,)]", m.group(2)):
                    hit = m
            if hit:
                out.append(Finding(rel, n, "time-text-outside-helper", line.strip()[:140]))
    return out
TZ_WEB = [("browser-zone", re.compile(r"\.get(Hours|Minutes|Seconds|Date|Day|Month|FullYear|TimezoneOffset)\(\)"
                                      r"|\.toLocale(Date|Time)?String\(|\bnew Date\([^()]*,|\.to(Date|Time)?String\(\)"))]
DATE_MODULE = "frontend/src/lib/utils/dateTime.ts"
# The one shared Go helper: it alone sets Go's clock to UTC and formats moments (tenet 13); it holds no SQL clock
# word either (TZ_SQL_CLOCK reads it too). The helper program has its own copy of the rule (it can't import HOPS's internal code).
TZ_HELPER = re.compile(r"^(backend/internal/hopstime|helper/internal/utcstamp)/")


def scan_one_time_zone(root: Path, opts) -> Outcome:
    go = [p for p in pick(root, ["backend", "helper"], GO, TEST_FILE) if not TZ_HELPER.match(p)]
    # The SQL clock words: every Go file, the helpers and the tests included (only the guard tests' canaries aside).
    every_go = pick(root, ["backend", "helper"], GO, TZ_SQL_SKIP)
    f = grep(root, every_go, TZ_SQL_CLOCK)
    f += grep(root, go, TZ_GO)
    f += go_time_text(root, go)
    # Outside the one date module, dateTimeGuard (vitest) refuses a Date's parts; inside it, the
    # browser's own-zone getters are what tenet 13 replaces with the HOPS time zone.
    web = [p for p in [DATE_MODULE] if (root / p).is_file()]
    f += grep(root, web, TZ_WEB)
    if not opts.canary and not web:
        return Outcome(couldnt=f"{DATE_MODULE} is missing, so the shown times can't be checked")
    return Outcome(f, f"{len(every_go)} Go files for SQL clock words (helpers and tests included, guard tests aside), "
                      f"{len(go)} for Go's own time rules, {len(web)} date module")


# ---------------------------------------------------------------------------------------------
# Guards: nothing-private, sample-no-private (W4)
# ---------------------------------------------------------------------------------------------

HOME_NET = re.compile(r"(^|[^0-9])10\\?\.10\\?\.[0-9]{1,3}\\?\.[0-9]{1,3}")


def private_patterns(opts) -> tuple[list, str]:
    """[(category, pattern)]. The category names the pattern's LINE in the local list, never its value,
    so a finding can be found again without printing what is private."""
    if opts.canary:
        return [("private-name (canary pattern)", re.compile(r"zz-private-canary-host"))], ""
    if not PRIVATE_PATTERNS_FILE.is_file():
        return [], (f"the local private-name list ({os.path.relpath(PRIVATE_PATTERNS_FILE, REPO)}) is missing, so "
                    f"private names can't be checked")
    pats = []
    for n, line in enumerate(PRIVATE_PATTERNS_FILE.read_text().splitlines(), 1):
        if line.strip() and not line.lstrip().startswith("#"):
            try:
                pats.append((f"private-name (pattern line {n})", re.compile(line.strip(), re.I)))
            except re.error as ex:
                return [], f"private-name list line {n} is not a valid pattern: {ex}"
    if not pats:
        return [], "the local private-name list has no patterns"
    # G1 for the list itself: its own "#must-match: <sample>" lines (kept in the local file, as the
    # samples are private too) must each be caught, or the list is broken.
    musts = [l.split(":", 1)[1].strip() for l in PRIVATE_PATTERNS_FILE.read_text().splitlines()
             if l.startswith("#must-match:")]
    if not musts:
        return [], "the local private-name list has no #must-match canaries, so it can't prove it catches anything"
    missed = [i for i, m in enumerate(musts, 1) if not any(p.search(m) for _, p in pats)]
    if missed:
        return [], f"GUARD BROKEN: the private-name list misses its own canary #{', #'.join(map(str, missed))}"
    return pats, ""


IN_A_NAME = "in the file's own name (not shown: … stands for the private part)"


def without_private(name: str, rules) -> str:
    """A file's or tag's name fit to print: each private part of it is shown as …"""
    for cat, pat in rules:
        if cat != "attribution-line":
            name = pat.sub("…", name)
    return name.encode("utf-8", "replace").decode("utf-8")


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
        shown = without_private(rel, rules)
        f += [Finding(shown, 0, cat, IN_A_NAME) for cat, pat in rules if pat.search(rel)][:1]
        try:
            raw = (root / rel).read_bytes()
        except OSError as ex:
            return Outcome(couldnt=f"{shown} can't be read: {type(ex).__name__}")
        if b"\0" in raw[:8000]:
            continue                     # binary (images, fonts): only its name is read
        for n, line in enumerate(raw.decode("utf-8", errors="replace").split("\n"), 1):
            for cat, pat in rules:
                if pat.search(line):
                    f.append(Finding(shown, n, cat, "(not shown: it is private)"))
                    break
    return Outcome(f, cover(files, "every tracked file outside design/ and .superpowers/") +
                   f", {len(pats)} private-name patterns")


def scan_history(rng: str, opts, repo: Path = REPO) -> Outcome:
    """The commits about to be pushed: their messages and changes (merges included, against each
    parent), for private names (in a file's name too), the home-network range and attribution lines; the
    message of each tag pushed with them; the paths that never go to GitHub (LOCAL_ONLY), in every one of the
    commits and not only the last; and each commit that adds or widens a waiver must carry the owner-approval
    trailer (I2/I3)."""
    if opts.public:
        pats, err = [], ""
        print("    ! the private-name patterns are NOT RUN: --public. This is not a pass.")
    else:
        pats, err = private_patterns(opts)
    if err:
        return Outcome(couldnt=err)
    r = subprocess.run(["git", "-C", str(repo), "-c", "core.quotePath=false", "log", "-p", "-m", "--no-color", *rng.split()],
                       capture_output=True, text=True, errors="replace", env=git_env(repo))
    if r.returncode != 0:
        return Outcome(couldnt=f"git log {rng} failed: {r.stderr.strip()}")
    rules = [("home-network-address", HOME_NET)] + pats + ATTRIBUTION
    # G1: the same parser, over a planted log, must catch both kinds, and name the file, first.
    canary = ("commit 1234567890abcdef\n    a message\ndiff --git a/README.md b/README.md\n+++ b/README.md\n+on 10."
              + "10.3.3\n-on 10." + "10.3.4\n\ncommit abcdef1234567890\n    🤖 Generated with Claude Code\n")
    got = history_findings(canary, rules)
    if len(got) != 2 or {x.cat for x in got} != {"home-network-address", "attribution-line"} or \
            not any("README.md" in x.file for x in got):
        return Outcome(couldnt="GUARD BROKEN: the history scan missed a planted breach")
    # Then the whole scan, over a throwaway repository with one of each breach that only a commit or a tag shows.
    if not opts.canary:
        why = history_canary()
        if why:
            return Outcome(couldnt=f"GUARD BROKEN: the history scan {why}")
    f = history_findings(r.stdout, rules)
    # Binary files in the pushed commits (owner, 2026-12-02): the same rule over planted entries first.
    planted = [("c" * 40, "backend/twinsgen", b"\x7fELF\x02\x01\x01\x00"),           # added, deleted later in the range
               ("d" * 40, "frontend/static/hops", b"\x7fELF\x02\x01\x01\x00"),        # a program in an allowed folder
               ("e" * 40, "backend/internal/assets/a.png", b"\x89PNG\r\n\x1a\n")]      # a picture where pictures go
    got = history_binary_findings(planted)
    if [(x.file, x.cat) for x in got] != [("commit cccccccccc", "program-in-history"), ("commit dddddddddd", "program-in-history")]:
        return Outcome(couldnt="GUARD BROKEN: the history scan's binary check missed a planted breach or refused a picture")
    rv = subprocess.run(["git", "-C", str(repo), "rev-list", *rng.split()], capture_output=True, text=True, env=git_env(repo))
    if rv.returncode != 0:
        return Outcome(couldnt=f"git rev-list {rng} failed: {rv.stderr.strip()}")
    commits = [c for c in rv.stdout.split() if c]
    try:
        bins = history_binaries(rng, repo)
        f += history_local_only(commits, repo)
        tags = pushed_tags(rng, repo)
    except RuntimeError as ex:
        return Outcome(couldnt=without_private(str(ex), rules))
    f += history_binary_findings([(c, without_private(p, rules), head) for c, p, head in bins])
    for text in tags:
        f += tag_findings(text, rules)
    for c in commits:
        f += [Finding(f"commit {c[:10]}", 0, x.cat, x.text) for x in commit_waiver_findings(c, repo=repo)]
    return Outcome(f, f"{len(commits)} commits in {rng} (messages, changes and file names, merges included; {len(bins)} binary "
                      f"files added or changed; {len(tags)} tag messages; canaries caught)")


def history_findings(text: str, rules) -> list[Finding]:
    f, commit, cur, named = [], "?", "", set()
    for line in text.split("\n"):
        if line.startswith("commit "):
            commit, cur = line.split()[1][:10], "(message)"
            continue
        m = re.match(r"^\+\+\+ b/(.+)$", line) or re.match(r"^diff --git .* \"?b/(.+?)\"?$", line)
        if m:
            cur = without_private(m.group(1).rstrip("\t"), rules)
        elif cur != "(message)" and line[:1] in ("-", " "):
            continue            # taken out or left as it was: public already, or caught where it was added
        for cat, pat in rules:
            # An attribution line is a rule about commit MESSAGES; a change may quote one (this guard does).
            if cat == "attribution-line" and cur != "(message)":
                continue
            if pat.search(line):
                where = f"commit {commit} {cur or '(message)'}"
                if m:                                  # the line that names the file: said once for each commit and file
                    if (where, cat) not in named:
                        named.add((where, cat))
                        f.append(Finding(where, 0, cat, IN_A_NAME))
                    break
                f.append(Finding(where, 0, cat, "(not shown: it is private)" if cat != "attribution-line"
                                 else line.strip()[:100]))
                break
    return f


def history_local_only(commits: list[str], repo: Path) -> list[Finding]:
    """Each LOCAL_ONLY path that any of the commits holds, whether or not that commit is the one that added it: a later
    commit that takes it out doesn't take it out of what is pushed."""
    ask = [f"{c}:{p}" for c in commits for p in LOCAL_ONLY]
    r = subprocess.run(["git", "-C", str(repo), "cat-file", "--batch-check=there"], input="".join(a + "\n" for a in ask),
                       capture_output=True, text=True, env=git_env(repo))
    answers = r.stdout.splitlines()
    odd = [a for a, q in zip(answers, ask) if a not in ("there", f"{q} missing")]
    if r.returncode != 0 or len(answers) != len(ask) or odd:
        raise RuntimeError(f"whether the commits hold files that never go to GitHub couldn't be read: "
                           f"{(r.stderr.strip() or ' '.join(odd[:1]) or 'git cat-file gave too few answers')}")
    f = []
    for i, p in enumerate(LOCAL_ONLY):
        holds = [c for c, a in zip(commits, answers[i::len(LOCAL_ONLY)]) if a == "there"]
        if holds:
            which = f"commit {holds[0][:10]}" if len(holds) == 1 else f"the oldest {holds[-1][:10]}, the newest {holds[0][:10]}"
            f.append(Finding(p, 0, "local-file-in-history",
                             f"in {len(holds)} of the {len(commits)} commits being pushed ({which}): it never goes to "
                             f"GitHub, so it must come out of every one of them, not only the last"))
    return f


def pushed_tags(rng: str, repo: Path) -> list[str]:
    """The text of each tag that rng pushes and that has one (`git tag -a`): its name, who made it and its message. No
    commit shows it. A tag of a tag gives both."""
    out = []
    for tok in rng.split():
        if tok == "--not":
            break
        if tok.startswith(("-", "^")):
            continue
        at = tok.rsplit("..", 1)[-1] or "HEAD"
        while True:
            kind = subprocess.run(["git", "-C", str(repo), "cat-file", "-t", at], capture_output=True, text=True, env=git_env(repo))
            if kind.returncode != 0:
                raise RuntimeError(f"git cat-file -t {at} failed: {kind.stderr.strip()}")
            if kind.stdout.strip() != "tag":
                break
            tag = subprocess.run(["git", "-C", str(repo), "cat-file", "-p", at], capture_output=True, text=True,
                                 errors="replace", env=git_env(repo))
            if tag.returncode != 0 or not tag.stdout.startswith("object "):
                raise RuntimeError(f"the tag {at} couldn't be read: {tag.stderr.strip()}")
            out.append(tag.stdout)
            at = tag.stdout.split("\n", 1)[0].split()[1]
    return out


def tag_findings(text: str, rules) -> list[Finding]:
    name = re.search(r"^tag (.*)$", text, re.M)
    where = f"tag {without_private(name.group(1), rules) if name else '?'}"
    f = []
    for line in text.split("\n")[1:]:                 # not its first line, the hash of what it is on
        for cat, pat in rules:
            if pat.search(line):
                f.append(Finding(where, 0, cat, line.strip()[:100] if cat == "attribution-line" else
                                 "in the tag's name or message (not shown: it is private)"))
                break
    return f


def history_canary() -> str:
    """In a throwaway repository: a commit with each LOCAL_ONLY path, a harmless file whose name is private and a built
    program whose name has an accent; a commit that takes them all out again; a tag whose message is private. The scan
    must refuse each one, must not print the private name, and must pass the commit before them. "" when it does."""
    private = "zz-private-canary-host"                # private_patterns' own canary pattern
    with tempfile.TemporaryDirectory(prefix="hops-guard-") as td:
        r = Path(td)
        g = lambda *a: subprocess.run(["git", "-C", td, "-c", "user.email=c@example.invalid", "-c", "user.name=c",
                                       "-c", "core.hooksPath=/dev/null", "-c", "tag.gpgSign=false", "-c", "commit.gpgSign=false",
                                       *a], capture_output=True, text=True, env=scratch_git_env())
        g("init", "-q")
        (r / "a.txt").write_text("a\n")
        g("add", "-A"); g("commit", "-qm", "base")
        base = g("rev-parse", "HEAD").stdout.strip()
        plant(r, {p if p in RULEBOOK else f"{p}/x.md": "x\n" for p in LOCAL_ONLY})
        plant(r, {f"docs/{private}-notes.md": "harmless\n", "docs/café": "\x7fELF\x02\x01\x01\x00"})
        g("add", "-A", "-f"); g("commit", "-qm", "add them")
        g("rm", "-rq", "docs", *LOCAL_ONLY); g("commit", "-qm", "take them out")
        g("tag", "-a", "v0", "-m", f"tried on {private}")
        if not base or g("rev-list", "--count", f"{base}..v0").stdout.strip() != "2" or g("ls-files").stdout != "a.txt\n":
            return "couldn't be tried: the throwaway repository couldn't be made"
        clean, bad = (scan_history(x, Opts(canary=True), repo=r) for x in (base, f"{base}..v0"))
        if clean.couldnt or bad.couldnt:
            return f"couldn't read its throwaway repository: {clean.couldnt or bad.couldnt}"
        if clean.findings:
            return f"refused a clean commit: {clean.findings[0].text}"
        shown = [f"{x.file} [{x.cat}] {x.text}" for x in bad.findings]
        want = {**{f"{p} in a commit that a later one put right": f"{p} [local-file-in-history]" for p in LOCAL_ONLY},
                "a private name in a file's name": "docs/…-notes.md [private-name",
                "a built program whose name has an accent": "[program-in-history] docs/café",
                "a private name in a tag's message": "tag v0 [private-name"}
        missed = [why for why, text in want.items() if not any(text in x for x in shown)]
        if missed:
            return f"missed a planted breach: {'; '.join(missed)}"
        return "printed a private name" if any(private in x for x in shown) else ""


SAMPLE = "backend/internal/sampleplace/sample.json"
SAMPLE_NUMERIC = re.compile(r'"(url|awayUrl)": *"[a-z]+://([^/@"]*@)?\[?[0-9a-fA-F.:]+\]?([:/"])|'
                            r'(^|[^0-9.])[0-9]{1,3}(\.[0-9]{1,3}){3}([^0-9.]|$)')


def scan_sample(root: Path, opts) -> Outcome:
    if not (root / SAMPLE).is_file():
        return Outcome(couldnt=f"{SAMPLE} is missing")
    f = grep(root, [SAMPLE], [("numeric-address", SAMPLE_NUMERIC)], skip_comments=False)
    t = root / "backend/internal/sampleplace/sample_test.go"
    text = t.read_text() if t.is_file() else ""
    for fn in ["TestSample_AddressesAreMadeUpOrWellKnown", "TestSample_NoPrivateTextAnywhere"]:
        body = go_func_body(text, fn)
        if body is None:
            f.append(Finding("backend/internal/sampleplace/sample_test.go", 0, "address-test-missing", fn))
        elif not re.search(r"\bt\.(Error|Errorf|Fatal|Fatalf)\(", body) or re.search(r"^\s*(return|t\.Skip\w*\()", body.split("\n", 2)[1] if body.count("\n") > 1 else ""):
            f.append(Finding("backend/internal/sampleplace/sample_test.go", 0, "address-test-asserts-nothing",
                             f"{fn} has no t.Error/t.Fatal, or returns or skips first"))
    return Outcome(f, "sample.json and its two address tests (each must assert)")


def go_func_body(text: str, name: str) -> str | None:
    """The source of `func name(...) {...}`, by brace count (gofmt'd code), or None."""
    m = re.search(r"^func " + re.escape(name) + r"\(.*\{\s*$", text, re.M)
    if not m:
        return None
    depth, i = 0, m.end() - 1
    for j in range(i, len(text)):
        if text[j] == "{":
            depth += 1
        elif text[j] == "}":
            depth -= 1
            if depth == 0:
                return text[i:j + 1]
    return None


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
TAGS = re.compile(r"-tags\b|GOFLAGS\s*[:=]")


def join_continued(text: str) -> str:
    """text with each command that goes on over several lines (a \\ at the line's end) on its first line, and as many empty
    lines after it, so every line keeps its number."""
    out, held, taken = [], "", 0
    for line in text.split("\n"):
        if line.endswith("\\"):
            held, taken = held + line[:-1] + " ", taken + 1
            continue
        out += [held + line] + [""] * taken
        held, taken = "", 0
    return "\n".join(out + ([held] if taken else []))


def scan_no_dev_code(root: Path, opts) -> Outcome:
    f, seen = [], 0
    for rel in repo_files(root):
        if NOT_A_BUILD.search(rel):
            continue
        try:
            text = (root / rel).read_text(encoding="utf-8")
        except UnicodeDecodeError:
            continue                    # a binary file: it runs nothing
        except OSError as ex:
            return Outcome(couldnt=f"{rel} can't be read, so its builds can't be checked: {ex}")
        if not GO_BUILD.search(text):
            continue
        # Join continued lines, drop comments.
        joined = join_continued(text)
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
                if COMMENT_LINE.match(l):
                    continue
                if re.search(r"\bGOFLAGS\b", l):
                    f.append(Finding(rel, n, "shipped-build-sets-goflags", l.strip()[:140]))
                elif re.search(r"\b[A-Za-z_]\w*=[\"']?[^\n]*-tags\b", l) and not GO_BUILD.search(l):
                    f.append(Finding(rel, n, "shipped-build-tags-in-a-variable", l.strip()[:140]))
            for n, l in cmds:
                # A variable spliced into a shipped `go build` as its own argument could carry tags:
                # only values inside quotes (-ldflags "…", -o "…") and KEY=$v prefixes are read as safe.
                after = GO_BUILD.split(l, 1)[1]
                after = re.sub(r"\"[^\"]*\"|'[^']*'", "", after)
                after = re.sub(r"-(o|ldflags)(=|\s+)\S+", "", after)
                after = re.sub(r"\$\{\{[^}]*\}\}", "", after)          # a GitHub expression (matrix values)
                if re.search(r"\$\{?[A-Za-z_]", after):
                    f.append(Finding(rel, n, "variable-on-a-shipped-build", l.strip()[:140]))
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
    docs = user_docs(root, include_changelog=True) + [p for p in ["CONTRIBUTING.md", "ROADMAP.md"]
                                                      if (root / p).is_file()]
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


import counts_in_digits  # noqa: E402  (scripts/lib, beside this file: the counts-in-digits guard, Ruling R30)


def scan_counts_in_digits(root: Path, opts) -> Outcome:
    code, docs = counts_in_digits.in_scope(repo_files(root))
    f = []
    for rel in code + docs:
        for n, cat, text in counts_in_digits.scan_file(rel, (root / rel).read_text(encoding="utf-8", errors="replace")):
            f.append(Finding(rel, n, cat, text))
    if not opts.canary and (len(code) < 100 or len(docs) < 7):
        return Outcome(couldnt=f"read only {len(code)} source files and {len(docs)} guides and site pages: HOPS's words "
                               "aren't all there")
    return Outcome(f, f"{len(code)} source files (frontend/src, backend/internal, helper), {len(docs)} guides and site "
                      f"pages (CHANGELOG's unreleased entry only; the site's visible text); "
                      f"{len(counts_in_digits.ALLOW)} allowed lines, each with its reason")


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
# Process guards (W5, W8, W12, W13, W19, and RULES-FOR-AGENTS §6's commit messages)
# ---------------------------------------------------------------------------------------------

# The .gitignore lines the local test data needs: with no slash at the end, so a link to the folder is ignored too.
IGNORED_TEST_DATA = "".join(f"/{d}\n" for d in LOCAL_TEST_DATA)


def scan_local_test_data(root: Path, opts) -> Outcome:
    """The maintainers' tree holds both folders, each with at least what it had when it left the repository. A
    folder that is missing here is a FAILURE (the tests that read it would be skipped unseen); with --public this
    guard is NOT RUN and the tests skip, said in their own output."""
    f, counted = [], []
    for rel, (what, pattern, at_least) in LOCAL_TEST_DATA.items():
        folder = root / rel
        if not folder.is_dir():
            f.append(Finding(rel, 0, "local-test-data-missing",
                             f"{what} aren't in this tree, so the tests that read them would be skipped"))
            continue
        try:
            n = sum(1 for p in folder.glob(pattern) if p.is_file())
        except OSError as e:
            return Outcome(couldnt=f"{rel} couldn't be read: {e}")
        counted.append(f"{n} in {rel}")
        if n < at_least:
            f.append(Finding(rel, 0, "local-test-data-short", f"{what}: {n} here, at least {at_least} expected"))
    return Outcome(f, "; ".join(counted) or "neither folder")


def scan_local_only(root: Path, opts) -> Outcome:
    files = repo_files(root) if is_git(root) else []
    if not opts.canary and not is_git(root):
        return Outcome(couldnt="not a git checkout")
    tracked = []
    if is_git(root):
        r = subprocess.run(["git", "-C", str(root), "ls-files", "--", *LOCAL_ONLY],
                           capture_output=True, text=True, env=git_env(root))
        if r.returncode != 0:
            return Outcome(couldnt=f"git ls-files failed: {r.stderr.strip()}")
        tracked = [p for p in r.stdout.split("\n") if p]
        r = subprocess.run(["git", "-C", str(root), "diff", "--cached", "--name-only", "--diff-filter=d", "--",
                            *LOCAL_ONLY], capture_output=True, text=True, env=git_env(root))
        if r.returncode != 0:
            return Outcome(couldnt=f"git diff --cached failed: {r.stderr.strip()}")
        tracked += [p for p in r.stdout.split("\n") if p and p not in tracked]
    f = [Finding(p, 0, "local-file-tracked",
                 "design/, .superpowers/, the rulebook (TENETS.md, RULES-FOR-AGENTS.md) and the local test data "
                 "never go in the repo")
         for p in tracked]
    gi = (root / ".gitignore").read_text() if (root / ".gitignore").is_file() else ""
    for need in ["/design/", "/.superpowers/", *("/" + p for p in RULEBOOK), *("/" + d for d in LOCAL_TEST_DATA)]:
        if need not in gi.split("\n"):
            f.append(Finding(".gitignore", 0, "local-dir-not-ignored", f"{need} is not in .gitignore"))
    return Outcome(f, f"{len(files)} tracked files, .gitignore")



# Where a binary file (a picture, a font, a packed icon set, a recorded test body) belongs: the folders that held
# every tracked binary when the guard was added (`git ls-files --eol`, i/-text; owner, 2026-12-01). Anything else
# not text (a built program above all, which also carries the build machine's paths) is refused.
BINARY_FOLDERS = (
    "backend/internal/assets/",            # dashboard icons, preset backgrounds
    "backend/internal/iconsets/sets/",     # the packed icon sets
    "backend/internal/iconnames/",         # the packed icon names
    "backend/internal/icodecode/testdata/",
    "backend/internal/discovery/testdata/",
    "backend/internal/converters/testdata/",
    "docs/screenshots/",
    "frontend/static/",
    "helper/cmd/hops-helper/winres/",
    "scripts/presets/",                    # the presets' original photos
)


def is_binary_file(path: Path) -> bool:
    """git's own test: a NUL byte in the first 8000 bytes."""
    with open(path, "rb") as fh:
        return b"\0" in fh.read(8000)


# A built program, by its first bytes: refused anywhere, the allowed folders included (owner, 2026-12-02: "Yes,
# close both gaps"). ELF (Linux), PE/MZ (Windows), Mach-O 32/64-bit either byte order, and a universal (fat) Mach-O.
PROGRAM_MAGIC = ((b"\x7fELF", "a Linux program (ELF)"), (b"MZ", "a Windows program (PE)"),
                 (b"\xfe\xed\xfa\xce", "a macOS program (Mach-O)"), (b"\xfe\xed\xfa\xcf", "a macOS program (Mach-O)"),
                 (b"\xce\xfa\xed\xfe", "a macOS program (Mach-O)"), (b"\xcf\xfa\xed\xfe", "a macOS program (Mach-O)"),
                 (b"\xca\xfe\xba\xbe", "a macOS program (universal Mach-O)"))


def program_kind(head: bytes) -> str:
    """What built program `head` (a file's first bytes, a binary file's) starts like; "" when none."""
    return next((what for magic, what in PROGRAM_MAGIC if head.startswith(magic)), "")


BINARY_OUTSIDE = ("a non-text file (a built program?) outside the folders for pictures, fonts and other shipped files: "
                  "add it to .gitignore, or it doesn't belong in the repo")


def program_text(what: str) -> str:
    return f"{what}: a built program never goes in the repo, in any folder; add it to .gitignore and take it out"


def history_binary_findings(entries) -> list:
    """The pushed range's binary files, as (commit, path, first bytes) for each commit that adds or changes one: one
    outside BINARY_FOLDERS, or a built program anywhere, is refused, naming the commit and the file. A file added and
    deleted again inside the range is still refused: its blob is pushed with the commit that added it."""
    f = []
    for commit, path, head in entries:
        what = program_kind(head)
        if what:
            f.append(Finding(f"commit {commit[:10]}", 0, "program-in-history", f"{path}: {program_text(what)}"))
        elif not path.startswith(BINARY_FOLDERS):
            f.append(Finding(f"commit {commit[:10]}", 0, "binary-in-history", f"{path}: {BINARY_OUTSIDE}"))
    return f


def history_binaries(rng: str, repo: Path = REPO):
    """(commit, path, first bytes) for each binary file a commit in rng adds or changes (git's numstat "-\t-"). -z: a name
    comes as it is; without it, git writes one with an accent as codes that name no file."""
    r = subprocess.run(["git", "-C", str(repo), "log", "--no-renames", "--diff-filter=d", "--numstat", "-z",
                        "--format=commit %H", *rng.split()],
                       capture_output=True, text=True, errors="surrogateescape", env=git_env(repo))
    if r.returncode != 0:
        raise RuntimeError(f"git log --numstat {rng} failed: {r.stderr.strip()}")
    out, commit = [], ""
    for item in r.stdout.split("\0"):
        item = item.lstrip("\n")
        if item.startswith("commit "):
            commit = item.split()[1]
            continue
        parts = item.split("\t", 2)
        if len(parts) != 3 or parts[0] != "-" or parts[1] != "-":
            continue
        blob = subprocess.run(["git", "-C", str(repo), "cat-file", "-p", f"{commit}:{parts[2]}"], capture_output=True,
                              env=git_env(repo))
        if blob.returncode != 0:                      # never "it was deleted": --diff-filter=d leaves those out
            raise RuntimeError(f"{parts[2]} in commit {commit[:10]} couldn't be read, so whether it is a built program "
                               f"can't be told")
        out.append((commit, parts[2], blob.stdout[:8]))
    return out


def scan_no_binaries(root: Path, opts) -> Outcome:
    try:
        files = repo_files(root)
    except RuntimeError as ex:
        return Outcome(couldnt=str(ex))
    f, binaries = [], 0
    for rel in files:
        p = root / rel
        try:
            binary = is_binary_file(p)
        except OSError as ex:
            return Outcome(couldnt=f"couldn't read {rel}: {ex}")
        if not binary:
            continue
        binaries += 1
        with open(p, "rb") as fh:
            what = program_kind(fh.read(8))
        if what:
            f.append(Finding(rel, 0, "built-program", program_text(what)))
        elif not rel.replace(os.sep, "/").startswith(BINARY_FOLDERS):
            f.append(Finding(rel, 0, "binary-outside-asset-folders", BINARY_OUTSIDE))
    return Outcome(f, f"{len(files)} tracked and new files, {binaries} not text, {len(BINARY_FOLDERS)} allowed folders")

WEAKENED = [
    ("focused-test", re.compile(r"\b(it|test|describe)\.only\(|\bfit\(|\bfdescribe\(")),
    ("skipped-test", re.compile(r"\b(it|test|describe)\.(skip|fixme|todo|skipIf|runIf)\(|\bxit\(|\bt\.Skip(f|Now)?\(")),
    ("soft-assertion", re.compile(r"\bexpect\.soft\(")),
    ("forced-click", re.compile(r"\bforce:\s*true")),
    ("sleep", re.compile(r"\bwaitForTimeout\(|\btime\.Sleep\(|\bsetTimeout\([^,]*,\s*\d{3,}\)\s*\)?;?\s*$")),
]
WEAKENED_ALLOW = re.compile(r"weakened-test:\s*allow\s+\w")
# The consistency guards' own checks: a line that records a breach or asserts.
# dashboardLook.test.ts tests the editor's dashboard settings, not a rule: left out (owner, 2026-11-30).
GUARD_TEST = re.compile(r"^(?!frontend/src/lib/editor/dashboardLook\.test\.ts$)frontend/src/lib/(.*/)?\w*(Guard|Consistency|Vocabulary|Way|Retired|Look|Twin|Marks|settingsPages)"
                        r"\.test\.ts$")
# A guard's two kinds of check line, counted apart: one can't stand in for the other (a `.push` of a
# breach taken out and a trivial `expect(true)` put in still takes a check out).
CHECK_KINDS = {"expect": re.compile(r"\bexpect\("), "push": re.compile(r"\.push\(")}


def diff_text(root: Path, opts) -> tuple[str, str]:
    if opts.canary:
        return (root / "canary.diff").read_text(), "the canary diff"
    args = ["git", "-C", str(root), "diff", "--no-color", "-U0"] + (["--cached"] if opts.staged else ["HEAD"])
    r = subprocess.run(args, capture_output=True, text=True, errors="replace", env=git_env(root))
    if r.returncode != 0:
        raise RuntimeError(f"git diff failed: {r.stderr.strip()}")
    return r.stdout, ("the staged change" if opts.staged else "the change since the last commit")


def scan_weakened_tests(root: Path, opts) -> Outcome:
    try:
        text, what = diff_text(root, opts)
    except RuntimeError as ex:
        return Outcome(couldnt=str(ex))
    f, cur, n, added, tests = [], "", 0, 0, set()
    checks_net: dict = {}       # guard test file -> assertion lines added minus removed
    allowed_files: set = set()
    for line in text.split("\n"):
        if line.startswith("+++ "):
            cur = line[6:] if line.startswith("+++ b/") else ""
            continue
        if line.startswith("--- "):
            continue
        if cur and GUARD_TEST.search(cur) and line[:1] in "+-":
            for kind, pat in CHECK_KINDS.items():
                if pat.search(line):
                    key = (cur, kind)
                    checks_net[key] = checks_net.get(key, 0) + (1 if line[0] == "+" else -1)
        if cur and line.startswith("+") and WEAKENED_ALLOW.search(line):
            allowed_files.add(cur)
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
            hit = next((cat for cat, pat in WEAKENED if pat.search(line)), None)
            if not hit and GUARD_TEST.search(cur):
                if re.match(r"^\+\s*return\s*;?\s*(//.*)?$", line):
                    hit = "guard-test-returns-early"
                elif re.search(r"\bexpect\(\s*(true|false|1|0|null|undefined|'[^']*'|\"[^\"]*\")\s*\)", line):
                    hit = "guard-test-asserts-a-literal"
            if hit:
                f.append(Finding(cur, n, hit, line[1:].strip()[:140]))
    for (path, kind), net in sorted(checks_net.items()):
        if net < 0 and path not in allowed_files:
            f.append(Finding(path, 0, "guard-check-removed",
                             f"{-net} `{kind}` check line(s) taken out of a guard test without as many put back"))
    return Outcome(f, f"{added} added test lines in {len(tests)} test files ({what})")


def scan_npm_only(root: Path, opts) -> Outcome:
    files = repo_files(root)
    bad = [p for p in files if os.path.basename(p) in ("pnpm-lock.yaml", "pnpm-workspace.yaml", "yarn.lock",
                                                         "bun.lockb", "bun.lock")]
    return Outcome([Finding(p, 0, "not-npm", "HOPS uses npm only") for p in bad], cover(files))


ATTRIBUTION = [("attribution-line", re.compile(r"🤖|:robot:|Generated (with|by) .{0,20}Claude", re.I))]


def scan_commit_msg_text(text: str, where: str, private: list | None = None) -> list[Finding]:
    """Attribution lines, and (given `private`: the nothing-private rules, home network + the local
    private-name patterns) private names. A private finding never echoes the line: it names the
    pattern's kind only."""
    out = []
    for n, line in enumerate(text.split("\n"), 1):
        if line.startswith("#"):
            continue                       # git's own help lines
        for cat, pat in ATTRIBUTION:
            if pat.search(line):
                out.append(Finding(where, n, cat, line.strip()[:120]))
        for cat, pat in private or []:
            if pat.search(line):
                out.append(Finding(where, n, cat, "(not shown: it is private)"))
                break
    return out


def scan_commit_message(root: Path, opts) -> Outcome:
    msg = opts.commit_msg or (str(root / "COMMIT_MSG") if opts.canary else "")
    if not msg:
        return Outcome([], "no commit message given (only checked by the commit-msg hook and --history)")
    # The same rules as nothing-private and --history (private_patterns, HOME_NET): a private name is
    # refused when the commit is made, not first at push.
    if opts.public and not opts.canary:
        pats, err = [], ""
        print("    ! the private-name patterns are NOT RUN: --public (no local list in this clone). This is not a pass.")
    else:
        pats, err = private_patterns(opts)
    if err:
        return Outcome(couldnt=err)
    try:
        text = Path(msg).read_text()
    except OSError as ex:
        return Outcome(couldnt=f"the commit message can't be read: {ex}")
    return Outcome(scan_commit_msg_text(text, "commit message", [("home-network-address", HOME_NET)] + pats),
                   f"the commit message (attribution, the home network, {len(pats)} private-name patterns)")


ENFORCED = re.compile(r"\b([Ee]nforced|[Gg]uarded) by\b")
# Where the text that names the guards ends: an empty line, or the next point, heading, table row or rule.
ENFORCED_END = re.compile(r"^\s*$|^\s*([-*+]|\d+\.)\s|^\s*(#|\||---)")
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


def enforced_names(lines: list[str]) -> list[tuple[int, str]]:
    """(line, name) for each name in backticks from an "Enforced by" or "Guarded by" to the end of its paragraph or point,
    the lines it goes on over included. (A command's option, such as `--public`, is no guard's name.)"""
    out, inside = [], False
    for n, line in enumerate(lines, 1):
        if ENFORCED_END.match(line):
            inside = False
        text = line
        if not inside:
            m = ENFORCED.search(line)
            if not m:
                continue
            inside, text = True, line[m.end():]
        out += [(n, tok) for tok in TICKED.findall(text) if not tok.startswith("-")]
    return out


def scan_rulebook_guards(root: Path, opts) -> Outcome:
    docs = [p for p in RULEBOOK if (root / p).is_file()]
    if not opts.canary and len(docs) < 2:
        gone = ", ".join(p for p in RULEBOOK if p not in docs)
        return Outcome(couldnt=f"{gone} can't be read at the top of this tree. The rulebook is kept out of the "
                               f"repository: put the maintainers' copy (or a link to it) there")
    names = known_guard_names(root) if not opts.canary else {g.name for g in GUARDS} | {"plainWordsGuard"}
    go_tests = None
    f, named = [], 0
    for rel in docs:
        for n, tok in enforced_names(read(root, rel)):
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
                 "wordingThemeGuard", "settings/settingsPages", "components/shared/detailsLook",
                 "components/shared/listConsistency"]
Z = "src/lib/zzcanary/"
# (guard, the test that must fail, how to plant the breach). A plant writes a new file, appends to
# an existing one, or replaces text in one, inside a throwaway copy of frontend/src.
VITEST_CANARIES = [
    ("buttonVocabulary", 'busy and loading words end with', ("write", Z + "C1.svelte", "<p>Saving...</p>\n")),
    ("clipboardGuard", "navigator.clipboard appears only", ("write", Z + "c2.ts", "export const c = () => navigator.clipboard.writeText('x');\n")),
    ("dateTimeGuard", "formatted by the browser's locale", ("write", Z + "c3.ts", "export const s = new Date().toLocaleDateString();\n")),
    ("dateTimeGuard", "a Date's own text", ("write", Z + "c20.ts", "export const s = new Date(0).toString();\n")),
    ("dateTimeGuard", "no Date variable's own text", ("write", Z + "c21.ts", "export const f = (d: Date) => `at ${d}`;\n")),
    ("dateTimeGuard", "no Date variable's own text", ("write", Z + "c22.ts", "export const g = () => { const at = new Date(); return at.toString(); };\n")),
    ("dialogConsistency", "builds its own dialog", ("write", Z + "C4.svelte", '<div role="dialog">x</div>\n')),
    ("errorLookGuard", "never \"Failed to\"", ("write", Z + "c5.ts", "export const m = 'Failed to load the list';\n")),
    ("formControlConsistency", "no toggle switch", ("write", Z + "C6.svelte", '<div role="switch" aria-checked="true"></div>\n')),
    ("gridUnitsGuard", "half-step", ("write", Z + "c7.ts", "export const t = 'two half-steps down';\n")),
    # Widened 2026-12-07 (owner: "yes" to catching grid sizes in reader messages): one plant for each new pattern, in
    # the browser's source and in a Go message (the guard reads .go files under src/ too, where only a canary plants one).
    ("gridUnitsGuard", "in what the browser shows", ("write", Z + "c23.ts", "export const m = (p: { w: number; h: number }) => `It is now ${p.w}×${p.h} on the tab.`;\n")),
    ("gridUnitsGuard", "in what the browser shows", ("write", Z + "C24.svelte", "<p>It takes 4 x 3 on the tab.</p>\n")),
    ("gridUnitsGuard", "in what the browser shows", ("write", Z + "c25.ts", "export const m = 'want a whole number of grid cells';\n")),
    ("gridUnitsGuard", "in what the browser shows", ("write", Z + "c26.ts", "export const m = 'its span is too big for the tab';\n")),
    ("gridUnitsGuard", "in what the browser shows", ("write", Z + "c27.ts", "export const m = (cols: number) => `They don't fit across ${cols} columns here.`;\n")),
    ("gridUnitsGuard", "in what the browser shows", ("write", Z + "c28.ts", "export const m = 'the folder is 3 rows tall';\n")),
    ("gridUnitsGuard", "in the server's messages", ("write", Z + "c29.go", 'package zz\n\nfunc m() string { return fmt.Sprintf("the folder is too small (%v×%v; it needs at least %d×%d)", 1, 2, 3, 4) }\n')),
    # Narrowed 2026-12-07 (review 3.6c list r17, R17-4): a real grid size written as cols × rows outside the four folder
    # readouts, and a size in a message on a line whose code names an icon, are caught.
    ("gridUnitsGuard", "in what the browser shows", ("write", Z + "c30.ts", "export const m = (g: { cols: number; rows: number }) => `It is now ${g.cols}×${g.rows} on the tab.`;\n")),
    ("gridUnitsGuard", "in what the browser shows", ("write", Z + "c31.ts", "export const m = (icon: string, p: { w: number; h: number }) => [icon, `It is now ${p.w}×${p.h} on the tab.`];\n")),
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
    ("components/shared/detailsLook", "keeps no copy of the look", ("write", Z + "C32.svelte", '<details class="list"><summary>x</summary></details>\n<style>\n  .list { font-size: 1rem; }\n</style>\n')),
    ("components/shared/detailsLook", "no failure screen has a Details fold", ("write", Z + "C33.svelte", "<details><summary>Details</summary>x</details>\n")),
    ("components/shared/listConsistency", "never a spinner block", ("write", Z + "C34.svelte", '<div class="loading-state">x</div>\n')),
    # Every test in a guard file must assert (guardCoverage registers expect.hasAssertions): a test
    # emptied of its checks fails instead of passing.
    ("newTabGuard", "zz asserts nothing", ("append", "src/lib/newTabGuard.test.ts", "\nit('zz asserts nothing', () => {});\n")),
]

# A guard file may not switch any of its tests off, and must import the shared helper that makes every
# test in it assert something (M3).
GUARD_SWITCHED_OFF = re.compile(r"\b(it|test|describe|bench)(\.\w+)*\.(skip|only|todo|skipIf|runIf|fails)\b|"
                                r"\b(it|test|describe)(\.\w+)*\[\s*['\"`](skip|only|todo|skipIf|runIf|fails)['\"`]\s*\]|"
                                r"\.each\(\s*\[\s*\]\s*\)|\b(xit|xtest|xdescribe|fit|fdescribe)\(")
GUARD_HELPER_IMPORT = re.compile(r"^import\s+\{[^}]*\bguardCoverage\b[^}]*\}\s+from\s+['\"](\.\./)+test-support/guardCoverage['\"];?\s*$", re.M)
DECLARED_TEST = re.compile(r"^\s*(it|test)(\.\w+)*\s*\(", re.M)


def guard_file_problems(rel: str, text: str) -> list[Finding]:
    out = []
    if not GUARD_HELPER_IMPORT.search(text):
        out.append(Finding(rel, 0, "guard-without-assertion-check",
                           "doesn't import test-support/guardCoverage, so a test that asserts nothing would pass"))
    for n, line in enumerate(text.split("\n"), 1):
        if GUARD_SWITCHED_OFF.search(line) and not COMMENT_LINE.match(line):
            out.append(Finding(rel, n, "guard-test-switched-off", line.strip()[:120]))
    return out


def ran_vs_declared(rel: str, text: str, statuses: dict) -> list[Finding]:
    declared = len(DECLARED_TEST.findall(text))
    ran = statuses.get("passed", 0) + statuses.get("failed", 0)
    off = sum(v for k, v in statuses.items() if k not in ("passed", "failed"))
    out = []
    if off:
        out.append(Finding(rel, 0, "guard-test-not-run", f"{off} test(s) reported {sorted(k for k in statuses if k not in ('passed', 'failed'))}"))
    if ran < declared:
        out.append(Finding(rel, 0, "guard-test-not-run", f"{ran} test(s) ran, but the file writes {declared}"))
    return out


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


def vitest_statuses(out_json: Path) -> dict:
    """{test file name: {status: count}}, counted from every result (titles may repeat)."""
    data = json.loads(out_json.read_text())
    out: dict = {}
    for tf in data.get("testResults", []):
        c = out.setdefault(tf.get("name", ""), {})
        for a in tf.get("assertionResults", []):
            st = a.get("status") or "unknown"
            c[st] = c.get(st, 0) + 1
    return out


def ran_problems(fe: Path, statuses: dict, prefix: str) -> list[Finding]:
    out = []
    for g in VITEST_GUARDS:
        rel = f"src/lib/{g}.test.ts"
        st = next((v for k, v in statuses.items() if k.endswith("/" + rel)), {})
        out += ran_vs_declared(prefix + rel, (fe / rel).read_text(), st)
    return out


# Tests switched off without any guard-file pattern noticing must still be caught by the
# ran-against-declared count (R1): planted together with the canaries above.
VITEST_RAN_CANARY = ("buttonVocabulary", ("replace", "src/lib/buttonVocabulary.test.ts",
                                          r"\bit\('sees a label on its own line", "it.concurrent.skip('sees a label on its own line"))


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


def _exit(signum, _frame) -> None:
    raise SystemExit(128 + signum)


def exit_on_signal() -> None:
    """A run stopped by SIGTERM or SIGHUP (a hook, a timeout, a closed terminal) exits through Python's own clean-up,
    as Ctrl-C (SIGINT) already does: every temp folder a `with` made is removed, and a running tool is stopped first
    (subprocess.run kills its child on the way out). Only SIGKILL can't be caught."""
    for sig in (signal.SIGTERM, signal.SIGHUP):
        signal.signal(sig, _exit)


def stopped_run_leftovers() -> str:
    """Canary for the guards' own clean-up (fix round 2026-12-09): a guard run stopped the way a hook or a timeout
    stops it (SIGTERM or SIGHUP) must still remove its temp folder. A child Python sets the run's signal handling
    (exit_on_signal), makes a temp folder named as the canary run's, says where, and waits; it is sent the signal and
    waited for; the folder must be gone. '' when it is, else what was left."""
    code = ("import sys, tempfile\n"
            f"sys.path.insert(0, {str(Path(__file__).resolve().parent)!r})\n"
            "import tenet_guards\n"
            "tenet_guards.exit_on_signal()\n"
            "with tempfile.TemporaryDirectory(prefix='hops-guard-canary-') as d:\n"
            "    open(d + '/left', 'w').close()\n"
            "    print(d, flush=True)\n"
            "    sys.stdin.read()\n")
    left = []
    for sig in (signal.SIGTERM, signal.SIGHUP):
        p = subprocess.Popen([sys.executable, "-c", code], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
        d = p.stdout.readline().strip()
        p.send_signal(sig)
        p.wait(timeout=30)
        p.stdin.close()
        p.stdout.close()
        if not d:
            left.append(f"{sig.name}: the canary run made no temp folder")
        elif os.path.exists(d):
            shutil.rmtree(d, ignore_errors=True)
            left.append(f"{sig.name}: {d}")
    return "; ".join(left)


def scan_vitest_guards(root: Path, opts) -> Outcome:
    fe = REPO / "frontend"
    if not (fe / "node_modules" / ".bin" / "vitest").exists():
        return Outcome(couldnt="frontend/node_modules has no vitest (run `npm ci` in frontend/)")
    files = [f"src/lib/{g}.test.ts" for g in VITEST_GUARDS]
    missing = [f for f in files if not (fe / f).is_file()]
    if missing:
        return Outcome([Finding("frontend/" + m, 0, "guard-missing", "a consistency guard was deleted") for m in missing])
    imp = "import { guardCoverage } from '../../test-support/guardCoverage';\n"
    must_flag = [imp + "it.only('a', () => {});", "it('a', () => { expect(1).toBe(1); });",
                 imp + "it.concurrent.skip('a', () => {});", imp + "it['skip']('a', () => {});",
                 imp + "it.each([])('a %s', () => {});", imp + "test.skipIf(ci)('a', () => {});",
                 "// test-support/guardCoverage\nit('a', () => { expect(1).toBe(1); });"]
    if not all(guard_file_problems("canary", t) for t in must_flag) or \
            guard_file_problems("canary", imp + "it('a', () => { expect(1).toBe(1); });"):
        return Outcome(couldnt="GUARD BROKEN: the guard-file check missed one of its canaries")
    # The tests that RAN, against the tests each file declares: a test switched off in any way (or a
    # file where fewer ran than are written) fails, however the switch was spelled.
    if not ran_vs_declared("c", imp + "it('a', () => {});\nit('b', () => {});", {"passed": 1}) or \
            not ran_vs_declared("c", imp + "it('a', () => {});", {"passed": 1, "skipped": 1}) or \
            ran_vs_declared("c", imp + "it('a', () => {});", {"passed": 1}):
        return Outcome(couldnt="GUARD BROKEN: the ran-against-declared check missed its canary")
    meta = [p for g, rel in ((g, f"src/lib/{g}.test.ts") for g in VITEST_GUARDS)
            for p in guard_file_problems("frontend/" + rel, (fe / rel).read_text())]
    covered = {c[0] for c in VITEST_CANARIES}
    no_canary = [g for g in VITEST_GUARDS if g not in covered]
    if no_canary:
        return Outcome(couldnt=f"guards with no canary (G1): {', '.join(no_canary)}")
    left = stopped_run_leftovers()
    if left:
        return Outcome(couldnt="GUARD BROKEN: a guard run that is stopped leaves its temp folder behind (" + left + ")")
    with tempfile.TemporaryDirectory(prefix="hops-guard-canary-") as td:
        td = Path(td)
        # G1 first: a throwaway copy with every breach planted; each named test must now FAIL.
        cfe = planted_copy(td)
        try:
            for c in VITEST_CANARIES:
                apply_plant(cfe, c[2])
            apply_plant(cfe, VITEST_RAN_CANARY[1])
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
        ranp = ran_problems(cfe, vitest_statuses(td / "canary.json"), "")
        if not any(p.file.endswith(f"{VITEST_RAN_CANARY[0]}.test.ts") for p in ranp):
            broken.append(f"{VITEST_RAN_CANARY[0]}: a test switched off with it.concurrent.skip wasn't caught by the "
                          f"ran-against-declared count")
        if broken:
            return Outcome(couldnt="GUARD BROKEN (a canary failed):\n        " + "\n        ".join(broken))
        # Then the real tree.
        rc, out = vitest_run(fe, files, td / "real.json")
        if not (td / "real.json").is_file():
            return Outcome(couldnt="vitest didn't run:\n" + out[-800:])
        res = vitest_results(td / "real.json")
        meta += ran_problems(fe, vitest_statuses(td / "real.json"), "frontend/")
    cov = dict(re.findall(r"^\[guard\] ([\w/]+): (\d+) files scanned", out, re.M))
    nocov = [g for g in VITEST_GUARDS if g.split("/")[-1] not in cov]
    f = meta + [Finding("frontend/" + fn.split("/frontend/")[-1], 0, "guard-test-failed", t)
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


def family_expected(root: Path) -> list[str]:
    """The shared checks family-guards.toml enables, by name: the runner must report each one."""
    import tomllib
    try:
        cfg = tomllib.loads((root / "family-guards.toml").read_text())
    except (OSError, tomllib.TOMLDecodeError):
        return []
    return sorted(k for k, v in cfg.get("checks", {}).items() if v.get("enabled", True))


def judge_family(rc: int, out: str, expected: list[str]) -> Outcome:
    """The family runner's answer, read strictly (I1, R4; GUARDS G2, G3): a PASS only when it exited 0, its
    header says it ran every enabled check, and each enabled check's NAME appears exactly once, as a PASS
    over more than 0 files. A crash, any other exit code, a missing, extra or repeated name, or a check
    that read nothing is "couldn't check"."""
    lines = [l for l in out.splitlines() if l.strip()]
    rows = [re.match(r"^\s+([\w-]+): (PASS|FAIL)\b(.*)$", l) for l in lines]
    rows = [m for m in rows if m]
    names = [m.group(1) for m in rows]
    head = next((l for l in lines if re.match(r"^family-guards: \S+ — \d+ of \d+ shared check", l)), "")
    ran = int(re.search(r"— (\d+) of", head).group(1)) if head else -1
    if not expected:
        return Outcome(couldnt="family-guards.toml is missing, unreadable, or enables no shared check")
    problems = []
    if not head:
        problems.append("no 'N of M shared checks' line")
    elif ran != len(expected):
        problems.append(f"it ran {ran} checks, not the {len(expected)} enabled")
    for n in expected:
        if names.count(n) != 1:
            problems.append(f"'{n}' appears {names.count(n)} times")
    extra = sorted(set(names) - set(expected))
    if extra:
        problems.append(f"checks it wasn't asked for: {', '.join(extra)}")
    for m in rows:
        fm = re.search(r"(\d[\d,]*) files", m.group(3))
        if not fm or int(fm.group(1).replace(",", "")) == 0:
            problems.append(f"'{m.group(1)}' read no files")
    fails = [m for m in rows if m.group(2) == "FAIL"]
    if rc not in (0, 1) or (rc == 1) != bool(fails):
        problems.append(f"exit {rc} with {len(fails)} FAIL line(s)")
    if problems:
        return Outcome(couldnt=f"the family runner's answer isn't a whole check ({'; '.join(problems)}), so the "
                               f"shared rules weren't proven")
    if fails:
        return Outcome([Finding("family-guards.toml", 0, "shared-rule", m.group(0).strip()) for m in fails],
                       f"{len(expected)} shared checks ({len(fails)} failed; findings above)")
    return Outcome([], f"{len(expected)} of {len(expected)} shared checks passed, each by name (coverage above)")


_SIX = ["config-env", "config-env-go", "config-env-web", "no-silent-failures", "no-silent-failures-go",
        "no-silent-failures-web"]
FAMILY_CANARIES = [  # (rc, output, expected), each must NOT read as a pass
    (1, "Traceback (most recent call last):\n  File run.py\nKeyError: 'x'\n", _SIX),
    (3, "family-guards: hops — 6 of 6 shared check(s)\n", _SIX),
    (0, "", _SIX),
    (0, "family-guards: hops — 2 of 6 shared check(s)\n  config-env: PASS (1 canaries, 1 files, 1 lines)\n"
        "  no-silent-failures: PASS (1 canaries, 1 files, 1 lines)\n", _SIX),
    # The re-review's fake: six anonymous PASS lines over nothing under a "6 of 6" header.
    (0, "family-guards: hops — 6 of 6 shared check(s)\n" + "  a: PASS (1 canaries, 0 files, 0 lines)\n" * 6, _SIX),
    # The right names, but one read nothing.
    (0, "family-guards: hops — 6 of 6 shared check(s)\n" + "".join(
        f"  {n}: PASS (1 canaries, {0 if i == 0 else 9} files, 9 lines)\n" for i, n in enumerate(_SIX)), _SIX),
]
FAMILY_GOOD = (0, "family-guards: hops — 6 of 6 shared check(s)\n" + "".join(
    f"  {n}: PASS (21 canaries, 3 files, 9 lines)\n" for n in _SIX), _SIX)


def scan_family(root: Path, opts) -> Outcome:
    for rc, out, exp in FAMILY_CANARIES:
        o = judge_family(rc, out, exp)
        if not o.couldnt:
            return Outcome(couldnt=f"GUARD BROKEN: a fake runner (exit {rc}) read as a result")
    ok = judge_family(*FAMILY_GOOD)
    if ok.couldnt or ok.findings:
        return Outcome(couldnt="GUARD BROKEN: a whole, passing fake run didn't read as a pass")
    runner = family_runner()
    if runner is None:
        return Outcome(couldnt="the family's shared guard runner isn't next to this repo (../family-guards/run.py, "
                               "or `git config hops.familyGuards <path>`), so the shared rules weren't checked")
    r = subprocess.run([sys.executable, str(runner), str(REPO)], capture_output=True, text=True)
    for l in (r.stdout + r.stderr).splitlines():
        if l.strip():
            print("      " + l)
    o = judge_family(r.returncode, r.stdout, family_expected(REPO))
    o.notes.append(f"{len(FAMILY_CANARIES)} fake runners refused, 1 accepted")
    return o


# ---------------------------------------------------------------------------------------------
# The registry
# ---------------------------------------------------------------------------------------------

GO_FILE = "package x\n\n"
SAMPLE_TESTS_OK = ("func TestSample_AddressesAreMadeUpOrWellKnown(t *testing.T) {\n\tif bad {\n\t\tt.Errorf(\"x\")\n\t}\n}\n"
                   "func TestSample_NoPrivateTextAnywhere(t *testing.T) {\n\tif bad {\n\t\tt.Fatalf(\"x\")\n\t}\n}\n")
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
           ("Sentry.init", {"frontend/src/x.ts": "Sentry.init({ dsn });\n"}, None),
           ("Mixpanel.init", {"frontend/src/x.ts": "Mixpanel.init(TOKEN);\n"}, None),
           ("PostHog.init", {"frontend/src/x.ts": "PostHog.init(KEY);\n"}, None),
           ("amplitude.getInstance", {"frontend/src/x.ts": "amplitude.getInstance().logEvent('x');\n"}, None),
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
           ("an unlisted outside host", {"frontend/src/a.ts": "export const u = 'https://tracker.othersite.org/x';\n"}, None),
           ("a protocol-relative picture", {"frontend/src/A.svelte": '<img src="//picsum.photos/200" alt="" />\n'}, None),
           ("a protocol-relative CSS url()", {"frontend/src/a.css": ".x { background: url(//img.othersite.org/b.jpg); }\n"}, None),
           ("a project host holding a picture", {"frontend/src/a.ts": "const AV = 'https://github.com/x.png';\n"}, None),
           ("a project host outside a link", {"frontend/src/a.ts": "const s = 'https://simpleicons.org/icons/x';\n"}, None),
           ("a real tailnet host", {"frontend/src/A.svelte": '<img src="https://pics.foo.ts.net/a.png" alt="" />\n'}, None),
           ("a home address that isn't the example range", {"frontend/src/a.ts": "const u = 'https://192.168.7.20/x';\n"}, None)],
          [("a link to the project", {"frontend/src/A.svelte": '<a href="https://github.com/weaversgrainthorpe/HOPS/issues">x</a>\n'}, None),
           ("an example address", {"frontend/src/a.ts": "const hint = 'https://nas.example.lan:5001';\n"}, None),
           ("the SVG namespace", {"frontend/src/a.ts": "const x = '<svg xmlns=\"http://www.w3.org/2000/svg\">';\n"}, None),
           ("a page-address constant", {"frontend/src/a.ts": "export const HTTPS_GUIDE_URL = 'https://github.com/o/r/blob/main/DEPLOY.md#https';\n"}, None),
           ("a check of an answer's address", {"frontend/src/a.ts": "if (u.startsWith('https://github.com/o/r/')) ok();\n"}, None),
           ("the tailnet placeholder", {"frontend/src/a.ts": "const hint = 'https://nas.your-tailnet.ts.net';\n"}, None)],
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
          "frame-src only, for the outside page a tile opens in its own window (the user's chosen destination, not "
          "something HOPS draws)", scan_csp, [], [],
          "Remove the outside source from csp.go.", delegated=True),
    Guard("schema-shape", "Ruling R31 (working data lives in the database, normalised)",
          "every table of the database a real fresh start makes (store.FreshInstall in an empty data folder), and of "
          "each database a real upgrade (store.Upgrade) leaves from the data of HOPS 2.2.1, 3.0.1 and 3.1.0 (Go's own "
          "test, with its canaries), against the Go schema; and the store's Go files",
          "the tables a restore of an older backup leaves (it converts with the same code as the upgrade, but its own "
          "start, store.ConvertRestored, isn't run); old data other than the store's test installs of each release "
          "(one each, with the seeds, an admin and a dashboards document); whether a CHECK's "
          "list is the right one (the store's tests do that); a choice column named unlike a choice and built "
          "without a Go list (the name pattern and the Go lists are what it knows); a rule or key written in "
          "another but equivalent way reads as different (rebuild the table)",
          scan_schema_shape, [], [],
          "Every table STRICT; a moment (_at) INTEGER with no DEFAULT; every choice column with its CHECK; no "
          "'[]'/'{}' default; no SQL that reads the database's clock; a changed list rebuilt.",
          delegated=True),
    Guard("no-json-in-database", "Ruling R31 (no JSON in any column; owner, 2026-12-15)",
          "every non-test Go file of backend/ (a Go syntax-tree check, with its canaries): no value made by JSON "
          "(json.Marshal/MarshalIndent, what a json.Encoder wrote, a json.RawMessage) sent to the database; and the "
          "store's files that import encoding/json, against its named list with reasons",
          "a JSON value passed through a struct, a channel, a map or an interface to a function that reads it from "
          "there and writes it; a method called on another package's value; a method of HOPS's on a JSON value (only "
          "String, Bytes and Clone are followed); a JSON value in a function's second or later result when it comes from "
          "a function the check doesn't know; text built by hand to look like JSON; SQL run through an interface not "
          "called by one of the six database/sql names; the tests",
          scan_no_json_in_db, [], [],
          "Keep JSON out of the database: store a list as rows of its own table, and a value as its own columns "
          "(Ruling R31). A store file that needs encoding/json for a file that travels goes on the list in "
          "backend/internal/store/no_json_guard_test.go, with its reason, only with the owner's approval.",
          delegated=True),
    Guard("data-folder-files", "Ruling R31 (the data folder holds only its named files; owner, 2026-12-15)",
          "the data folder after each of HOPS's own steps, run by cmd/hops's Go test in a folder of its own (with its "
          "canaries): a new install's start, a save, a backup, an import, a restore staged and the start that applies "
          "it, and an upgrade's start from data HOPS 3.1.0 left",
          "steps it doesn't run (a factory reset, a backup uploaded or downloaded, Discovery, the status checks, a "
          "restore of an older backup, an upgrade from data with older picture folders); files the API alone writes "
          "(the reports, the restart mark), which it allows but doesn't make; a file made and removed within a step",
          scan_data_folder_files, [], [],
          "Each step leaves only the files Ruling R31 allows: hops.db (and SQLite's -wal and -shm), pictures/ named by "
          "fingerprint, backups/ as hops-backup-<time>Z_<why>.db.gz, reports/, .last-port, .last-listen, "
          ".restart-from-settings, and a restore's working files only while it waits. Find the code that made the file "
          "and stop it, or remove the file in the same step.",
          delegated=True),
    Guard("twins-generated", "Ruling R28",
          "frontend/src/lib/generated and frontend/src/test/generated against what backend/cmd/twinsgen makes "
          "from the Go lists (Go's own test, with its canaries)",
          "a list still typed out by hand somewhere else in the browser's code (reviews); whether the Go list "
          "itself is right (its own tests)",
          scan_twins_generated, [], [],
          "Change the Go list, then run `npm run twins` in frontend/ and commit the generated files with it.",
          delegated=True),
    Guard("shared-rule-twins", "Ruling R28 (its one exception: a rule both sides must run)",
          "`Twin of` comments in Go (backend/, helper/) and the browser's code (frontend/src, .ts and .svelte), "
          "not tests",
          "a twin with no `Twin of` comment; a browser twin comment that doesn't name the server's side "
          "(configdoc., backend/, a .go file, Go or the server); whether the cases cover the rule",
          scan_shared_rule_twins,
          [("a Go twin with no shared cases",
            {"backend/internal/x/x.go": GO_FILE + "// rule is the twin of the browser's rule (frontend/src/lib/x.ts).\nfunc rule() {}\n"}, None),
           ("a browser twin of configdoc with no shared cases",
            {"frontend/src/lib/x.ts": "/** Twin of configdoc.Rule. */\nexport function rule() {}\n"}, None),
           ("shared cases that don't exist",
            {"frontend/src/lib/x.ts": "// Twin of configdoc.Rule; shared cases: backend/internal/x/testdata/none.json.\nexport function rule() {}\n"}, None),
           ("shared cases only Go runs",
            {"backend/internal/x/x.go": GO_FILE + "// rule: twin of the browser's rule; shared cases: backend/internal/x/testdata/c.json.\nfunc rule() {}\n",
             "backend/internal/x/testdata/c.json": "{}\n",
             "backend/internal/x/x_test.go": GO_FILE + 'var f = "testdata/c.json"\n'}, None),
           ("shared cases the browser's test names only in a comment",
            {"backend/internal/x/x.go": GO_FILE + "// rule: twin of the browser's rule; shared cases: backend/internal/x/testdata/c.json.\nfunc rule() {}\n",
             "backend/internal/x/testdata/c.json": "{}\n",
             "backend/internal/x/x_test.go": GO_FILE + 'var f = "testdata/c.json"\n',
             "frontend/src/lib/x.test.ts": "// the cases: '../../../backend/internal/x/testdata/c.json'\n/* also\n * import c from '../../../backend/internal/x/testdata/c.json';\n */\nexport {};\n"}, None),
           ("a case file of the same name in another folder",
            {"backend/internal/x/x.go": GO_FILE + "// rule: twin of the browser's rule; shared cases: backend/internal/x/testdata/c.json.\nfunc rule() {}\n",
             "backend/internal/x/testdata/c.json": "{}\n",
             "backend/internal/x/x_test.go": GO_FILE + 'var f = "testdata/c.json"\n',
             "frontend/src/lib/x.test.ts": "import c from '../../../backend/internal/y/testdata/c.json';\n"}, None)],
          [("both sides run the shared cases",
            {"backend/internal/x/x.go": GO_FILE + "// rule: twin of the browser's rule; shared cases: backend/internal/x/testdata/c.json.\nfunc rule() {}\n",
             "frontend/src/lib/x.ts": "/**\n * The rule. Twin of the server's rule (backend/internal/x/x.go);\n * shared cases: backend/internal/x/testdata/c.json.\n */\nexport function rule() {}\n",
             "backend/internal/x/testdata/c.json": "{}\n",
             "backend/internal/x/x_test.go": GO_FILE + 'var f = "testdata/c.json"\n',
             "frontend/src/lib/x.test.ts": "import c from '../../../backend/internal/x/testdata/c.json';\n"}, None),
           ("a browser twin of CSS", {"frontend/src/lib/y.ts": "/** Twin of app.css --tick-room. */\nexport const R = 8;\n"}, None)],
          "Give the rule one shared file of cases that both the Go and the browser's tests run, and name it in "
          "each copy's `Twin of` comment as `shared cases: <path>.json` (Ruling R28). A list is never a twin: "
          "generate it (npm run twins)."),
    Guard("one-time-zone", "tenet 13", "SQL clock words in every Go file of backend/ and helper/ (the helpers and the tests "
          "included, the guard tests' canaries aside); Go's own time rules in Go in backend/ and helper/ (but the one helper, "
          "internal/hopstime, and the helper program's internal/utcstamp, and the tests); the one date module",
          "a SQL clock word built from parts at run time, or kept outside Go (a .sql file); "
          "frontend formatting outside dateTime.ts (dateTimeGuard refuses it); times built from parts in SQL; "
          "a Go time's own text (.String(), %v/%s) when the time comes through a name the file doesn't declare as "
          "a time.Time (a function's result, a map value, an interface); a browser Date's own text (d.toString(), `${d}`) "
          "when the file doesn't declare that name as a Date (dateTimeGuard sees only declared names); a layout built at run time, not written "
          "as a string; slog/log attributes holding a time (printed by the handler, in UTC since Go's clock is UTC)",
          scan_one_time_zone,
          [("SQLite now", {"backend/x.go": GO_FILE + "const q = `UPDATE t SET at = datetime('now')`\n"}, None),
           ("a column default", {"backend/x.go": GO_FILE + "const q = `at DATETIME DEFAULT CURRENT_TIMESTAMP`\n"}, None),
           ("the server's zone", {"helper/x.go": GO_FILE + 'var s = t.Local().Format("15:04")\n'}, None),
           ("the browser's zone", {DATE_MODULE: "export const h = (d: Date) => d.getHours();\n"}, None),
           ("a SQL now outside the helper", {"backend/x.go": GO_FILE + "const q = `UPDATE t SET at = strftime('%s', 'now')`\n"}, None),
           ("the server's zone outside the helper", {"backend/x.go": GO_FILE + "func init() { time.Local = time.UTC }\n"}, None),
           ("the browser's locale", {DATE_MODULE: "export const s = (d: Date) => d.toLocaleTimeString();\n"}, None),
           ("a local-time Date", {DATE_MODULE: "export const d = (y: number) => new Date(y, 0, 1);\n"}, None),
           ("a time in words outside the helper", {"backend/x.go": GO_FILE + 'var s = t.Format("15:04")\n'}, None),
           ("RFC 3339 outside the helper", {"helper/x.go": GO_FILE + "var s = t.UTC().Format(time.RFC3339)\n"}, None),
           ("SQLite's CURRENT_DATE", {"backend/x.go": GO_FILE + "const q = `SELECT CURRENT_DATE`\n"}, None),
           ("SQLite's 'localtime'", {"backend/x.go": GO_FILE + "const q = `SELECT datetime(at, 'localtime') FROM t`\n"}, None),
           ("a Date's own text", {DATE_MODULE: "export const s = (d: Date) => d.toString();\n"}, None),
           ("AppendFormat's layout (its 2nd argument)", {"backend/x.go": GO_FILE + 'var b = t.AppendFormat(nil, "Mon 15:04")\n'}, None),
           ("AppendFormat with time's own layout", {"backend/x.go": GO_FILE + "var b = t.AppendFormat(buf[:0], time.RFC3339)\n"}, None),
           ("a layout kept in a constant", {"backend/x.go": GO_FILE + 'const layout = "15:04"\nvar s = t.Format(layout)\n'}, None),
           ("time.Parse outside the one reader", {"backend/x.go": GO_FILE + "var t, _ = time.Parse(time.RFC3339, s)\n"}, None),
           ("a time's own text", {"backend/x.go": GO_FILE + "func f(at time.Time) string { return at.String() }\n"}, None),
           ("a field's own text", {"helper/x.go": GO_FILE + "type R struct{ StartedAt time.Time }\nfunc f(r R) string { return r.StartedAt.String() }\n"}, None),
           ("a time in %v", {"backend/x.go": GO_FILE + 'func f() string { now := time.Now(); return fmt.Sprintf("at %v", now) }\n'}, None),
           ("time.Now() in %s", {"backend/x.go": GO_FILE + 'var s = fmt.Sprintf("at %s", time.Now())\n'}, None),
           ("time.Now().String()", {"backend/x.go": GO_FILE + "var s = time.Now().UTC().String()\n"}, None),
           ("a SQL clock word in the one helper", {"backend/internal/hopstime/x.go": GO_FILE +
                                                   "const SQLNow = \"strftime('%Y-%m-%dT%H:%M:%SZ','now')\"\n"}, None),
           ("CURRENT_TIMESTAMP in the helper program's stamp", {"helper/internal/utcstamp/x.go": GO_FILE +
                                                                "const q = `SELECT CURRENT_TIMESTAMP`\n"}, None),
           ("a SQL clock word in a test", {"backend/internal/store/x_test.go": GO_FILE +
                                           "const q = `UPDATE t SET at = datetime('now')`\n"}, None),
           ("unixepoch() with no time (now)", {"backend/x.go": GO_FILE + "const q = `UPDATE t SET at = unixepoch() * 1000`\n"}, None),
           ("strftime with only its format (now)", {"backend/x.go": GO_FILE + "const q = `SELECT strftime('%s')`\n"}, None),
           ("\"now\" in double quotes", {"backend/x.go": GO_FILE + 'const q = `SELECT julianday("now")`\n'}, None)],
          [("UTC, marked, by the helper", {"backend/x.go": GO_FILE + "var s = hopstime.Stamp(time.Now())\n"}, None),
           ("the helper program's own stamp", {"helper/internal/utcstamp/x.go": GO_FILE + 'func Line(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }\n'}, None),
           ("a number's Format, not a time", {"backend/x.go": GO_FILE + "var s = strconv.FormatInt(n, 10)\n"}, None),
           ("a time's method in fmt, not its text", {"backend/x.go": GO_FILE + 'func f(at time.Time) string { return fmt.Sprintf("%s for %d s", name, at.Unix()) }\n'}, None),
           ("a duration's text", {"backend/x.go": GO_FILE + "func f(d time.Duration) string { return d.String() }\n"}, None),
           ("the one helper's own clock", {"backend/internal/hopstime/x.go": GO_FILE + "func init() { time.Local = time.UTC }\n"
                                           "func NowMillis() int64 { return time.Now().UnixMilli() }\n"}, None),
           ("a comment naming the SQL clock, in the helper", {"backend/internal/hopstime/x.go": GO_FILE +
                                                              "// never CURRENT_TIMESTAMP or datetime('now')\nvar n = 1\n"}, None),
           ("a guard test's planted canary", {"backend/internal/store/x_guard_test.go": GO_FILE +
                                              "var planted = \"q := `SELECT datetime('now')`\"\n"}, None),
           ("a stored moment read by SQL, not now", {"backend/x.go": GO_FILE +
                                                     "const q = `SELECT unixepoch(made_at), strftime('%s', at) FROM t`\n"}, None),
           ("a Go function named like a SQL one", {"backend/x.go": GO_FILE + "func dateOf() string { return timeline() }\n"}, None),
           ("a Go method named Time()", {"backend/x_test.go": GO_FILE + "var ok = rec.Time().Equal(held)\n"}, None),
           ("a moment's own Date", {DATE_MODULE: "export const d = (s: string) => new Date(s);\n"}, None)],
          "Store and send UTC marked with Z; show in the HOPS time zone (tenet 13). A moment in SQL is a number HOPS's "
          "clock gives (hopstime.NowMillis), passed as an argument: replace the SQL clock word with it."),
    Guard("nothing-private", "Ruling W4 (RULES-FOR-AGENTS §8)", "every tracked file outside design/ and .superpowers/, and its name",
          "a private value that matches no pattern (keep the local list current); what is inside a binary file; the name "
          "of a branch, or of a tag that has no message (the pre-push hook reads a tag that has one)",
          scan_nothing_private,
          [("a home-network address", {"README.md": "Open http://10." + "10.4.4:8080\n"}, None),  # split: this file is tracked
           ("a private name", {"docs/a.md": "on zz-private-canary-host\n"}, None),
           ("a private name in a file's name", {"docs/zz-private-canary-host-notes.md": "harmless\n"}, None),
           ("a private name in a picture's name", {"docs/screenshots/zz-private-canary-host.png": "\x89PNG\r\n\x1a\n\x00\x00"}, None)],
          [("a documentation address", {"README.md": "Open http://192.168.1.10:8080\n"}, None)],
          "Use documentation values (192.168.1.x, .example.lan)."),
    Guard("sample-no-private", "Ruling W4", "the shipped Sample dashboard", "the Sample's text (its Go tests cover that)",
          scan_sample,
          [("a numeric address", {SAMPLE: '{"url": "http://192.168.1.5:8080"}\n',
                                  "backend/internal/sampleplace/sample_test.go": SAMPLE_TESTS_OK}, None),
           ("its tests gone", {SAMPLE: '{"url": "http://nas.lan"}\n'}, None),
           ("its tests emptied", {SAMPLE: '{"url": "http://nas.lan"}\n', "backend/internal/sampleplace/sample_test.go":
                                  "func TestSample_AddressesAreMadeUpOrWellKnown(t *testing.T) {\n}\n"
                                  "func TestSample_NoPrivateTextAnywhere(t *testing.T) {\n\treturn\n\tt.Errorf(\"x\")\n}\n"}, None)],
          [("made-up names", {SAMPLE: '{"url": "http://nas.lan"}\n', "backend/internal/sampleplace/sample_test.go": SAMPLE_TESTS_OK}, None)],
          "The Sample uses made-up .lan names."),
    Guard("no-dev-code", "tenet 2", "every file that runs `go build`", "a tag set through a variable defined elsewhere",
          scan_no_dev_code,
          [("a shipped build with -tags dev", {"scripts/build.sh": "go build -tags dev ./cmd/hops\n"}, None),
           ("GOFLAGS in a shipped build", {"scripts/build-rc.sh": "GOFLAGS=-tags=dev go build ./cmd/hops\n"}, None),
           ("a new build script nobody listed", {"scripts/new-build.sh": "go build -o x ./cmd/hops\n"}, None),
           ("a continued line", {"Dockerfile": "RUN go build \\\n  -tags partycycle ./cmd/hops\n"}, {"line": 1}),
           ("the line it is on, below continued ones", {"Dockerfile": "RUN a \\\n  b \\\n  c\nRUN go build -tags dev ./cmd/hops\n"},
            {"line": 4}),
           ("quoted tags in a variable", {"scripts/build.sh": 'TAGFLAG="-tags=dev"; go build $TAGFLAG ./cmd/hops\n'}, None),
           ("a variable spliced in", {"scripts/build-rc.sh": 'go build $EXTRA -o hops ./cmd/hops\n'}, None)],
          [("the dev script", {"scripts/dev.sh": "go build -tags dev -o hops ./cmd/hops\n"}, None),
           ("quoted ldflags and an env prefix", {"scripts/build-rc.sh": 'GOOS=$goos go build -trimpath -ldflags "$ldflags" -o "$bin" ./cmd/hops\n'}, None)],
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
    Guard("counts-in-digits", "Ruling R30", "UI, server and helper strings; the guides; CHANGELOG's unreleased entry; the site's pages",
          counts_in_digits.__doc__.split("What it does NOT catch (say so; review covers it):")[1].split('"""')[0].strip()
          .replace("\n  - ", " ").replace("\n    ", " ").lstrip("- "),
          scan_counts_in_digits,
          [(why, {rel: text}, None) for why, rel, text in counts_in_digits.MUST_FLAG],
          [(why, {rel: text}, None) for why, rel, text in counts_in_digits.MUST_NOT_FLAG],
          "Write the count in digits (3 backups, 2 tiles) and 1,000 or more with its comma (1,825); \"one\" stays a "
          "word only where it means \"a single\". In code, count through formatCount / counted.Text."),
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
    Guard("local-only-dirs", "RULES-FOR-AGENTS §6, §8", "tracked and staged files; .gitignore",
          "copies under other names; earlier commits (the pre-push hook looks in every commit being pushed: --history)",
          scan_local_only,
          [("design/ not ignored", {".gitignore": "/.superpowers/\n/TENETS.md\n/RULES-FOR-AGENTS.md\n" + IGNORED_TEST_DATA}, None),
           ("the rulebook not ignored", {".gitignore": "/design/\n/.superpowers/\n" + IGNORED_TEST_DATA}, None),
           ("one rulebook file not ignored", {".gitignore": "/design/\n/.superpowers/\n/TENETS.md\n" + IGNORED_TEST_DATA}, None),
           ("the local test data not ignored", {".gitignore": "/design/\n/.superpowers/\n/TENETS.md\n/RULES-FOR-AGENTS.md\n"}, None),
           ("ignored only as a folder, so a link to it isn't",
            {".gitignore": "/design/\n/.superpowers/\n/TENETS.md\n/RULES-FOR-AGENTS.md\n"
                           + "".join(f"/{d}/\n" for d in LOCAL_TEST_DATA)}, None)],
          [("all of them ignored", {".gitignore": "/design/\n/.superpowers/\n/TENETS.md\n/RULES-FOR-AGENTS.md\n" + IGNORED_TEST_DATA}, None)],
          "design/, .superpowers/, the rulebook (TENETS.md, RULES-FOR-AGENTS.md) and the local test data stay local: "
          "`git rm --cached` them."),
    Guard("local-test-data", "RULES-FOR-AGENTS §8 (owner, 2026-12-29)",
          "the 2 folders of other projects' files that tests read (real apps' saved answers, real site icons)",
          "whether each file is whole (the tests that read them say); with --public the tests that need them are "
          "skipped and say NOT RUN: internal/discovery's TestRealAppCapturesIdentified, TestRealAppTwoPortsOneResult "
          "and TestCertRulesAreVerifiedOrMarked, and internal/icodecode's TestRealSiteIcons (its other test and its "
          "fuzzer run on the made-up icons only)",
          scan_local_test_data,
          [("the real apps' answers missing", {f"backend/internal/icodecode/testdata/fav/{i}.ico": "x" for i in range(39)}, None),
           ("the site icons missing", {f"backend/internal/discovery/testdata/real/app{i}/capture.json": "{}" for i in range(26)}, None),
           ("fewer icons than there must be",
            {**{f"backend/internal/discovery/testdata/real/app{i}/capture.json": "{}" for i in range(26)},
             **{f"backend/internal/icodecode/testdata/fav/{i}.ico": "x" for i in range(38)}}, None)],
          [("both folders whole",
            {**{f"backend/internal/discovery/testdata/real/app{i}/capture.json": "{}" for i in range(26)},
             **{f"backend/internal/icodecode/testdata/fav/{i}.ico": "x" for i in range(39)}}, None)],
          "Link the maintainers' copy into this tree (the local rules say where it is kept), or restore what is missing "
          "from it.", local_only=True),
    Guard("no-binaries", "RULES-FOR-AGENTS §8 (owner, 2026-12-01)", "tracked and new (not ignored) files",
          "a non-program binary inside an allowed folder that isn't a shipped file; a text file that is a build output; "
          "the pushed commits are checked by --history (pre-push)",
          scan_no_binaries,
          [("a built program at the top of backend/", {"backend/twinsgen": "\x7fELF\x02\x01\x01\x00\x00\x00/home/x/build\n"}, None),
           ("a picture outside the picture folders", {"frontend/src/lib/a.png": "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"}, None),
           ("a built program inside an allowed folder", {"frontend/static/hops": "\x7fELF\x02\x01\x01\x00\x00\x00/home/x/build\n"}, None),
           ("a Windows program inside an allowed folder", {"helper/cmd/hops-helper/winres/x.exe": "MZ\x90\x00\x03\x00\x00\x00"}, None)],
          [("an icon in an allowed folder", {"backend/internal/assets/dashboard-icons/png/a.png": "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"}, None),
           ("a text file anywhere", {"backend/cmd/twinsgen/main.go": "package main\n"}, None)],
          "Add the file to .gitignore (a build output), or take it out: it doesn't belong in the repo."),
    Guard("no-weakened-tests", "RULES-FOR-AGENTS §5", "test lines added by the change (staged, or since the last commit)",
          "a raised timeout; a weakened assertion; a change already committed (with --no-verify, or with the hooks off): "
          "the pre-push hook and CI read a clean tree, so they don't see it either", scan_weakened_tests,
          [("a focused test", {"canary.diff": "+++ b/frontend/src/a.test.ts\n@@ -1,0 +2,1 @@\n+it.only('x', () => {});\n"}, None),
           ("a forced click", {"canary.diff": "+++ b/tests/prerelease/e2e/a.spec.ts\n@@ -1,0 +2,1 @@\n+await b.click({ force: true });\n"}, None),
           ("a sleep", {"canary.diff": "+++ b/backend/x_test.go\n@@ -1,0 +2,1 @@\n+\ttime.Sleep(2 * time.Second)\n"}, None),
           ("a conditional skip", {"canary.diff": "+++ b/frontend/src/a.test.ts\n@@ -1,0 +2,1 @@\n+it.skipIf(ci)('x', () => {});\n"}, None),
           ("a soft assertion", {"canary.diff": "+++ b/frontend/src/a.test.ts\n@@ -1,0 +2,1 @@\n+expect.soft(x).toBe(1);\n"}, None),
           ("an early return in a guard test", {"canary.diff": "+++ b/frontend/src/lib/newTabGuard.test.ts\n@@ -40,0 +41,1 @@\n+    return;\n"}, None),
           ("a literal asserted in a guard test", {"canary.diff": "+++ b/frontend/src/lib/newTabGuard.test.ts\n@@ -40,0 +41,1 @@\n+    expect(true).toBe(true);\n"}, None),
           ("a breach record swapped for a trivial expect", {"canary.diff": "--- a/frontend/src/lib/newTabGuard.test.ts\n+++ b/frontend/src/lib/newTabGuard.test.ts\n"
                                        "@@ -40,1 +40,1 @@\n-        bad.push(`${rel(f)}: x`);\n+        void href; expect(true).toBe(true);\n"}, None),
           ("a guard's check removed", {"canary.diff": "--- a/frontend/src/lib/newTabGuard.test.ts\n+++ b/frontend/src/lib/newTabGuard.test.ts\n"
                                        "@@ -40,1 +40,1 @@\n-        bad.push(`${rel(f)}: <a href=${href} target=…>`);\n+        void href;\n"}, None)],
          [("product code", {"canary.diff": "+++ b/frontend/src/a.ts\n@@ -1,0 +2,1 @@\n+setTimeout(go, 1500);\n"}, None),
           ("allowed with a reason", {"canary.diff": "+++ b/backend/x_test.go\n@@ -1,0 +2,1 @@\n+\tt.Skip(\"windows\") // weakened-test: allow no symlinks on Windows\n"}, None)],
          "Find the real cause; never weaken a test. A genuine exception says why: `weakened-test: allow <reason>`."),
    Guard("npm-only", "RULES-FOR-AGENTS (toolchain)", "every file in the repo", "a global install", scan_npm_only,
          [("a pnpm lock", {"frontend/pnpm-lock.yaml": "lockfileVersion: 9\n"}, None)],
          [("npm's lock", {"frontend/package-lock.json": "{}\n"}, None)], "Use npm."),
    Guard("commit-message", "RULES-FOR-AGENTS §6, commit messages", "the commit message (commit-msg hook) and pushed commits",
          "pull-request text written outside the repo", scan_commit_message,
          [("the robot line", {"COMMIT_MSG": "fix: x\n\n🤖 Generated with [Claude Code](https://claude.com/claude-code)\n"}, None),
           ("the robot shortcode", {"COMMIT_MSG": "fix: x\n\n:robot: Generated with Claude\n"}, None),
           ("generated by", {"COMMIT_MSG": "fix: x\n\nGenerated by the Claude agent\n"}, None),
           ("a private name", {"COMMIT_MSG": "fix: x\n\nTried on zz-private-canary-host first.\n"}, None),
           ("a home-network address", {"COMMIT_MSG": "fix: x\n\nSeen at 10." + "10.3.3.\n"}, None)],
          [("the trailer", {"COMMIT_MSG": "fix: x\n\nCo-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>\n"}, None),
           ("documentation addresses", {"COMMIT_MSG": "fix: x\n\nTried on nas.example.lan (192.168.1.20).\n"}, None)],
          "The Co-Authored-By trailer only: no 🤖 or 'Generated with Claude Code' line; nothing private (RULES §8): "
          "use documentation values (192.168.1.x, .example.lan), and say 'the dev instance', not its name."),
    Guard("rulebook-guards-exist", "RULES-FOR-AGENTS §9", "every `Enforced by` and `Guarded by` in TENETS.md and RULES-FOR-AGENTS.md, to the end of its point",
          "names written without backticks", scan_rulebook_guards,
          [("a guard that doesn't exist", {"TENETS.md": "- *Enforced by:* `no-such-guard` | review checklist\n"}, None),
           ("one named on the next line", {"TENETS.md": "- *Enforced by:* `plainWordsGuard`,\n  `no-such-guard` | review checklist\n"}, {"line": 2}),
           ("one after \"Guarded by\"", {"TENETS.md": "text. Guarded by `plainWordsGuard` and\n`no-such-guard`.\n"}, {"line": 2})],
          [("a real one", {"TENETS.md": "- *Enforced by:* `plainWordsGuard` | review checklist\n"}, None),
           ("the next point's own names, and an option", {"TENETS.md": "- *Enforced by:* `plainWordsGuard` (not with\n  `--public`)\n- `x.y` is a name\n\n`z`\n"}, None)],
          "Name a guard that exists, or build it.", local_only=True),
    Guard("inline-waiver-reasons", "RULES-FOR-AGENTS §9 (waivers)", "every inline nsf/config-guard/weakened-test allow",
          "whether the reason is TRUE (review); new ones need the owner's approval trailer (commit-msg hook)",
          lambda root, opts: scan_inline_reasons(root, opts),
          [("a one-word reason", {"backend/x.go": GO_FILE + "\treturn nil // nsf: allow ok\n"}, None),
           ("a one-letter reason", {"backend/x.go": GO_FILE + 'x := os.Getenv("A") // config-guard: allow x\n'}, None),
           ("two words in a block comment", {"frontend/src/a.ts": "try { go(); } catch { /* nsf: allow not JSON */ }\n"}, None)],
          [("a real reason", {"frontend/src/a.ts": "try { go(); } catch { /* nsf: allow per-browser memory only; HOPS works without it */ }\n"}, None)],
          "Say why in at least three words: what happens instead, and why that is safe."),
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
        if re.search(r"[*?\[]", parts[1]) and parts[1] not in WAIVER_GLOBS_ALLOWED:
            errs.append(f"waiver line {n} names more than one file ({parts[1]}): a waiver names its one file "
                        f"(only {', '.join(sorted(WAIVER_GLOBS_ALLOWED))} may be a pattern, as built names change)")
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

WAIVER_GLOBS_ALLOWED = {"frontend/build/*"}

# ---------------------------------------------------------------------------------------------
# Waivers can only shrink without the owner (I2, I3, I4)
# ---------------------------------------------------------------------------------------------
# A commit that adds a waiver line, raises a count, widens a file, or adds an inline
# `nsf: allow` / `config-guard: allow` / `weakened-test: allow`, must carry the trailer
#     Waiver-Approved: <YYYY-MM-DD> <the owner's ruling, or the task id he approved it for>
# Only the controller writes that trailer, and only after the owner has approved the waiver
# (RULES-FOR-AGENTS §9). Removing or narrowing a waiver never needs it. The commit-msg hook checks
# the commit being made; the pre-push hook checks every commit being pushed.

APPROVAL = re.compile(r"^Waiver-Approved:\s+\d{4}-\d{2}-\d{2}\s+\S.{2,}$", re.M)
INLINE_WAIVER = re.compile(r"\b(nsf|config-guard|weakened-test):\s*allow\b(.*)$")
WAIVERS_REL = "scripts/guard-waivers.txt"


def parse_waiver_text(text: str) -> dict:
    out = {}
    for line in text.splitlines():
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        p = [x.strip() for x in line.split("|")]
        if len(p) == 6 and p[3].isdigit():
            out[(p[0], p[1], p[2])] = out.get((p[0], p[1], p[2]), 0) + int(p[3])
    return out


def waiver_growth(old_text: str, new_text: str) -> list[str]:
    old, new = parse_waiver_text(old_text), parse_waiver_text(new_text)
    out = []
    budget: dict = {}
    for key, cnt in sorted(new.items()):
        g, fglob, breach = key
        if key in old:
            if cnt > old[key]:
                out.append(f"raises {g} {fglob} [{breach}] from ×{old[key]} to ×{cnt}")
            continue
        # A new narrow line is paid for only by what an old, wider line under which it falls gives up in
        # the same change (removed, or lowered). All the narrow lines under one old glob together may
        # take no more than that glob gave up: two narrow lines splitting a ×1 glob would be ×2.
        paid = False
        for okey, oc in sorted(old.items()):
            og, of, ob = okey
            if og == g and ob == breach and of != fglob and fnmatch.fnmatch(fglob, of):
                left = budget.setdefault(okey, oc - new.get(okey, 0))
                if left >= cnt:
                    budget[okey] = left - cnt
                    paid = True
                    break
        if not paid:
            out.append(f"adds {g} {fglob} [{breach}] ×{cnt}")
    return out


def inline_reason_words(line: str) -> int:
    m = INLINE_WAIVER.search(line)
    if not m:
        return -1
    reason = re.sub(r"\*/.*$|-->.*$|\}\s*$", "", m.group(2))
    return len(re.findall(r"[A-Za-z0-9][A-Za-z0-9'’-]*", reason))


def added_inline_waivers(diff: str) -> list[str]:
    """Per file, the inline waivers a diff adds beyond those it takes out (a reworded one is not new)."""
    per: dict = {}
    cur = ""
    for line in diff.split("\n"):
        if line.startswith("+++ "):
            cur = line[6:] if line.startswith("+++ b/") else ""
            continue
        if line.startswith("--- ") or not cur or cur in (WAIVERS_REL, "scripts/lib/tenet_guards.py") or cur.endswith(".md"):
            continue
        if line[:1] in "+-" and INLINE_WAIVER.search(line):
            per.setdefault(cur, []).append((line[0], line[1:].strip()))
    out = []
    for path, items in sorted(per.items()):
        net = sum(1 if k == "+" else -1 for k, _ in items)
        if net > 0:
            out += [f"{path}: {t[:100]}" for k, t in items if k == "+"][:net]
    return out


# The guards themselves: a change to any of them is a change to the rules' enforcement, so it is the
# owner's, like a waiver (G3). Deleting waiver lines or lowering counts (what Tasks 170 and 171 do) needs
# nothing.
# (dashboardLook.test.ts is not a guard: see GUARD_TEST.)
GUARD_FILES = re.compile(r"^(?!frontend/src/lib/editor/dashboardLook\.test\.ts$)(scripts/lib/(tenet_guards|counts_in_digits)\.py|scripts/run-guards\.sh|scripts/check-tenets\.sh|"
                         r"scripts/check-versions\.sh|\.github/workflows/ci\.yml|backend/internal/sampleplace/sample_test\.go|"
                         r"scripts/install-hooks\.sh|scripts/hooks/[^/]+|family-guards\.toml|"
                         r"backend/(.*/)?\w*_guard_test\.go|frontend/test-support/guardCoverage\.ts|"
                         r"frontend/src/lib/(.*/)?\w*(Guard|Consistency|Vocabulary|Way|Retired|Look|Twin|Marks|settingsPages)\.test\.ts)$")


def changed_guard_files(diff: str, old_waivers: str) -> list[str]:
    old = parse_waiver_text(old_waivers)
    out, cur = [], ""
    for line in diff.split("\n"):
        if line.startswith("+++ ") or line.startswith("--- "):
            path = line[6:] if line[4:6] in ("a/", "b/") else ""
            if line.startswith("+++ ") or path:
                cur = path or cur
            continue
        if line.startswith("diff --git "):
            m = re.match(r"^diff --git a/(\S+) b/(\S+)$", line)
            cur = m.group(2) if m else ""
            continue
        if not cur or line[:1] not in "+-" or cur in out:
            continue
        if GUARD_FILES.match(cur):
            out.append(cur)
        elif cur == WAIVERS_REL and line.startswith("+"):
            nk = parse_waiver_text(line[1:])
            # Only a lowered count may be added back: anything else (a comment, a new rule) is a change.
            if not nk or any(k not in old or c >= old[k] for k, c in nk.items()):
                out.append(cur)
    return out


def approval_findings(msg: str, old_waivers: str, new_waivers: str, diff: str, where: str) -> list[Finding]:
    grew = waiver_growth(old_waivers, new_waivers) + [f"adds an inline waiver: {x}" for x in added_inline_waivers(diff)]
    grew += [f"changes a guard: {p}" for p in changed_guard_files(diff, old_waivers)]
    if not grew or APPROVAL.search(msg):
        return []
    return [Finding(where, 0, "waiver-not-approved",
                    f"{x} — a new or wider waiver, or a change to a guard, needs the owner's approval, recorded "
                    f"by the controller as a 'Waiver-Approved: <date> <ruling or task>' trailer") for x in grew]


def git_text(*args: str, repo: Path | None = None) -> str:
    r = subprocess.run(["git", "-C", str(repo or REPO), *args], capture_output=True, text=True, errors="replace",
                       env=git_env(repo))
    return r.stdout if r.returncode == 0 else ""


def commit_waiver_findings(c: str, repo: Path | None = None) -> list[Finding]:
    # The rule binds from the first commit of the guard regime (the one that added family-guards.toml,
    # Task 0, 2026-11-25): older commits changed guard tests in the ordinary way, before there was a rule.
    # A commit is under it when IT OR ANY OF ITS PARENTS has the file, so deleting the file can't take a
    # commit out of the rule (H1).
    parents = git_text("rev-list", "--parents", "-n", "1", c, repo=repo).split()[1:]
    if not any(git_text("ls-tree", "--name-only", x, "family-guards.toml", repo=repo).strip() for x in [c, *parents]):
        return []
    parent = parents[0] if parents else ""
    msg = git_text("log", "-1", "--format=%B", c, repo=repo)
    old = git_text("show", f"{parent}:{WAIVERS_REL}", repo=repo) if parent else ""
    new = git_text("show", f"{c}:{WAIVERS_REL}", repo=repo)
    diff = (git_text("diff", "--no-color", "-U0", parent, c, repo=repo) if parent
            else git_text("show", "--format=", "-U0", c, repo=repo))
    return approval_findings(msg, old, new, diff, f"commit {c[:10]}")


def regime_canary() -> str:
    """H1's canary: in a throwaway repo, a commit that deletes family-guards.toml AND edits the guard
    must be flagged for both. Returns what broke ("" when it held)."""
    with tempfile.TemporaryDirectory(prefix="hops-guard-") as td:
        r = Path(td)
        g = lambda *a: subprocess.run(["git", "-C", td, "-c", "user.email=c@example.invalid", "-c", "user.name=c",
                                       "-c", "core.hooksPath=/dev/null", *a], capture_output=True, text=True,
                                      env=scratch_git_env())
        g("init", "-q")
        (r / "scripts" / "lib").mkdir(parents=True)
        (r / "family-guards.toml").write_text("[repo]\n")
        (r / "scripts/lib/tenet_guards.py").write_text("a = 1\n")
        g("add", "-A"); g("commit", "-qm", "base")
        (r / "family-guards.toml").unlink()
        (r / "scripts/lib/tenet_guards.py").write_text("a = 2\n")
        g("add", "-A"); g("commit", "-qm", "drop the rule")
        c = g("rev-parse", "HEAD").stdout.strip()
        if not c:
            return "the throwaway repo couldn't be made"
        got = " ".join(x.text for x in commit_waiver_findings(c, repo=r))
        missing = [p for p in ("family-guards.toml", "scripts/lib/tenet_guards.py") if p not in got]
        return f"a commit deleting family-guards.toml wasn't flagged for {', '.join(missing)}" if missing else ""


# What the pre-commit hook in the worktree runs: the regime canary as it is, then with its guard broken.
ISOLATION_HOOK = """import json, sys
sys.path.insert(0, sys.argv[1])
import tenet_guards as t
good = t.regime_canary()
real = t.commit_waiver_findings
t.commit_waiver_findings = lambda c, repo=None: []
broken = t.regime_canary()
t.commit_waiver_findings = real
with open(sys.argv[2], "w") as f:
    json.dump({"good": good, "broken": broken}, f)
sys.exit(1)
"""


def isolation_canary(lib: Path | None = None) -> str:
    """Task 177's test: a scratch repo stays scratch. Under a temp folder, a main repo and a linked
    worktree; a real `git commit` in the worktree runs a pre-commit hook (so git sets GIT_DIR and
    GIT_INDEX_FILE, as it does for ours), and the hook runs the regime canary. The main repo's core.bare,
    every branch and the worktree's staged files must be unchanged, and the canary must pass, and must
    fail with its guard broken.
    `lib` is the folder holding the tenet_guards.py to test (this one by default). Returns what broke
    ("" when it held)."""
    lib = lib or Path(__file__).resolve().parent
    with tempfile.TemporaryDirectory(prefix="hops-guard-") as td:
        t = Path(td)
        main, wt, hooks, out = t / "main", t / "wt", t / "hooks", t / "out.json"
        env = scratch_git_env()
        g = lambda cwd, *a: subprocess.run(["git", "-C", str(cwd), "-c", "user.email=c@example.invalid",
                                            "-c", "user.name=c", *a], capture_output=True, text=True, env=env)
        quiet = ("-c", "core.hooksPath=/dev/null")
        if (g(t, "init", "-q", "main").returncode or g(main, *quiet, "commit", "-q", "--allow-empty", "-m", "base").returncode
                or g(main, *quiet, "worktree", "add", "-q", "-b", "side", str(wt)).returncode):
            return "the throwaway main repo and its worktree couldn't be made"
        hooks.mkdir()
        (hooks / "pre-commit").write_text(f"#!/bin/sh\nexec {shlex.quote(sys.executable)} -c {shlex.quote(ISOLATION_HOOK)} "
                                          f"{shlex.quote(str(lib))} {shlex.quote(str(out))}\n")
        (hooks / "pre-commit").chmod(0o755)
        refs, staged = g(main, "for-each-ref").stdout, g(wt, "ls-files", "-s").stdout
        c = g(wt, "-c", f"core.hooksPath={hooks}", "commit", "-q", "--allow-empty", "-m", "the hook stops this")
        if c.returncode == 0:
            return "the worktree's commit went through: its pre-commit hook didn't run"
        try:
            got = json.loads(out.read_text())
        except (OSError, ValueError) as ex:
            return f"the canary in the worktree's hook didn't report ({ex}): {c.stderr.strip()[-300:]}"
        broke = []
        bare = g(main, "config", "--get", "core.bare").stdout.strip()
        if bare != "false":
            broke.append(f"the main repo's core.bare became {bare or '(unset)'}")
        if g(main, "for-each-ref").stdout != refs:
            broke.append("a commit landed on a branch of the main repo")
        if g(wt, "ls-files", "-s").stdout != staged:
            broke.append("the worktree's staged files changed")
        if got.get("good"):
            broke.append(f"the canary failed from the worktree: {got['good']}")
        if not got.get("broken"):
            broke.append("the canary passed from the worktree with its guard broken")
        return "; ".join(broke)


APPROVAL_CANARIES = [  # (why, msg, old waivers, new waivers, diff, must flag)
    ("a new waiver line", "x", "", "one-time-zone | a.go | sqlite-unmarked-now | 1 | Task 170 | 2026-11-25\n", "", True),
    ("a raised count", "x", "g | a.go | b | 1 | Task 1 | 2026-11-25\n", "g | a.go | b | 2 | Task 1 | 2026-11-25\n", "", True),
    ("a wider file", "x", "g | a/b.go | c | 1 | Task 1 | 2026-11-25\n", "g | a/* | c | 1 | Task 1 | 2026-11-25\n", "", True),
    ("a new inline waiver", "x", "", "", "+++ b/a.go\n@@ -1,0 +1,1 @@\n+\treturn nil // nsf: allow it is fine here\n", True),
    ("approved", "x\n\nWaiver-Approved: 2026-11-25 owner ruling (yes)\n", "", "g | a.go | b | 1 | Task 1 | 2026-11-25\n", "", False),
    ("a waiver removed", "x", "g | a.go | b | 1 | Task 1 | 2026-11-25\n", "", "", False),
    ("a count lowered", "x", "g | a.go | b | 3 | Task 1 | 2026-11-25\n", "g | a.go | b | 2 | Task 1 | 2026-11-25\n", "", False),
    ("a glob narrowed to one file", "x", "g | a/* | c | 2 | Task 1 | 2026-11-25\n", "g | a/b.go | c | 1 | Task 1 | 2026-11-25\n", "", False),
    ("a narrow line added beside the unchanged wide one", "x", "g | a/* | c | 1 | Task 1 | 2026-11-25\n",
     "g | a/b.go | c | 1 | Task 1 | 2026-11-25\ng | a/* | c | 1 | Task 1 | 2026-11-25\n", "", True),
    ("a ×1 glob split into two ×1 lines", "x", "g | a/* | c | 1 | Task 1 | 2026-11-25\n",
     "g | a/b.go | c | 1 | Task 1 | 2026-11-25\ng | a/d.go | c | 1 | Task 1 | 2026-11-25\n", "", True),
    ("a ×2 glob split into two ×1 lines", "x", "g | a/* | c | 2 | Task 1 | 2026-11-25\n",
     "g | a/b.go | c | 1 | Task 1 | 2026-11-25\ng | a/d.go | c | 1 | Task 1 | 2026-11-25\n", "", False),
    ("a guard file changed", "x", "", "", "+++ b/scripts/lib/tenet_guards.py\n@@ -1,1 +1,1 @@\n-a\n+b\n", True),
    ("a vitest guard changed", "x", "", "", "+++ b/frontend/src/lib/newTabGuard.test.ts\n@@ -1,1 +1,1 @@\n-a\n+b\n", True),
    ("the digits guard changed", "x", "", "", "+++ b/scripts/lib/counts_in_digits.py\n@@ -1,1 +1,1 @@\n-a\n+b\n", True),
    ("a Go guard test changed", "x", "", "", "+++ b/backend/internal/store/no_json_guard_test.go\n@@ -1,1 +1,1 @@\n-a\n+b\n", True),
    ("a Go guard test of a command changed", "x", "", "", "+++ b/backend/cmd/twinsgen/twins_guard_test.go\n@@ -1,1 +1,1 @@\n-a\n+b\n", True),
    ("an ordinary Go test changed", "x", "", "", "+++ b/backend/internal/store/save_test.go\n@@ -1,1 +1,1 @@\n-a\n+b\n", False),
    ("a waiver line deleted", "x", "g | a.go | b | 1 | Task 1 | 2026-11-25\n", "",
     "+++ b/scripts/guard-waivers.txt\n@@ -1,1 +0,0 @@\n-g | a.go | b | 1 | Task 1 | 2026-11-25\n", False),
    ("a waiver count lowered", "x", "g | a.go | b | 2 | Task 1 | 2026-11-25\n", "g | a.go | b | 1 | Task 1 | 2026-11-25\n",
     "+++ b/scripts/guard-waivers.txt\n@@ -1,1 +1,1 @@\n-g | a.go | b | 2 | Task 1 | 2026-11-25\n+g | a.go | b | 1 | Task 1 | 2026-11-25\n", False),
    ("the waivers file's text changed", "x", "", "", "+++ b/scripts/guard-waivers.txt\n@@ -1,0 +1,1 @@\n+# a new rule\n", True),
    ("an inline waiver reworded", "x", "", "", "+++ b/a.go\n@@ -1,1 +1,1 @@\n-\treturn nil // nsf: allow it is ok\n+\treturn nil // nsf: allow the file is optional here\n", False),
]


def approval_canaries() -> list[str]:
    broken = []
    why = regime_canary()
    if why:
        broken.append("guard regime: " + why)
    why = isolation_canary()
    if why:
        broken.append("scratch repo from a worktree: " + why)
    for why, msg, old, new, diff, must in APPROVAL_CANARIES:
        got = bool(approval_findings(msg, old, new, diff, "canary"))
        if got != must:
            broken.append(f"waiver approval: {'MISSED' if must else 'FLAGGED'} '{why}'")
    return broken


def scan_commit_approval(opts) -> Outcome:
    """commit-msg: the commit being made, from the index."""
    broken = approval_canaries()
    if broken:
        return Outcome(couldnt="GUARD BROKEN: " + "; ".join(broken))
    try:
        msg = Path(opts.commit_msg).read_text()
    except OSError as ex:
        return Outcome(couldnt=f"the commit message can't be read: {ex}")
    head = git_text("rev-parse", "--verify", "-q", "HEAD").strip()
    old = git_text("show", f"HEAD:{WAIVERS_REL}") if head else ""
    new = git_text("show", f":{WAIVERS_REL}")
    diff = git_text("diff", "--cached", "--no-color", "-U0")
    return Outcome(approval_findings(msg, old, new, diff, "this commit"), "the staged change")


INLINE_SCAN_EXCLUDE = re.compile(r"(\.md$|^scripts/lib/tenet_guards\.py$|^scripts/guard-waivers\.txt$)")


def scan_inline_reasons(root: Path, opts) -> Outcome:
    files = [p for p in repo_files(root) if not INLINE_SCAN_EXCLUDE.search(p) and not p.startswith(("design/", ".superpowers/"))
             and p.endswith(GO + WEB + (".css", ".sh", ".py", ".yml", ".toml", ".cjs"))]
    f, seen = [], 0
    for rel in files:
        try:
            lines = read(root, rel)
        except OSError as ex:
            return Outcome(couldnt=f"{rel} can't be read: {ex}")
        for n, line in enumerate(lines, 1):
            w = inline_reason_words(line)
            if w < 0:
                continue
            seen += 1
            if w < 3:
                f.append(Finding(rel, n, "terse-waiver-reason", line.strip()[:120]))
    return Outcome(f, f"{seen} inline waivers in {len(files)} files")


# ---------------------------------------------------------------------------------------------
# The owner sees every approval before it goes public (the trailer is self-asserted)
# ---------------------------------------------------------------------------------------------
CONFIRM_FILE_REL = "hops-push-approvals"        # inside .git: never tracked, one push at a time


def approved_commits(ranges: list[str]) -> list[tuple[str, str, list[str]]]:
    """(hash, subject, trailer lines) for each commit in the ranges whose message carries a Waiver-Approved trailer: once
    each, though main and a tag pushed together both hold it."""
    out = []
    for c in dict.fromkeys(c for rng in ranges for c in git_text("rev-list", *rng.split()).split()):
        msg = git_text("log", "-1", "--format=%B", c)
        lines = [l for l in msg.splitlines() if APPROVAL.match(l)]
        if lines:
            out.append((c, msg.splitlines()[0] if msg else "", lines))
    return out


def confirmed_by_text(text: str, hashes: list[str]) -> bool:
    """The per-push confirmation file names every approved commit being pushed (full or 10-character hashes)."""
    listed = {w.strip() for w in text.split() if w.strip()}
    return all(h in listed or h[:10] in listed for h in hashes)


HASHES_FILE_REL = "hops-guard-hashes.json"      # inside .git: the outside guard files as last confirmed


def outside_guard_hashes() -> dict:
    """sha256 of each guard file that lives OUTSIDE the repo (the family checks, the private-name list),
    so a push shows when one changed since the last confirmed push."""
    import hashlib
    out = {}
    runner = family_runner()
    files = sorted((runner.parent / "checks").glob("*.py")) + [runner] if runner else []
    files.append(PRIVATE_PATTERNS_FILE)
    for p in files:
        try:
            out[str(p)] = hashlib.sha256(p.read_bytes()).hexdigest()
        except OSError:
            out[str(p)] = "(missing)"
    return out


def show_outside_hashes(gitdir: Path) -> dict:
    now = outside_guard_hashes()
    try:
        last = json.loads((gitdir / HASHES_FILE_REL).read_text())
    except (OSError, ValueError):
        last = None
    changed = [] if last is None else sorted(k for k in set(now) | set(last) if now.get(k) != last.get(k))
    print("[pre-push] guard files outside the repo (sha256):")
    for k, v in sorted(now.items()):
        print(f"    {v[:16]}  {k}" + ("   <-- CHANGED since the last confirmed push" if k in changed else ""))
    if last is None:
        print("    (no earlier confirmed push to compare with: these are recorded now)")
    elif changed:
        print(f"!!! {len(changed)} guard file(s) outside the repo CHANGED since the last confirmed push (marked above). "
              f"The owner should know why before this push.")
    else:
        print("    none changed since the last confirmed push")
    return now


def record_outside_hashes(gitdir: Path, now: dict) -> None:
    (gitdir / HASHES_FILE_REL).write_text(json.dumps(now, indent=1, sort_keys=True))


def take_confirm_file(p: Path) -> str | None:
    """Read the per-push confirmation file and delete it at once: its text, or None when there was none."""
    try:
        text = p.read_text()
    except FileNotFoundError:
        return None
    except OSError:
        text = None
    p.unlink(missing_ok=True)
    if p.exists():
        raise OSError("still there after delete")
    return text


def ask_at_terminal(question: str) -> str | None:
    """What the person at the terminal types after the question; None when there is no terminal. It is opened twice, to
    write and to read: Python refuses to open a terminal once for both."""
    try:
        with open("/dev/tty", "w") as out, open("/dev/tty") as typed:
            out.write(question)
            out.flush()
            return typed.readline().strip()
    except OSError:
        return None


def answer_code(answer: str | None) -> int:
    return {"yes": 11, "no": 12, None: 13}.get(answer, 14)


def terminal_canary() -> str:
    """At a terminal of its own the question must be asked and the answer read ("yes" and another word), and with no
    terminal the answer must be None. "" when all 3 hold."""
    import pty
    import select
    for typed in ("yes", "no"):
        pid, fd = pty.fork()
        if pid == 0:                                  # the child, at a terminal that this process holds the other end of
            code = 15
            try:
                code = answer_code(ask_at_terminal("canary? "))
            finally:
                os._exit(code)
        seen = b""
        try:
            while b"canary? " not in seen and select.select([fd], [], [], 10)[0]:
                seen += os.read(fd, 1024)
            if b"canary? " in seen:
                os.write(fd, typed.encode() + b"\n")
            else:
                os.kill(pid, signal.SIGKILL)
        except OSError as ex:                         # the child has ended, so its terminal is gone
            seen += f" ({ex})".encode()
        code = os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1])
        os.close(fd)
        if code != answer_code(typed):
            return (f"the answer '{typed}' typed at a terminal isn't read" if b"canary? " in seen else
                    "there is a terminal, but the question isn't asked at it")
    pid = os.fork()
    if pid == 0:
        code = 15
        try:
            os.setsid()                               # a session of its own has no terminal
            code = answer_code(ask_at_terminal("canary? "))
        finally:
            os._exit(code)
    if os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]) != answer_code(None):
        return "with no terminal, it doesn't say so"
    return ""


def confirm_approvals(ranges: list[str]) -> int:
    """The approvals in everything this push sends, shown and confirmed once for the whole push."""
    t = "abcdef1234 0123456789abcdef\n"
    if not confirmed_by_text(t, ["abcdef1234ffff", "0123456789abcdef"]) or confirmed_by_text(t, ["fedcba9876"]):
        print("✗ GUARD BROKEN: the approval confirmation check missed its canary")
        return 2
    # The per-push confirmation file is read, then DELETED, at the start of every run, whatever happens
    # next: a "no", a push with no approvals, or an error never leaves it to be honoured later (G2).
    with tempfile.TemporaryDirectory(prefix="hops-guard-") as td:
        p = Path(td) / CONFIRM_FILE_REL
        p.write_text("abcdef1234\n")
        if take_confirm_file(p) != "abcdef1234\n" or p.exists() or take_confirm_file(p) is not None:
            print("✗ GUARD BROKEN: the confirmation file wasn't read and deleted as it must be")
            return 2
    why = terminal_canary()
    if why:
        print(f"✗ GUARD BROKEN: asking at the terminal: {why}")
        return 2
    gitdir = Path(git_text("rev-parse", "--absolute-git-dir").strip() or (REPO / ".git"))
    cfile = gitdir / CONFIRM_FILE_REL
    try:
        confirmed_text = take_confirm_file(cfile)
    except OSError as ex:
        print(f"✗ GUARD BROKEN: {cfile} couldn't be deleted, so it could be honoured twice: {ex}")
        return 2
    hashes = show_outside_hashes(gitdir)
    found = approved_commits(ranges)
    if not found:
        print("[pre-push] no commit being pushed carries a waiver approval")
        record_outside_hashes(gitdir, hashes)
        return 0
    print(f"!!! {len(found)} commit(s) being pushed carry a waiver approval. Each must be one the owner gave:")
    for c, subject, lines in found:
        print(f"!!!   {c[:10]} {subject}")
        for l in lines:
            print(f"!!!       {l}")
        for x in approval_findings("", git_text("show", f"{c}^1:{WAIVERS_REL}"), git_text("show", f"{c}:{WAIVERS_REL}"),
                                   git_text("diff", "--no-color", "-U0", f"{c}^1", c), c[:10]):
            print(f"!!!       {x.text.split(' — ')[0]}")
    typed = ask_at_terminal("Type yes to push these approvals: ")
    if typed is None:
        left = [c for c, _, _ in found if confirmed_text is None or not confirmed_by_text(confirmed_text, [c])]
        if left:
            print(f"✗ Not pushed: there is no terminal to ask on. To confirm these approvals for this one push, write the "
                  f"hash of each one above into {cfile} (one push, however many branches and tags it sends, "
                  f"uses the file once and deletes it), then push again."
                  + (f" The file that was there didn't name {', '.join(c[:10] for c in left)}." if confirmed_text is not None else ""))
            return 1
    ok = typed is None or typed == "yes"
    if not ok:
        print("✗ Not pushed: the approvals weren't confirmed.")
        return 1
    record_outside_hashes(gitdir, hashes)
    print("✓ approvals confirmed for this push")
    return 0


def release_gate_findings(text: str) -> list[Finding]:
    return [Finding(WAIVERS_REL, n, "open-waiver", line.strip()[:120]) for n, line in enumerate(text.splitlines(), 1)
            if line.strip() and not line.lstrip().startswith("#")]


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
                elif expect == "flag" and extra and "line" in extra and extra["line"] not in {f.line for f in o.findings}:
                    broken.append(f"{g.name}: named line {o.findings[0].line}, not line {extra['line']}, for: {why}")
                elif expect == "pass" and o.findings:
                    broken.append(f"{g.name}: FLAGGED a clean sample it must accept: {why}: {o.findings[0].text}")
    return broken


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description="HOPS's own guards (TENETS.md, Rulings).")
    ap.add_argument("--staged", action="store_true", help="no-weakened-tests reads the staged change (pre-commit)")
    ap.add_argument("--build", action="store_true", help="rebuild the UI first when the build is missing or stale")
    ap.add_argument("--public", action="store_true",
                    help="CI only: the guards that need the maintainers' local files are NOT RUN, said loudly")
    ap.add_argument("--release-gate", default="", metavar="SHA",
                    help="pre-push to main or a tag: fails while that commit's scripts/guard-waivers.txt has any waiver")
    ap.add_argument("--only", default="", help="comma-separated guard names")
    ap.add_argument("--list", action="store_true")
    ap.add_argument("--history", default="", help="scan these commits (e.g. origin/main..HEAD) for private names")
    ap.add_argument("--commit-msg", default="", help="check a commit message file")
    ap.add_argument("--confirm-approvals", action="append", default=[], metavar="RANGE",
                    help="pre-push, once for the whole push (give it again for each range it sends): list each pushed "
                         "commit's Waiver-Approved trailer and ask the owner to confirm")
    a = ap.parse_args(argv)
    exit_on_signal()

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
    local_only = [g.name for g in GUARDS if g.local_only] + ["nothing-private's private-name list"]
    if a.public:
        # --public is for CI (and a public clone), where the maintainers' local files don't exist. A
        # maintainer's clone has them, and there --public would quietly switch checks off that can run,
        # so it is refused. (No environment variable is read to decide this: the files are the fact.)
        present = [p for p in [PRIVATE_PATTERNS_FILE, family_runner(), *(REPO / r for r in RULEBOOK)]
                   if p is not None and Path(p).is_file()]
        present += [REPO / d for d in LOCAL_TEST_DATA if (REPO / d).is_dir()]
        if present:
            print(f"✗ PUBLIC MODE refused: this clone has the maintainers' local files "
                  f"({', '.join(os.path.relpath(str(p), REPO) for p in present)}), so --public would leave "
                  f"{len(local_only)} checks NOT RUN that can run here ({', '.join(local_only)}). Run without --public.")
            return 2
        print(f"!!! PUBLIC MODE: {len(local_only)} checks NOT RUN: {', '.join(local_only)}. This is not a pass for them.")

    if a.confirm_approvals:
        return confirm_approvals(a.confirm_approvals)

    if a.release_gate:
        # Read from the commit being pushed, never the working tree (R3).
        if release_gate_findings("one-time-zone | a.go | b | 1 | Task 1 | 2026-11-25\n") == [] or \
                release_gate_findings("# only a comment\n\n") != []:
            print("✗ GUARD BROKEN: the release-gate check missed its canary")
            return 2
        first = git_text("log", "--diff-filter=A", "--format=%H", "--", WAIVERS_REL).split()
        if first and not release_gate_findings(git_text("show", f"{first[-1]}:{WAIVERS_REL}")):
            print("✗ GUARD BROKEN: the release gate passed the commit that first added waivers (a tag on an older "
                  "commit must be read at that commit)")
            return 2
        sha = git_text("rev-parse", "--verify", "-q", a.release_gate + "^{commit}").strip()
        if not sha:
            print(f"✗ RELEASE GATE COULDN'T CHECK: {a.release_gate} isn't a commit here")
            return 2
        text = subprocess.run(["git", "-C", str(REPO), "show", f"{sha}:{WAIVERS_REL}"], capture_output=True, text=True)
        if text.returncode != 0:
            print(f"✗ RELEASE GATE COULDN'T CHECK: commit {sha[:10]} has no {WAIVERS_REL}, so whether it has open "
                  f"waivers can't be told")
            return 2
        left = release_gate_findings(text.stdout)
        if left:
            print(f"✗ RELEASE GATE: commit {sha[:10]}'s {WAIVERS_REL} still has {len(left)} open waiver(s). Nothing "
                  f"goes to main or a tag until every waiver's task is done and its line removed (RULES-FOR-AGENTS §4):")
            for x in left:
                print(f"    line {x.line}: {x.text}")
            return 1
        print(f"✓ release gate: commit {sha[:10]} has no open waiver")
        return 0

    if a.commit_msg:
        g = next(x for x in GUARDS if x.name == "commit-message")
        broken = self_check(g)
        if broken:
            print("✗ GUARD BROKEN: " + "; ".join(broken))
            return 2
        o = g.scan(REPO, opts)
        ap_o = scan_commit_approval(opts)
        if o.couldnt or ap_o.couldnt:
            print(f"✗ commit-msg: couldn't check: {o.couldnt or ap_o.couldnt}")
            return 2
        for f in o.findings:
            if f.cat == "attribution-line":
                print(f"✗ commit message line {f.line}: {f.text}\n  → The Co-Authored-By trailer only: no 🤖 or "
                      f"'Generated with Claude Code' line.")
            else:
                print(f"✗ commit message line {f.line} [{f.cat}]: {f.text}\n  → Nothing private in a commit message "
                      f"(RULES-FOR-AGENTS §8): use documentation values (192.168.1.x, .example.lan) and say what a "
                      f"machine is ('the dev instance'), not its name.")
        for f in ap_o.findings:
            print(f"✗ {f.file}: {f.text}")
        if ap_o.findings:
            print("  → Agents never add that trailer: ask the controller, who adds it only after the owner approves "
                  "(RULES-FOR-AGENTS §9). Removing or narrowing a waiver needs nothing.")
        return 1 if (o.findings or ap_o.findings) else 0

    if a.history:
        broken = approval_canaries()
        if broken:
            print("✗ GUARD BROKEN: " + "; ".join(broken))
            return 2
        o = scan_history(a.history, opts)
        print(f"▸ the commits being pushed (private names, attribution, files that never go to GitHub, unapproved waivers, binary files): {o.coverage or ''}")
        if o.couldnt:
            print(f"    ✗ COULDN'T CHECK: {o.couldnt}")
            return 2
        for f in o.findings:
            print(f"    ✗ {f.file} [{f.cat}] {f.text}")
        if o.findings:
            print("    → Nothing private goes public, history included; no waiver grows without the owner: rewrite or fix those commits before pushing.")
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
        if g.local_only and a.public:  # CI only (checked above)
            print("    ! NOT RUN: --public (this clone has no local private files / rulebook / test data / family "
                  "runner). This is not a pass.")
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

    # A waiver must match exactly: fewer means the breach shrank or moved (update or remove it); more means
    # there is a new one like it (apply_waivers counts every match, so the extras show up here).
    judged = {n for n, st in summary if st in ("PASS", "FAIL")}
    stale = [w for w in waivers if w.guard in judged and w.matched != w.count]
    if stale:
        print("\n✗ STALE WAIVER(S) — a waiver that no longer matches exactly hides nothing and must go or be corrected:")
        for w in stale:
            print(f"    scripts/guard-waivers.txt line {w.lineno}: {w.guard} {w.file} [{w.breach}] says ×{w.count}, "
                  f"matched ×{w.matched}")
        worst = max(worst, 1)

    print("\nSummary: " + ", ".join(f"{n} {s}" for n, s in summary))
    not_run = [n for n, st in summary if st == "NOT RUN"]
    if worst == 0 and not_run:
        print(f"✓ every guard that ran passed; {len(not_run)} guard(s) NOT RUN ({', '.join(not_run)}), CI only"
              + (f" ({len(waivers)} waivers, listed at the top)" if waivers else ""))
    elif worst == 0:
        print("✓ every guard passed" + (f" ({len(waivers)} waivers, listed at the top)" if waivers else ""))
    elif worst == 1:
        print("✗ a guard found a breach of TENETS.md or RULES-FOR-AGENTS.md. Fix it; if the rule itself is being\n"
              "  redefined, that is the owner's decision, recorded in TENETS.md in the same change.")
    else:
        print("✗ a guard couldn't check, or is broken (exit 2). That is never a pass.")
    return worst


if __name__ == "__main__":
    sys.exit(main())
