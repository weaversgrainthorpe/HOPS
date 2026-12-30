"""Checks of packaging/install.ps1 that read its text. There is no PowerShell here, so nothing of it is run: that it works
is only shown on a Windows computer (run-install-ps1.ps1 runs it there). run-tests.sh starts this.

    check-install-ps1.py    prints PASS and FAIL lines, and ends with 0 when none failed

Each check is also given a script with a mistake that it must find (MISTAKES), so that none passes over nothing.
"""

import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]
PS1, SH = "packaging/install.ps1", "packaging/install.sh"
FILES = {
    name: (ROOT / name).read_bytes().decode("latin-1" if name == PS1 else "utf-8")
    for name in (PS1, SH, "backend/internal/api/helper_windows_common.ps1", "helper/internal/install/install.go",
                 "backend/cmd/hops/install.go",
                 ".github/workflows/release.yml", "scripts/build-rc.sh", "scripts/serve-rc.sh")
}
LONGEST_LINE = 135


def tokens(text):
    """The script in pieces: (kind, text, place), with the kinds comment, string and code. A string has its text as it is
    shown, but with its variables. It raises ValueError at a string or comment without an end."""
    out, i, code = [], 0, ""

    def end_code():
        nonlocal code
        if code:
            out.append(("code", code, i - len(code)))
            code = ""

    while i < len(text):
        c = text[i]
        if text.startswith(("@'\n", '@"\n'), i):
            end = text.index("\n" + text[i + 1] + "@", i)
            end_code()
            out.append(("string", text[i + 3:end], i))
            i = end + 3
        elif c == "#" and (i == 0 or text[i - 1] in " \n\t({;"):
            end_code()
            end = (text + "\n").index("\n", i)
            out.append(("comment", text[i:end], i))
            i = end
        elif c == "'" or c == '"':
            end_code()
            start, said, depth = i, "", 0
            i += 1
            while True:
                if i >= len(text):
                    raise ValueError("a string without an end")
                if c == '"' and text[i] == "`":
                    said += text[i + 1:i + 2]
                    i += 2
                elif c == '"' and (text.startswith("$(", i) or depth and text[i] in "()"):
                    depth += -1 if text[i] == ")" else 1
                    width = 2 if text[i] == "$" else 1
                    said += text[i:i + width]
                    i += width
                elif text[i] == c and not depth:
                    if text[i + 1:i + 2] != c:
                        break
                    said += c
                    i += 2
                else:
                    said += text[i]
                    i += 1
            i += 1
            out.append(("string", said, start))
        else:
            code += c
            i += 1
    end_code()
    return out


def code_of(text):
    """Only what is run, with "" for each string."""
    return "".join({"code": t, "string": '""', "comment": ""}[kind] for kind, t, _ in tokens(text))


def said_by(text):
    """Every text in it, those that are joined with + as 1."""
    out, joined = [], False
    for kind, t, _ in tokens(text):
        if kind == "string":
            out[-1:] = [out[-1] + t] if joined else out[-1:] + [t]
            joined = False
        elif kind == "code":
            joined = bool(out) and t.strip() == "+"
    return out


# ---- the checks. Each gives what is wrong ----


def plain_text(ps1, _):
    """only ASCII without a byte order mark, and no long lines"""
    for n, line in enumerate(ps1.split("\n"), 1):
        if not re.fullmatch(r"[ -~]*", line):
            yield f"line {n} has a character that isn't plain ASCII"
        if len(line) > LONGEST_LINE:
            yield f"line {n} has {len(line)} characters"
        if line != line.rstrip():
            yield f"line {n} ends with a space"


