# Runs packaging/install.ps1 on a Windows computer, in the ways that change nothing on it:
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File packaging\test\run-install-ps1.ps1
#
# It needs a PowerShell opened as administrator, as install.ps1 itself does. It prints a PASS or FAIL line for each
# check, and ends with 0 when none failed. check-install-ps1.py beside it only reads the script's text; this runs it.
#
# What is run: the script through PowerShell's own reader, its help, options that aren't right, a version that is too
# old, and downloads that must be refused (nothing there, a list without the program, a program that isn't there, a
# damaged program, one that isn't HOPS, a server that can't be reached). Each of those ends before any HOPS program is
# started, so nothing is installed, and a HOPS that is on this computer is left as it is: the last check looks at that.
# The downloads come from a small web server that this script starts on this computer only (127.0.0.1), with made-up
# files. An install that goes through is not tried here: that takes a real HOPS program, and is done by hand.
#
# It runs in Windows PowerShell 5.1, and in PowerShell 7 too when that is on this computer (-NeedPwsh: it has to be).
param(
    [switch]$NeedPwsh,
    # For this script itself: serve this folder on this port, until stopped.
    [string]$ServeFolder = '',
    [int]$ServePort = 0
)
$ErrorActionPreference = 'Stop'

# ---- the web server (this script, started once more by itself) ----

