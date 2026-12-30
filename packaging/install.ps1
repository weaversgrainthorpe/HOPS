# HOPS installer and upgrader for Windows: https://github.com/weaversgrainthorpe/HOPS
#
#   irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1 | iex
#
# Typed in a PowerShell opened as administrator. With options, which can't follow "| iex":
#
#   & ([scriptblock]::Create((irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1))) -Yes
#
# This script only downloads the HOPS program for this computer, checks it and runs it: hops install, with the options
# that were given to this script. What is found on this computer, what is changed and how it is put back when something
# fails is all in that program (backend/internal/selfinstall). It is the twin of install.sh, in the same words.
#
# It is for Windows PowerShell 5.1, and holds only ASCII: irm there reads any other character wrongly, a byte order mark
# too. It never says "exit" to a PowerShell window, which would close it: the exit code is in $LASTEXITCODE.
if ($true) { # Everything is inside these brackets, so that nothing of a script that was cut off while it came in is run.

function Install-Hops([object[]]$Words) {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # Windows PowerShell downloads many times slower while it draws its bar

    $releases = 'https://github.com/weaversgrainthorpe/HOPS/releases'
    $issues = 'https://github.com/weaversgrainthorpe/HOPS/issues'
    # Each HOPS program that has "hops install" has this line of its help in it (installUsage in
    # backend/cmd/hops/install.go), and no older one has. An older one is never run: any word starts it.
    $installsItself = 'hops install [options]'
    $file = 'hops-windows-amd64.exe' # also on a processor of ARM, where Windows 11 runs it

    $folder = '' # of the download
    $state = @{ Code = 1; Ended = $false; Began = $false; Installing = $false }

    $help = @'
Usage, in PowerShell opened as administrator:
  irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1 | iex
  & ([scriptblock]::Create((irm https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.ps1))) [options]

This installs HOPS on this computer, or upgrades the HOPS that is here. It downloads HOPS and checks the download. HOPS
then shows what it found and what it will do, and asks you. In a script of your own, Task Scheduler, or another program
that starts it without a window you can see, add -Yes: otherwise it waits for an answer that nobody can give. Where there
is no window at all to ask in, it goes ahead with an install or an upgrade, but moves a HOPS to another place only with
-Yes.

Options (with 2 dashes, such as --yes, they are the same):
  -Yes                don't ask, go ahead. What HOPS isn't sure about is still not done
  -From <folder>      the data folder of the HOPS to upgrade: the one with the file hops.db in it
  -Host <address>     have HOPS answer on this address only. Without it, the new HOPS keeps the --host that yours
                      is started with. If there is none, it is as Settings in HOPS says
  -Port <number>      go ahead only if this is the port that HOPS answers on
  -Version <version>  install this version, such as 3.2.0, and not the newest one. It can't be older than 3.2.0
  -Url <address>      download from this folder on a web server, and not from GitHub. It must hold SHA256SUMS and the
                      program for this computer, hops-windows-amd64.exe
  -Help, -h           show this, and do nothing

-Url and -Version together: the download comes from the address after -Url, and is only installed if it is the version
after -Version.
'@

    # ---- what is shown ----

    # Shows each text on lines of 90 at most. One that starts with 2 spaces is to be typed, or a list, and stays as it is.
    function Write-Text([string[]]$Text, [string]$Color = '') {
        foreach ($one in $Text) {
            $lines = @()
            if ($one -eq '' -or $one.StartsWith('  ')) {
                $lines += $one
            } else {
                $line = ''
                foreach ($word in ($one -split ' ')) {
                    if ($line -eq '') {
                        $line = $word
                    } elseif (($line.Length + 1 + $word.Length) -gt 90) {
                        $lines += $line
                        $line = $word
                    } else {
                        $line += " $word"
                    }
                }
                $lines += $line
            }
            foreach ($line in $lines) {
                if ($Color) { Write-Host $line -ForegroundColor $Color } else { Write-Host $line }
            }
        }
        $state.Began = $true
    }

    # Ends the command. The texts say what is wrong, that nothing was changed, and what to do.
    function Stop-Hops([string[]]$Text) {
        if ($state.Began) { Write-Host '' }
        Write-Text $Text[0] 'Red'
        if ($Text.Count -gt 1) { Write-Text $Text[1..($Text.Count - 1)] }
        $state.Code = 1
        $state.Ended = $true
        throw 'This HOPS command has ended.' # caught at the end of Install-Hops, and not shown
    }

    # Ends it for an option that isn't right.
    function Stop-Mistyped([string]$What) {
        Write-Text "$What Nothing was downloaded or changed." 'Red'
        Write-Host ''
        Write-Host $help
        $state.Code = 2
        $state.Ended = $true
        throw 'This HOPS command has ended.'
    }

    # What was typed, without what a terminal would obey.
    function Get-Shown([string]$Text) { $Text -replace '[\x00-\x1F\x7F]', '' }

    # As it has to be typed. PowerShell takes the curly quotes for quotes too.
    function Get-Quoted([string]$Word) {
        if ($Word -match '^[A-Za-z0-9_./:\\=+%-]+$') { return $Word }
        "'" + ($Word -replace "['\u2018-\u201B]", '$0$0') + "'"
    }

    function Get-WithoutPassword([string]$Address) { $Address -replace '^([a-z]+://)[^/]*@', '$1' }

    # Security software takes a file away, or doesn't let it be opened, without a word to the program that needs it.
    function Stop-FileGone {
        Stop-Hops ("The file $file was downloaded, but it is gone or can't be opened, so HOPS wasn't started. Nothing was " +
            "changed. This computer's security software may have removed it."),
            ('Its notifications say so. In the one of Windows itself: click Start, type Windows Security, press Enter, ' +
            'click "Virus & threat protection", then "Protection history". Allow the file there, and run the same ' +
            'command again. If it says this once more, please tell us, with the name of that software:'), "  $issues"
    }

    # ---- the folder for the download ----

    # Makes a new folder in Windows' own Temp folder that only administrators can open or change, and gives its path. The
    # program is checked and run in there, so nothing else on this computer can swap it in between. (As
    # New-HopsHelperFolder in backend/internal/api/helper_windows_common.ps1.)
    function New-HopsFolder {
        $admins = New-Object Security.Principal.SecurityIdentifier('S-1-5-32-544')
        $system = New-Object Security.Principal.SecurityIdentifier('S-1-5-18')
        $dir = Join-Path (Join-Path ([Environment]::GetFolderPath('Windows')) 'Temp') ('hops-download-' +
            [guid]::NewGuid().ToString('N'))
        if (Test-Path -LiteralPath $dir) { throw "$dir is there already" }
        $sec = New-Object Security.AccessControl.DirectorySecurity
        $sec.SetOwner($admins)
        $sec.SetAccessRuleProtection($true, $false)
        $inherit = [Security.AccessControl.InheritanceFlags]'ContainerInherit,ObjectInherit'
        foreach ($who in $system, $admins) {
            $sec.AddAccessRule((New-Object Security.AccessControl.FileSystemAccessRule($who,
                [Security.AccessControl.FileSystemRights]'FullControl', $inherit,
                [Security.AccessControl.PropagationFlags]::None, [Security.AccessControl.AccessControlType]::Allow)))
        }
        # PowerShell 7 makes a secured folder one way, Windows PowerShell the other.
        if ($PSVersionTable['PSEdition'] -eq 'Core') {
            [IO.FileSystemAclExtensions]::CreateDirectory($sec, $dir) | Out-Null
            $item = New-Object IO.DirectoryInfo($dir)
            $made = [IO.FileSystemAclExtensions]::GetAccessControl($item, [Security.AccessControl.AccessControlSections]::Owner)
        } else {
            [IO.Directory]::CreateDirectory($dir, $sec) | Out-Null
            $item = New-Object IO.DirectoryInfo($dir)
            $made = $item.GetAccessControl([Security.AccessControl.AccessControlSections]::Owner)
        }
        if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or
            ($made.GetOwner([Security.Principal.SecurityIdentifier]) -ne $admins)) {
            throw "$dir isn't the administrators' own folder"
        }
        $dir
    }

    # Removes that folder. Windows may hold a program for a moment after it ends.
    function Remove-HopsFolder([string]$Dir) {
        for ($i = 0; ; $i++) {
            try {
                Remove-Item -LiteralPath $Dir -Recurse -Force -ErrorAction Stop
                return
            } catch {
                if ($i -lt 10) { Start-Sleep -Milliseconds 500; continue }
                Write-Text ("(The folder $Dir was left behind: Windows said $($_.Exception.Message.TrimEnd('.')). It holds " +
                    'only a copy of HOPS, and nothing uses it. You can leave it, or delete that folder in File Explorer, ' +
                    'which asks for administrator permission.)')
                return
            }
        }
    }

    # ---- the download ----

    # Puts that file from $url into $folder. It ends the command when that fails.
    function Get-File([string]$Name) {
        $to = Join-Path $folder $Name
        try {
            Invoke-WebRequest -UseBasicParsing -TimeoutSec 60 -Uri "$url/$Name" -OutFile $to
            return
        } catch {
            $problem = $_.Exception
        }
        $number = $problem.GetBaseException().HResult
        if ($number -eq 0x80070070) { # the disk is full
            Stop-Hops 'The disk that Windows is on is full, so HOPS can''t be installed. Nothing was changed.',
                ('To make room on it, click Start, then Settings, System, Storage, and Temporary files. ' +
                'Then run the same command again.')
        }
        if ($number -eq 0x800700E1 -or $number -eq 0x800700E2) { Stop-FileGone } # Windows says that it holds a virus
        if ((Test-Path -LiteralPath $to) -and (Get-Item -LiteralPath $to).Length -gt 0) {
            Stop-Hops "The download from $from was cut off halfway, so what came wasn't used. Nothing was changed.",
                'The connection was lost, or nothing came any more. Run the same command again.'
        }
        $status = 0 # the number that the server answered
        if ($problem.Response) { $status = [int]$problem.Response.StatusCode }
        if ($status -eq 404) {
            if ($from -ne 'GitHub') {
                Stop-Hops "There is no file $Name at $from. Nothing was changed.",
                    ("The address after -Url must be of a folder that holds SHA256SUMS and $file. " +
                    'Check it, then run the command again with the right one.')
            }
            if ($version -and $Name -eq 'SHA256SUMS') {
                Stop-Hops "GitHub has no HOPS $version. Nothing was changed. The versions that it has are listed here:",
                    "  $releases",
                    'Run the command again with one of those after -Version, or without -Version for the newest.'
            }
            Stop-Hops "GitHub has no file $Name for this HOPS. Nothing was changed.",
                ('A new version may be on its way there just now. Wait a few minutes, then run the same command again. ' +
                'If it still says this, please tell us:'), "  $issues"
        }
        $address = Get-Shown (Get-WithoutPassword "$url/$Name")
        if ($status -ne 0) {
            Stop-Hops ("$from answered, but didn't give the file $Name, so HOPS wasn't downloaded. Nothing was changed. " +
                'The address of that file is:'), "  $address",
                ('It may be busy, or something on your network may not allow it. To see what it says, open that address in ' +
                'a browser on this computer. Once that is put right, or after a few minutes, run the same command again.')
        }
        $check = 'Check that this computer can reach the internet'
        if ($from -ne 'GitHub') { $check = 'Check that the address after -Url is right, and that this computer can reach it' }
        Stop-Hops ("Couldn't reach $from, so HOPS wasn't downloaded. Nothing was changed. The address that was tried is:"),
            "  $address",
            ("${check}: open that address in a browser on this computer. Once that is put right, or after a few minutes, " +
            'run the same command again.')
    }

    try {
        # ---- the options. They are read here, as PowerShell itself allows no option with the name Host ----

        $url = ''
        $version = ''
        $old = $false
        $typed = @() # for hops install
        $again = ''  # for a line to type
        $needed = @{ url = 'an address'; host = 'an address'; version = 'a version'; from = 'a folder'; port = 'a number' }
        for ($i = 0; $i -lt $Words.Count; $i++) {
            $word = @($Words[$i]) -join ','
            if ($word -notlike '-*') { Stop-Mistyped "`"$(Get-Shown $word)`" isn't an option." }
            $option, $value = $word -split '[:=]', 2
            $name = $option.TrimStart('-').ToLowerInvariant()
            if ($name -eq 'help' -or $name -eq 'h') {
                Write-Host $help
                $state.Code = 0
                $state.Ended = $true
                return
            }
            if ($name -eq 'yes' -and $value -match '^(no|false|0)$') { continue } # it asks, as without -Yes
            $again += " $option"
            if ($name -eq 'yes') {
                if ($word -ne $option) { Stop-Mistyped "`"$option`" is typed by itself, without anything after it." }
                $typed += '--yes'
                continue
            }
            if (-not $needed.ContainsKey($name)) { Stop-Mistyped "There is no option `"$(Get-Shown $option)`"." }
            $needs = "`"$option`" needs $($needed[$name]) after it"
            if (-not $value -and ($i + 1) -lt $Words.Count) {
                $next = @($Words[$i + 1]) -join ','
                if ($next -notlike '-*') { # that is the next option
                    $value = $next
                    $i++
                }
            }
            if (-not $value) { Stop-Mistyped "$needs." }
            if ($name -eq 'url') {
                if (-not ($value -cmatch '^https?://[^/\s][^\s]*$')) {
                    Stop-Mistyped "$needs that starts with https:// or http://, not `"$(Get-Shown $value)`"."
                }
                $url = $value
            }
            if ($name -eq 'version') {
                if (-not ($value -cmatch '^v?([0-9]{1,6})\.([0-9]{1,6})\.([0-9]{1,6})(-[A-Za-z0-9.]+)?$')) {
                    Stop-Mistyped "$needs, such as 3.2.0, not `"$(Get-Shown $value)`"."
                }
                $old = [int]$Matches[1] -lt 3 -or ([int]$Matches[1] -eq 3 -and [int]$Matches[2] -lt 2)
                $version = $value -creplace '^v', ''
            }
            if ($name -eq 'from') { # its whole path: a PowerShell that is opened as administrator starts in another folder
                try {
                    $value = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($value)
                } catch {
                    $drive = Get-Shown (($value -split ':')[0])
                    Stop-Mistyped ("$needs, and this window has no drive ${drive}: for `"$(Get-Shown $value)`". Check the " +
                        'letter of the drive. PowerShell opened as administrator doesn''t see the network drives that you ' +
                        'connected yourself.')
                }
                # Windows PowerShell gives a program "C:\my data\" with its last quote as part of the name.
                $value = $value -replace '(?<=[^:\\])\\+$', ''
            }
            $typed += "--$name", $value
            $again += ' ' + (Get-Quoted $value)
        }
        if ($old) {
            Stop-Hops "This command only installs HOPS 3.2.0 and newer, not HOPS $version. Nothing was downloaded or changed.",
                "The steps for HOPS $version are in the guide of that version:",
                "  https://github.com/weaversgrainthorpe/HOPS/blob/v$version/DEPLOY.md"
        }
        $from = 'GitHub'
        if ($url) {
            $url = $url.TrimEnd('/')
            $from = '"' + (Get-Shown (Get-WithoutPassword $url)) + '"'
        } elseif ($version) {
            $url = "$releases/download/v$version"
        } else {
            $url = "$releases/latest/download"
        }

        # ---- this computer ----

        $line = 'irm ' + (Get-Quoted "$url/install.ps1")
        if ($again) { $line = "& ([scriptblock]::Create(($line)))$again" } else { $line = "$line | iex" }
        $open = 'Open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, ' +
            'then click Yes, or enter an administrator''s name and password if it asks) and paste the command again.'
        # The ISE has no place to answer the question of a program, which would wait there forever.
        if ($Host.Name -eq 'Windows PowerShell ISE Host') {
            Stop-Hops ("This command can't be used in Windows PowerShell ISE, where HOPS can't ask you anything. Nothing was " +
                "changed. $open It is:"), "  $line"
        }
        $me = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
        if (-not $me.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
            Stop-Hops ("This command needs PowerShell opened as administrator, and this one isn't. Nothing was changed. " +
                "$open It is:"), "  $line"
        }
        # A 32-bit PowerShell on a 64-bit Windows has the processor of Windows in the first of these.
        $processor = $env:PROCESSOR_ARCHITEW6432
        if (-not $processor) { $processor = $env:PROCESSOR_ARCHITECTURE }
        if ($processor -ne 'AMD64' -and $processor -ne 'ARM64') {
            Stop-Hops 'This computer runs a 32-bit Windows, and HOPS needs a 64-bit one. Nothing was changed.',
                ('To see if the processor can run a 64-bit Windows, click Start, then Settings, System, About, and look at ' +
                '"System type". If it says "x64-based processor", a 64-bit Windows can be installed on this computer. ' +
                'If not, install HOPS on another one: its dashboards open in the browser of this computer too.')
        }

        if ($url -like 'http://*') {
            Write-Text ('The address after -Url starts with http://, so nothing proves who sends the files. The check only ' +
                'shows that they arrive undamaged. Use such an address only on a network of your own.')
        }
        try {
            $folder = New-HopsFolder
        } catch {
            Stop-Hops ("Couldn't make a folder for the download, so HOPS can't be installed. Nothing was changed. Windows " +
                "said: $($_.Exception.Message.TrimEnd('.'))."),
                'Start this computer again, and run the same command. If it says this once more, please tell us:', "  $issues"
        }

        # ---- the download, checked ----

        # An older Windows doesn't offer by itself what GitHub asks for.
        $offered = [Net.ServicePointManager]::SecurityProtocol
        [Net.ServicePointManager]::SecurityProtocol = $offered -bor [Net.SecurityProtocolType]::Tls12
        $what = 'HOPS'
        if ($version) { $what = "HOPS $version" }
        Write-Text "Downloading $what for this computer from $from. This can take a few minutes."

        Get-File 'SHA256SUMS'
        $listed = ''
        foreach ($entry in [IO.File]::ReadAllLines((Join-Path $folder 'SHA256SUMS'))) {
            if ($entry -match '^([0-9a-f]{64})\s+\*?(\S+)\s*$' -and $Matches[2] -eq $file) { $listed = $Matches[1]; break }
        }
        if (-not $listed) {
            if ($from -eq 'GitHub') {
                Stop-Hops ("The list of checksums that came from GitHub (SHA256SUMS) doesn't have $file in it, so that " +
                    "can't be checked. It wasn't downloaded, and nothing was changed."),
                    ('Something on your network may have answered in its place. Run the same command again, or try another ' +
                    'network. If it still says this, please tell us:'), "  $issues"
            }
            Stop-Hops ("The file SHA256SUMS at $from doesn't have $file in it, so that can't be checked. It wasn't downloaded, " +
                'and nothing was changed.'),
                'Make that list again on the computer that has those files. On Linux, in the folder with the programs, type:',
                '  sha256sum hops-* install.sh install.ps1 > SHA256SUMS', 'Then run the same command again.'
        }

        Get-File $file
        $program = Join-Path $folder $file
        $got = ''
        try {
            $got = (Get-FileHash -Algorithm SHA256 -LiteralPath $program -ErrorAction Stop).Hash
        } catch {
            Stop-FileGone
        }
        if ($got -ne $listed) {
            $damaged = "The file $file arrived damaged: it isn't the one in the list at $from (SHA256SUMS). HOPS wasn't " +
                'started, and nothing was changed.'
            if ($from -eq 'GitHub') {
                Stop-Hops $damaged, ('Run the same command again. If it says this once more, somebody may have changed that ' +
                    'file. Please tell us:'), "  $issues"
            }
            Stop-Hops $damaged, ('Run the same command again. If it says this once more, the list may be older than the file, or ' +
                'somebody may have changed the file. If you put it there yourself, make the list again. On Linux, in the ' +
                'folder with the programs, type:'), '  sha256sum hops-* install.sh install.ps1 > SHA256SUMS'
        }

        # ---- what was downloaded. It is only started when it is known to have hops install ----

        $installs = $false
        try {
            $installs = Select-String -LiteralPath $program -Pattern $installsItself -SimpleMatch -CaseSensitive -Quiet
        } catch {
            Stop-FileGone
        }
        if (-not $installs) {
            Stop-Hops ("What came from $from is a HOPS older than 3.2.0, or it isn't HOPS. It wasn't started, and nothing was " +
                'changed.'),
                'This command only installs HOPS 3.2.0 and newer. Choose one of those from this list:', "  $releases",
                'Then type this line, with that version in both places of <version>, such as 3.2.0:',
                "  & ([scriptblock]::Create((irm '$releases/download/v<version>/install.ps1'))) -Version <version>"
        }
        # With 'Stop', Windows PowerShell can end at the first line that a program writes to its error output.
        $ErrorActionPreference = 'Continue'
        $cantStart = ("The HOPS that was downloaded, $file, can't be started on this computer. Nothing was changed. This " +
            "computer's security software may have stopped it: its notifications say so."),
            ('If they say nothing, please tell us, with what this computer shows under Start, Settings, System, About as ' +
            '"System type", "Edition" and "Version":'), "  $issues"
        $windows = $null
        try { $windows = [Environment]::OSVersion.Version } catch { $windows = $null } # then the words above
        if ($windows -and $windows.Major -lt 10) {
            $cantStart = "The HOPS that was downloaded, $file, can't be started on this computer. Nothing was changed.",
                ('HOPS needs Windows 10 or Windows 11. To see which one this computer has, press the Windows key and R ' +
                'together, type winver and press Enter. If it is older, install HOPS on another computer.'),
                'If it is Windows 10 or Windows 11, please tell us, with what that shows:', "  $issues"
        }
        $has = ''
        $starts = $false
        try {
            $has = "$(& $program --version 2>$null)".Trim()
            $starts = $LASTEXITCODE -eq 0
        } catch {
            $starts = $false # said below
        }
        if (-not (Test-Path -LiteralPath $program)) { Stop-FileGone }
        if (-not $starts) { Stop-Hops $cantStart }
        if ($version -and $has -cne $version) {
            $has = Get-Shown $has
            Stop-Hops "The HOPS from $from is version $has, not $version. It wasn't installed, and nothing was changed.",
                "To install HOPS $has, run the command again with that after -Version."
        }

        # ---- hops install ----

        # Straight in this window, with nothing between them. It asks its questions here, and Ctrl+C goes to it: it puts
        # everything back while this waits. With its output sent through a pipe, PowerShell would kill it at Ctrl+C.
        Write-Host ''
        $state.Installing = $true
        try {
            & $program install @typed
            $state.Code = $LASTEXITCODE
        } catch {
            $state.Installing = $false
            if (-not (Test-Path -LiteralPath $program)) { Stop-FileGone }
            Stop-Hops $cantStart
        }
        $state.Ended = $true
        # 0 done, 1 failed, 2 refused, 130 stopped with Ctrl+C: HOPS has said which. With any other it couldn't say anything.
        if (0, 1, 2, 130 -notcontains $state.Code) {
            Write-Host ''
            Write-Text ('HOPS was stopped before it had finished, and not by you or by HOPS itself. Some of the work may be ' +
                "done, and HOPS may not be running now. This computer's security software may have stopped it: its " +
                'notifications say so.') 'Red'
            Write-Text 'Run the same command again: HOPS looks at what is there now, and says what it will do.'
        }
    } catch {
        if (-not $state.Ended) {
            $state.Ended = $true
            $state.Code = 1
            Write-Host ''
            Write-Text "The command couldn't go on, and HOPS wasn't installed. Nothing was changed. Windows said:" 'Red'
            Write-Text "  $($_.Exception.Message)",
                'Run the same command again. If it says this once more, please tell us:', "  $issues"
        }
    } finally {
        # Also after Ctrl+C, which is the only way to come here without an end.
        if (-not $state.Ended -and -not $state.Installing) {
            Write-Host ''
            Write-Host 'Stopped. Nothing was changed.'
            $state.Code = 130
            $state.Ended = $true
        }
        if ($folder) { Remove-HopsFolder $folder }
        if ($state.Ended) { $global:LASTEXITCODE = $state.Code } # else Ctrl+C went to hops install, and this is its own
    }
}

Install-Hops $args
# Saved as a file and run by a script of your own, it ends with that exit code. In a window it never does this.
if ($MyInvocation.MyCommand.Name -eq 'install.ps1') { exit $LASTEXITCODE }
}