def all_or_nothing(ps1, _):
    """a script that was cut off anywhere can't be read by PowerShell, so nothing of it is run"""
    open_brackets, pairs = [], {")": "(", "}": "{", "]": "["}
    ended = started = False
    for kind, t, place in tokens(ps1):
        if kind == "string" and not open_brackets:
            yield "a string is outside the outermost brackets"
        if kind != "code":
            continue
        for n, c in enumerate(t):
            if ended and c.strip():
                yield f"there is something after the last bracket: {t[n:n + 30].strip()}"
                return
            if c in "({[":
                started = started or c == "{"
                open_brackets.append(c)
            elif c in pairs:
                if not open_brackets or open_brackets.pop() != pairs[c]:
                    yield f"brackets don't match, before: {ps1[place + n:place + n + 40]!r}"
                    return
                ended = started and not open_brackets
    if not ended:
        yield "the outermost bracket isn't closed"
    if not code_of(ps1).lstrip().startswith("if ($true) {"):
        yield "it doesn't begin with the outermost bracket"


def nothing_hidden(ps1, _):
    """nothing that security software takes for a hidden or a disguised program"""
    for never in ("Start-Process", "RunAs", "EncodedCommand", "Base64", "ExecutionPolicy", "WindowStyle", "powershell.exe",
                  "Invoke-Expression", "GetTempPath", "$env:TEMP", "$env:SystemRoot", "WebClient", "DownloadString",
                  "MpPreference", "Unblock-File", "Add-Type"):
        if never.lower() in ps1.lower():
            yield f"it uses {never}"
    if re.search(r"\biex\b|scriptblock", code_of(ps1), re.I):
        yield "it runs a text as a script"


def for_5_1(ps1, _):
    """it can be read by Windows PowerShell 5.1, and doesn't touch PowerShell's own variables"""
    code = code_of(ps1)
    for newer in ("??", "?.", "&&", "||", " ? "):
        if newer in code:
            yield f"Windows PowerShell 5.1 doesn't know {newer}"
    own = "args|error|event|foreach|home|host|input|matches|myinvocation|pid|profile|pwd|sender|switch|this|true|false|null"
    for m in re.finditer(rf"\$({own})\s*(?:[-+*]?=(?!=))|\]\s*\$({own})\b(?=\s*[,)=])|foreach \(\$({own}) in", code, re.I):
        yield f"it sets PowerShell's own variable: {m[0]}"
    for kind, t, _ in tokens(ps1):
        for m in re.finditer(r"\$(\w+):", t):
            if kind != "comment" and m[1].lower() not in ("env", "global"):
                yield f"PowerShell reads {m[0]} as a variable of a drive; it must be ${{{m[1]}}}:"


def the_window_stays(ps1, _):
    """it never closes the person's window, and the exit code is that of hops install"""
    code = code_of(ps1)
    if len(re.findall(r"\bexit\b", code, re.I)) != 1 or not re.search(
            r'if \(\$MyInvocation\.MyCommand\.Name -eq ""\) \{ exit \$LASTEXITCODE \}\n\}\s*$', code):
        yield "exit is used elsewhere than on its last line, for a file named install.ps1"
    for wanted in ("$global:LASTEXITCODE = $state.Code", "$state.Code = $LASTEXITCODE"):
        if code.count(wanted) != 1:
            yield f"it hasn't got 1 time: {wanted}"


def straight_in_the_window(ps1, _):
    """hops install runs straight in the window: through a pipe, PowerShell would kill it at Ctrl+C"""
    lines = [line.strip() for line in code_of(ps1).split("\n") if re.search(r"&\s*\$program", line)]
    if lines != ["& $program install @typed"]:
        yield f"the program is started with: {lines}"
    if ps1.count("& $program") != 2 or '"$(& $program --version 2>$null)".Trim()' not in ps1:
        yield "it isn't started 2 times, for its version and for the install"


def in_order(ps1, _):
    """each step comes after the one that it needs"""
    at = 0
    main = ps1.index("    try {\n        # ---- the options")
    for step in ("GetUnresolvedProviderPathFromPSPath($value)", "if ($old) {", "ISE Host'", "::Administrator)", "$env:PROCESSOR_ARCHITEW6432", "$folder = New-HopsFolder",
                 "::Tls12", "Get-File 'SHA256SUMS'", "if (-not $listed) {", "Get-File $file", "Get-FileHash", "if ($got -ne $listed) {",
                 "Select-String", "if (-not $installs) {", "$ErrorActionPreference = 'Continue'", "& $program --version",
                 "$has -cne $version", "& $program install @typed", "} finally {", "Remove-HopsFolder $folder"):
        found = ps1.find(step, main + at)
        if found < 0:
            yield f"this is missing, or too early: {step}"
            return
        at = found - main