if ($ServeFolder) {
    $root = [IO.Path]::GetFullPath($ServeFolder)
    $listener = New-Object Net.HttpListener
    $listener.Prefixes.Add("http://127.0.0.1:$ServePort/")
    $listener.Start()
    while ($true) {
        $context = $listener.GetContext()
        try {
            $asked = [Uri]::UnescapeDataString($context.Request.Url.AbsolutePath).TrimStart('/')
            $full = [IO.Path]::GetFullPath((Join-Path $root $asked))
            if ($asked -and $full.StartsWith($root + '\') -and (Test-Path -LiteralPath $full -PathType Leaf)) {
                $bytes = [IO.File]::ReadAllBytes($full)
                $context.Response.StatusCode = 200
                $context.Response.ContentType = 'application/octet-stream' # as GitHub sends a release's files
                $context.Response.ContentLength64 = $bytes.Length
                $context.Response.OutputStream.Write($bytes, 0, $bytes.Length)
            } else {
                $context.Response.StatusCode = 404
            }
        } catch {
            # The other side went away: the next one is served.
        } finally {
            try { $context.Response.Close() } catch { }
        }
    }
}

# ---- the checks ----

$script:passed = 0
$script:failed = 0
function Write-Pass([string]$What) { $script:passed++; Write-Host "PASS $What" }
function Write-Fail([string]$What, [string]$Why) {
    $script:failed++
    Write-Host "FAIL ${What}: $Why"
}

# What is wrong with an end (its exit code and what it showed), as a list of sentences: none when it is as wanted.
# What was shown is compared with its line breaks taken out, as install.ps1 breaks its lines at 90 characters.
function Get-Wrong([int]$Code, [string]$Shown, [int]$WantCode, [string[]]$WantTexts, [string[]]$NeverTexts) {
    $wrong = @()
    $flat = ($Shown -replace '\s+', ' ').Trim()
    if ($Code -ne $WantCode) { $wrong += "its exit code was $Code, not $WantCode" }
    foreach ($text in $WantTexts) {
        if ($flat.IndexOf($text, [StringComparison]::Ordinal) -lt 0) { $wrong += "it didn't show `"$text`"" }
    }
    foreach ($text in $NeverTexts) {
        if ($flat.IndexOf($text, [StringComparison]::Ordinal) -ge 0) { $wrong += "it showed `"$text`"" }
    }
    if ($wrong.Count -gt 0) { $wrong += "what it showed: $flat" }
    $wrong
}

# Starts a program with these words after it, waits for it, and gives its exit code and all that it wrote.
function Invoke-Program([string]$Program, [string[]]$Words) {
    $quoted = foreach ($word in $Words) { if ($word -match '[\s;&()]') { '"' + $word + '"' } else { $word } }
    $start = New-Object Diagnostics.ProcessStartInfo
    $start.FileName = $Program
    $start.Arguments = $quoted -join ' '
    $start.UseShellExecute = $false
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.CreateNoWindow = $true
    $process = [Diagnostics.Process]::Start($start)
    $out = $process.StandardOutput.ReadToEndAsync()
    $err = $process.StandardError.ReadToEndAsync()
    if (-not $process.WaitForExit(180000)) {
        try { $process.Kill() } catch { }
        return @{ Code = -1; Shown = "(it didn't end within 3 minutes, and was stopped) " + $out.Result + $err.Result }
    }
    $process.WaitForExit()
    @{ Code = $process.ExitCode; Shown = $out.Result + $err.Result }
}

# What of a HOPS is on this computer now, in one line: the last check wants it to be the same at the end.
function Get-HopsHere {
    $service = 'no service'
    $found = Get-Service -Name 'HOPSServer' -ErrorAction SilentlyContinue
    if ($found) { $service = "service $($found.Status)" }
    $program = 'no program'
    $path = Join-Path $env:ProgramFiles 'HOPS\hops.exe'
    if (Test-Path -LiteralPath $path) {
        $item = Get-Item -LiteralPath $path
        $program = "program of $($item.Length) bytes from $($item.LastWriteTimeUtc.ToString('o'))"
    }
    $data = 'no data folder'
    if (Test-Path -LiteralPath (Join-Path $env:ProgramData 'HOPS')) { $data = 'a data folder' }
    "$service, $program, $data"
}

function Get-DownloadFolders {
    $temp = Join-Path ([Environment]::GetFolderPath('Windows')) 'Temp'
    @(Get-ChildItem -LiteralPath $temp -Directory -Filter 'hops-download-*' -ErrorAction SilentlyContinue |
        ForEach-Object { $_.Name }) -join ','
}

function Get-Sha256([byte[]]$Bytes) {
    $sha = [Security.Cryptography.SHA256]::Create()
    try { ([BitConverter]::ToString($sha.ComputeHash($Bytes))).Replace('-', '').ToLowerInvariant() } finally { $sha.Dispose() }
}

function Get-FreePort {
    $probe = New-Object Net.Sockets.TcpListener([Net.IPAddress]::Loopback, 0)
    $probe.Start()
    try { $probe.LocalEndpoint.Port } finally { $probe.Stop() }
}

$installScript = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..\install.ps1'))
$programName = 'hops-windows-amd64.exe'

# The checks find a mistake at all: one that passes over anything would show nothing.
$wrong = @(Get-Wrong 1 'Nothing was changed.' 0 @('There is no such text') @('Nothing was'))
if ($wrong.Count -eq 4) {
    Write-Pass 'the checks find a wrong exit code, a text that is missing and one that should not be there'
} else {
    Write-Fail 'the checks find a mistake' "a wrong end gave $($wrong.Count) sentences, not 4"
}

$me = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $me.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Write-Fail 'this PowerShell is opened as administrator' ('it is not, and install.ps1 goes no further than its ' +
        'options without that, so the downloads were not tried. Open PowerShell as administrator and run this again')
    Write-Host "$($script:passed) passed, $($script:failed) failed"
    exit 1
}

# PowerShell's own reader takes the script without a mistake.
$tokens = $null
$mistakes = $null
[Management.Automation.Language.Parser]::ParseFile($installScript, [ref]$tokens, [ref]$mistakes) | Out-Null
if ($mistakes.Count -eq 0) {
    Write-Pass "PowerShell $($PSVersionTable.PSVersion) reads install.ps1 without a mistake"
} else {
    Write-Fail 'PowerShell reads install.ps1 without a mistake' (($mistakes | ForEach-Object {
        "line $($_.Extent.StartLineNumber): $($_.Message)" }) -join '; ')
}

$shells = @(@{ Name = 'Windows PowerShell'; Path = (Join-Path $PSHOME 'powershell.exe') })
if ($PSVersionTable['PSEdition'] -eq 'Core') {
    $shells = @(@{ Name = 'Windows PowerShell'; Path = (Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe') })
}
$pwsh = Get-Command -Name 'pwsh.exe' -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
if ($pwsh) {
    $shells += @{ Name = 'PowerShell 7'; Path = $pwsh.Source }
} elseif ($NeedPwsh) {
    Write-Fail 'PowerShell 7 is on this computer' 'pwsh.exe was not found, so install.ps1 was not tried in it'
} else {
    Write-Host 'PowerShell 7 (pwsh.exe) is not on this computer, so install.ps1 is tried in Windows PowerShell only.'
}

$before = Get-HopsHere
$foldersBefore = Get-DownloadFolders
$site = Join-Path ([IO.Path]::GetTempPath()) ('hops-check-' + [guid]::NewGuid().ToString('N'))
$server = $null
try {
    # The made-up files. A list has the checksum of each file in it, as SHA256SUMS of a release has.
    $text = [Text.Encoding]::ASCII
    $list = { param($Sum, $Name) $text.GetBytes("$Sum  $Name`n") }
    New-Item -ItemType Directory -Path $site | Out-Null
    Copy-Item -LiteralPath $installScript -Destination (Join-Path $site 'install.ps1')
    foreach ($folder in 'nothing', 'not-listed', 'no-program', 'damaged', 'not-hops') {
        New-Item -ItemType Directory -Path (Join-Path $site $folder) | Out-Null
    }
    $other = $text.GetBytes('a made-up program for another computer')
    [IO.File]::WriteAllBytes((Join-Path $site 'not-listed\SHA256SUMS'), (& $list (Get-Sha256 $other) 'hops-linux-amd64'))
    $made = $text.GetBytes('a made-up file, and not a program')
    [IO.File]::WriteAllBytes((Join-Path $site 'no-program\SHA256SUMS'), (& $list (Get-Sha256 $made) $programName))
    [IO.File]::WriteAllBytes((Join-Path $site 'damaged\SHA256SUMS'), (& $list (Get-Sha256 $made) $programName))
    [IO.File]::WriteAllBytes((Join-Path $site "damaged\$programName"), $text.GetBytes('this file was changed on its way'))
    [IO.File]::WriteAllBytes((Join-Path $site 'not-hops\SHA256SUMS'), (& $list (Get-Sha256 $made) $programName))
    [IO.File]::WriteAllBytes((Join-Path $site "not-hops\$programName"), $made)

    $port = Get-FreePort
    $closed = Get-FreePort # nothing listens there
    $web = "http://127.0.0.1:$port"
    $server = Start-Process -FilePath $shells[0].Path -WindowStyle Hidden -PassThru -ArgumentList @(
        '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', "`"$PSCommandPath`"", '-ServeFolder', "`"$site`"",
        '-ServePort', "$port")
    $up = $false
    for ($try = 0; $try -lt 60 -and -not $up; $try++) {
        try {
            Invoke-WebRequest -UseBasicParsing -TimeoutSec 5 -Uri "$web/install.ps1" | Out-Null
            $up = $true
        } catch {
            Start-Sleep -Milliseconds 250
        }
    }
    if (-not $up) { throw "the web server for the made-up files didn't start on $web" }

    $usage = 'Usage, in PowerShell opened as administrator:'
    $unchanged = 'Nothing was changed.'
    $drives = [IO.DriveInfo]::GetDrives() | ForEach-Object { $_.Name.Substring(0, 1) }
    $noDrive = 'QRSTUVWXYZ'.ToCharArray() | ForEach-Object { "$_" } | Where-Object { $drives -notcontains $_ } | Select-Object -First 1
    $cases = @(
        @{ What = '-Help shows the help and does nothing'; Words = @('-Help'); Code = 0
            Shown = @($usage, '-Url <address>'); Never = @('Downloading') },
        @{ What = '--help does the same'; Words = @('--help'); Code = 0; Shown = @($usage); Never = @('Downloading') },
        @{ What = 'an option that does not exist is refused'; Words = @('-Nonsense'); Code = 2
            Shown = @('There is no option "-Nonsense". Nothing was downloaded or changed.', $usage); Never = @('Downloading') },
        @{ What = 'a word that is not an option is refused'; Words = @('nonsense'); Code = 2
            Shown = @('"nonsense" isn''t an option. Nothing was downloaded or changed.', $usage); Never = @('Downloading') },
        @{ What = '-Yes with a value that is not one is refused'; Words = @('--yes=perhaps'); Code = 2
            Shown = @('"--yes" is typed by itself, without anything after it. Nothing was downloaded or changed.', $usage)
            Never = @('Downloading') },
        # Whether it then asks shows only in an install that goes through, which is not tried here.
        @{ What = '--yes=no is as no option, and is not refused'; Words = @('--yes=no', '-Url', "$web/nothing"); Code = 1
            Shown = @("There is no file SHA256SUMS at `"$web/nothing`". $unchanged"); Never = @('typed by itself') },
        @{ What = 'a version that is not one is refused'; Words = @('-Version', 'newest'); Code = 2
            Shown = @('"-Version" needs a version after it, such as 3.2.0, not "newest". Nothing was downloaded or changed.')
            Never = @('Downloading') },
        @{ What = 'a folder on a drive that is not there is refused'; Words = @('-From', "${noDrive}:\hops\data"); Code = 2
            Shown = @("`"-From`" needs a folder after it, and this window has no drive ${noDrive}: for `"${noDrive}:\hops\data`".",
                'Nothing was downloaded or changed.'); Never = @('Downloading', 'Run the same command again') },
        @{ What = 'an address that is not one is refused'; Words = @('-Url', 'ftp://192.0.2.1/hops'); Code = 2
            Shown = @('"-Url" needs an address after it that starts with https:// or http://, not "ftp://192.0.2.1/hops".')
            Never = @('Downloading') },
        @{ What = 'a version older than 3.2.0 is refused'; Words = @('-Version', '3.1.0'); Code = 1
            Shown = @('This command only installs HOPS 3.2.0 and newer, not HOPS 3.1.0. Nothing was downloaded or changed.',
                'https://github.com/weaversgrainthorpe/HOPS/blob/v3.1.0/DEPLOY.md'); Never = @('Downloading') },
        @{ What = 'a folder with nothing to download is refused'; Words = @('-Url', "$web/nothing"); Code = 1
            Shown = @("There is no file SHA256SUMS at `"$web/nothing`". $unchanged") },
        @{ What = 'a list without the program for Windows is refused'; Words = @('-Url', "$web/not-listed"); Code = 1
            Shown = @("The file SHA256SUMS at `"$web/not-listed`" doesn't have $programName in it",
                'It wasn''t downloaded, and nothing was changed.') },
        @{ What = 'a program that is in the list but not there is refused'; Words = @('-Url', "$web/no-program"); Code = 1
            Shown = @("There is no file $programName at `"$web/no-program`". $unchanged") },
        @{ What = 'a damaged download is refused'; Words = @('-Url', "$web/damaged"); Code = 1
            Shown = @("The file $programName arrived damaged: it isn't the one in the list at `"$web/damaged`" (SHA256SUMS).",
                'HOPS wasn''t started, and nothing was changed.') },
        @{ What = 'a download that is not HOPS is refused, and not started'; Words = @('-Url', "$web/not-hops"); Code = 1
            Shown = @("What came from `"$web/not-hops`" is a HOPS older than 3.2.0, or it isn't HOPS.",
                'It wasn''t started, and nothing was changed.') },
        @{ What = 'a web server that can''t be reached is said'; Words = @('-Url', "http://127.0.0.1:$closed"); Code = 1
            Shown = @("Couldn't reach `"http://127.0.0.1:$closed`", so HOPS wasn't downloaded. $unchanged") }
    )
    foreach ($shell in $shells) {
        foreach ($case in $cases) {
            $what = "$($shell.Name): $($case.What)"
            $never = @()
            if ($case.ContainsKey('Never')) { $never = $case.Never }
            $end = Invoke-Program $shell.Path (@('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $installScript) + $case.Words)
            $wrong = @(Get-Wrong $end.Code $end.Shown $case.Code $case.Shown $never)
            $left = Get-DownloadFolders
            if ($left -ne $foldersBefore) { $wrong += "a download folder was left in Windows' Temp folder: $left" }
            if ($wrong.Count -eq 0) { Write-Pass $what } else { Write-Fail $what ($wrong -join '; ') }
        }
        # As the guide has it typed: the script comes from the web server and is run from what came, with an option.
        $what = "$($shell.Name): the command as the guide has it, with the script from a web server, refuses a damaged download"
        $line = "& ([scriptblock]::Create((irm $web/install.ps1))) -Url $web/damaged; exit `$LASTEXITCODE"
        $end = Invoke-Program $shell.Path @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-Command', $line)
        $wrong = @(Get-Wrong $end.Code $end.Shown 1 @("The file $programName arrived damaged", 'nothing was changed.') @())
        if ($wrong.Count -eq 0) { Write-Pass $what } else { Write-Fail $what ($wrong -join '; ') }
    }
} catch {
    Write-Fail 'the checks came to their end' "they stopped: $($_.Exception.Message)"
} finally {
    if ($server) { try { Stop-Process -Id $server.Id -Force -ErrorAction Stop } catch { } }
    if (Test-Path -LiteralPath $site) { Remove-Item -LiteralPath $site -Recurse -Force -ErrorAction SilentlyContinue }
}

$after = Get-HopsHere
if ($after -eq $before) {
    Write-Pass "a HOPS on this computer is as it was ($after)"
} else {
    Write-Fail 'a HOPS on this computer is as it was' "before: $before; after: $after"
}
$left = Get-DownloadFolders
if ($left -eq $foldersBefore) {
    Write-Pass 'no download folder is left in Windows'' Temp folder'
} else {
    Write-Fail 'no download folder is left in Windows'' Temp folder' "there now: $left"
}

Write-Host "$($script:passed) passed, $($script:failed) failed"
if ($script:failed -gt 0 -or $script:passed -eq 0) { exit 1 }
exit 0