def private_folder(ps1, files):
    """the folder for the download is made as the HOPS helper's, which only administrators can change"""
    def body(text, name):
        m = re.search(rf"function {name} \{{(.*?)\n    \$dir\n\}}", text, re.S)
        return re.sub(r"\s+", "", m[1]) if m else None
    ours = body(re.sub(r"(?m)^    ", "", ps1), "New-HopsFolder")
    theirs = body(files["backend/internal/api/helper_windows_common.ps1"], "New-HopsHelperFolder")
    if not ours or not theirs or ours.replace("hops-download-", "hops-helper-") != theirs:
        yield "New-HopsFolder isn't New-HopsHelperFolder of helper_windows_common.ps1"


def same_versions(ps1, files):
    """a version is read, and an older one refused, by the same rule as in install.sh"""
    sh = files[SH]
    rule = re.search(r"value =~ (\^v\?\S+\$) \]\]", sh)[1]
    if f"$value -cmatch '{rule}'" not in ps1:
        yield f"it doesn't read a version with install.sh's {rule}"
        return
    limit_sh = re.search(r"\[1\]} < (\d+) \|\| \(10#\$\{BASH_REMATCH\[1\]} == (\d+) && 10#\$\{BASH_REMATCH\[2\]} < (\d+)\)", sh)
    limit_ps1 = re.search(r"\$old = \[int\]\$Matches\[1\] -lt (\d+) -or \(\[int\]\$Matches\[1\] -eq (\d+) -and "
                          r"\[int\]\$Matches\[2\] -lt (\d+)\)", ps1)
    if not limit_sh or not limit_ps1:
        yield "the oldest version isn't found in both"
        return
    for version, want in (("3.1.0", "old"), ("v2.2.1", "old"), ("3.0.0-rc1", "old"), ("03.01.9", "old"), ("3.2.0", "new"),
                          ("v3.2.0-rc1", "new"), ("3.10.0", "new"), ("4.0.0", "new"), ("3.2", "no"), ("latest", "no"), ("V3.2.0", "no")):
        for name, limit in ((SH, limit_sh), (PS1, limit_ps1)):
            m, (a, b, c) = re.search(rule, version), map(int, limit.groups())
            got = "no" if not m else "old" if int(m[1]) < a or (int(m[1]) == b and int(m[2]) < c) else "new"
            if got != want:
                yield f"{name} takes {version} for {got}, not {want}"


# What it says, in install.sh too: --url there is -Url here.
IN_BOTH = (
    "This command only installs HOPS 3.2.0 and newer, not HOPS $version. Nothing was downloaded or changed.",
    "The steps for HOPS $version are in the guide of that version:",
    "The address after --url starts with http://, so nothing proves who sends the files. The check only shows that they "
    "arrive undamaged. Use such an address only on a network of your own.",
    "for this computer from $from. This can take a few minutes.",
    "The download from $from was cut off halfway, so what came wasn't used. Nothing was changed.",
    "GitHub has no HOPS $version. Nothing was changed. The versions that it has are listed here:",
    "Run the command again with one of those after --version, or without --version for the newest.",
    "$name at $from. Nothing was changed.",
    "The address after --url must be of a folder that holds SHA256SUMS and $file. Check it, then run the command again with "
    "the right one.",
    "for this HOPS. Nothing was changed.",
    "The list of checksums that came from GitHub (SHA256SUMS) doesn't have $file in it, so that can't be checked. It wasn't "
    "downloaded, and nothing was changed.",
    "Something on your network may have answered in its place. Run the same command again, or try another network. If it still "
    "says this, please tell us:",
    "The file SHA256SUMS at $from doesn't have $file in it, so that can't be checked. It wasn't downloaded, and nothing was "
    "changed.",
    "The file $file arrived damaged: it isn't the one in the list at $from (SHA256SUMS). HOPS wasn't started, and nothing was "
    "changed.",
    "What came from $from is a HOPS older than 3.2.0, or it isn't HOPS. It wasn't started, and nothing was changed.",
    "This command only installs HOPS 3.2.0 and newer. Choose one of those from this list:",
    "It wasn't installed, and nothing was changed.",
    "Stopped. Nothing was changed.",
    "Nothing was downloaded or changed.",
)
ONLY_HERE = (
    "This command needs PowerShell opened as administrator, and this one isn't. Nothing was changed. $open It is:",
    "This command can't be used in Windows PowerShell ISE, where HOPS can't ask you anything. Nothing was changed. $open It is:",
    "This computer runs a 32-bit Windows, and HOPS needs a 64-bit one. Nothing was changed.",
    "Couldn't reach $from, so HOPS wasn't downloaded. Nothing was changed. The address that was tried is:",
    "$from answered, but didn't give the file $name, so HOPS wasn't downloaded. Nothing was changed.",
    "The disk that Windows is on is full, so HOPS can't be installed. Nothing was changed.",
    "The file $file was downloaded, but it is gone or can't be opened, so HOPS wasn't started. Nothing was changed. This "
    "computer's security software may have removed it.",
    "The HOPS that was downloaded, $file, can't be started on this computer. Nothing was changed.",
    "HOPS was stopped before it had finished, and not by you or by HOPS itself.",
    "$needs, and this window has no drive ${drive}: for \"$(Get-Shown $value)\". Check the letter of the drive. PowerShell opened as "
    "administrator doesn't see the network drives that you connected yourself.",
)


def the_words(ps1, files):
    """each message is there, with the words of install.sh where that has it, and says what was changed"""
    here = [t.replace("$Name", "$name") for t in said_by(ps1)]
    there = files[SH]
    for words in IN_BOTH:
        if words not in there:
            yield f"install.sh doesn't say: {words}"
        words = re.sub(r"--([a-z])([a-z]+)", lambda m: "-" + m[1].upper() + m[2], words)
        if not any(words in t for t in here):
            yield f"it doesn't say: {words}"
    for words in ONLY_HERE:
        if not any(words in t for t in here):
            yield f"it doesn't say: {words}"
    how = re.search(r"adminHowText\s*= `([^`]+)`", files["helper/internal/install/install.go"])[1]
    if how not in here:
        yield f"it doesn't say how to open PowerShell as administrator in the words of the HOPS helper: {how}"
    calls = re.findall(r"Stop-Hops ([^\n]*(?:\n(?=\s+['\"(])[^\n]*)*)", ps1)
    calls = [c for c in calls if not c.startswith("$")]
    if len(calls) < 15:
        yield f"only {len(calls)} messages were found"
    for call in calls:
        if not re.search(r"nothing was (downloaded or )?changed", " ".join(said_by(call)), re.I):
            yield f"it doesn't say that nothing was changed: {call[:80]}"


def an_older_windows(ps1, _):
    """what it says of a HOPS that can't be started goes by the version of Windows"""
    # Older than 10: that HOPS needs 10 or 11. Otherwise, and when the version can't be read: that security software may
    # have stopped it.
    said = ("The HOPS that was downloaded, $file, can't be started on this computer. Nothing was changed.",
            "HOPS needs Windows 10 or Windows 11. To see which one this computer has, press the Windows key and R together, type "
            "winver and press Enter. If it is older, install HOPS on another computer.",
            "If it is Windows 10 or Windows 11, please tell us, with what that shows:", "  $issues")
    usual = ("The HOPS that was downloaded, $file, can't be started on this computer. Nothing was changed. This computer's "
             "security software may have stopped it: its notifications say so.",
             "If they say nothing, please tell us, with what this computer shows under Start, Settings, System, About as "
             '"System type", "Edition" and "Version":', "  $issues")
    m = re.search(r"\n( +)\$cantStart = (.*?)\n\1\$windows = \$null\n\1try \{ \$windows = \[Environment\]::OSVersion\.Version \} "
                  r"catch \{ \$windows = \$null \}[^\n]*\n\1if \(\$windows -and \$windows\.Major -lt 10\) \{\n +\$cantStart = (.*?)\n\1\}\n",
                  ps1, re.S)
    if not m:
        yield "it doesn't choose what it says by the version of Windows, with the usual words first"
        return
    if ps1.count("$cantStart = ") != 2 or ps1.count("Stop-Hops $cantStart") != 2 or m.end() > ps1.index("Stop-Hops $cantStart"):
        yield "what it says is set elsewhere too, or after it was said"
    for what, got, want in (("on Windows 10 and 11", m[2], usual), ("on an older Windows", m[3], said)):
        if tuple(said_by(got)) != want:
            yield f"{what} it says: {said_by(got)}"


def same_options(ps1, files):
    """it has every option of install.sh, and explains each"""
    options = re.findall(r"^  --([a-z]+) ", files[SH], re.M)
    if len(options) < 6:
        yield f"only {options} were found in install.sh"
    here = next((t for t in said_by(ps1) if t.startswith("Usage")), "")
    for name in options:
        if f"\n  -{name.capitalize()}" not in here:
            yield f"its help hasn't got -{name.capitalize()}"
        if name not in ("yes", "help") and not re.search(rf"\$needed = @\{{.*\b{name} = '", ps1):
            yield f"it doesn't read -{name.capitalize()}"


def yes_only_when_typed(ps1, _):
    """-Yes=no asks, as without -Yes, and -Yes with anything else after it is refused"""
    # What is done with a word, in the order of the script, up to where the option --yes is given to hops install.
    m = re.search(r"\$option, \$value = \$word -split '\[:=\]', 2\n(.*?)\$typed \+= '--yes'\n", ps1, re.S)
    if not m or ps1.count("'--yes'") != 1:
        yield "it isn't found where --yes is given to hops install, 1 time"
        return
    at = 0
    for what, step in (("goes on without --yes for no, false and 0", "if ($name -eq 'yes' -and $value -match '^(no|false|0)$') { continue }"),
                       ("only then keeps it for the line to type", '$again += " $option"'),
                       ("refuses anything else after it", 'if ($word -ne $option) { Stop-Mistyped "`"$option`" is typed by itself, without anything after it." }')):
        at = m[1].find(step, at)
        if at < 0:
            yield f"it never {what}"
            return


def a_script_of_your_own(ps1, files):
    """its help says that a script of your own needs -Yes, in the words of hops install"""
    here = " ".join(next((t for t in said_by(ps1) if t.startswith("Usage")), "").split())
    there = re.search(r"\nFrom (Task Scheduler, or [^,]*), add --yes \(with install\.ps1: -Yes\):\n(otherwise [^`]*)`",
                      files["backend/cmd/hops/install.go"])
    if not there:
        yield "hops install's own help doesn't say it any more"
        return
    words = f"In a script of your own, {there[1]}, add -Yes: {there[2]}"
    if words not in here:
        yield f"it doesn't say: {words}"
    if "can't ask, as in a script of your own" in here:
        yield "it says that it goes ahead in a script of your own, where it waits for an answer"


def same_program(ps1, files):
    """it knows a HOPS that installs itself by the same line as install.sh"""
    line = re.search(r'^INSTALLS_ITSELF="(.*)"$', files[SH], re.M)[1]
    if f"$installsItself = '{line}'" not in ps1:
        yield f"it doesn't look for: {line}"


def in_the_release(_, files):
    """it is in the release and in a test copy, and in the SHA256SUMS of both"""
    for name, copy, sums in ((".github/workflows/release.yml", "cp packaging/install.ps1 packages/install.ps1", "sha256sum hops-* install.sh install.ps1 >"),
                             ("scripts/build-rc.sh", 'cp packaging/install.ps1 "$out/install.ps1"', "sha256sum hops-* install.sh install.ps1 BUILD-INFO >")):
        for wanted in (copy, sums):
            if wanted not in files[name]:
                yield f"{name} hasn't got: {wanted}"
    if "/install.ps1))) -Url http://$ip:$port -Version $version" not in files["scripts/serve-rc.sh"]:
        yield "scripts/serve-rc.sh doesn't show the line for Windows"


CHECKS = (plain_text, all_or_nothing, nothing_hidden, for_5_1, the_window_stays, straight_in_the_window, in_order,
          private_folder, same_versions, the_words, an_older_windows, same_options, yes_only_when_typed,
          a_script_of_your_own, same_program, in_the_release)

# A mistake for each check: what is replaced in install.ps1 (or in the file that is named), and by what.
MISTAKES = (
    (plain_text, "Protection history", "Protection \xe2\x80\xba history"),
    (all_or_nothing, "\nInstall-Hops $args\n", "\n}\nInstall-Hops $args\nif ($true) {\n"),
    (all_or_nothing, "if ($true) { # Every", "# Every"),
    (nothing_hidden, "& $program install @typed", "Start-Process $program"),
    (nothing_hidden, "Install-Hops $args", "irm $url | iex"),
    (for_5_1, "$value = $next", "$host = $next"),
    (for_5_1, "function Get-Shown([string]$Text)", "function Get-Shown([string]$Host)"),
    (for_5_1, "${check}: open", "$check: open"),
    (the_window_stays, "throw 'This HOPS command has ended.' #", "exit 1 #"),
    (the_window_stays, "$state.Code = $LASTEXITCODE", "$state.Code = 0"),
    (straight_in_the_window, "& $program install @typed", "& $program install @typed 2>&1 | Write-Host"),
    (in_order, "if ($got -ne $listed) {", "if ($false) {"),
    (private_folder, "$sec.SetAccessRuleProtection($true, $false)", "$sec.SetAccessRuleProtection($false, $true)"),
    (same_versions, "[int]$Matches[2] -lt 2", "[int]$Matches[2] -lt 1"),
    (the_words, "arrived damaged", "is damaged"),
    (the_words, "for this HOPS. Nothing was changed.", "for this HOPS."),
    (an_older_windows, "$windows.Major -lt 10", "$windows.Major -lt 11"),
    (an_older_windows, "if ($windows -and $windows.Major", "if ($windows.Major"),
    (an_older_windows, "type winver", "type ver"),
    (same_options, "port = 'a number'", "ports = 'a number'"),
    (yes_only_when_typed, "-match '^(no|false|0)$'", "-match '^(no|false)$'"),
    (yes_only_when_typed, "if ($word -ne $option) { Stop", "if ($false) { Stop"),
    (a_script_of_your_own, "otherwise it waits", "otherwise it stops"),
    (same_program, "'hops install [options]'", "'hops install'"),
    (in_the_release, ".github/workflows/release.yml", "install.sh install.ps1 >", "install.sh >"),
)


def main():
    failed = 0
    for check in CHECKS:
        problems = list(check(FILES[PS1], FILES))
        for made, *where, old, new in MISTAKES:
            if made is check:
                name = where[0] if where else PS1
                files = dict(FILES, **{name: FILES[name].replace(old, new)})
                try:
                    found = files != FILES and list(check(files[PS1], files))
                except ValueError as err:
                    found = [str(err)]
                if not found:
                    problems.append(f"this check doesn't find a mistake that it must find: {new.strip()}")
        if not any(m[0] is check for m in MISTAKES):
            problems.append("no mistake is written for this check, so it isn't known to find one")
        failed += bool(problems)
        print(f"{'FAIL' if problems else 'PASS'}: install.ps1: {check.__doc__}")
        for p in problems:
            print("    " + p)
    return 1 if failed else 0


sys.exit(main())
