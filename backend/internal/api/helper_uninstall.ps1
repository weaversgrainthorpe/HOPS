# The HOPS helper's uninstall script, from HOPS for this computer.
# Run it in a PowerShell opened as administrator. It takes the HOPS helper
# off this Windows with the helper's own uninstall, and says what happened.
# Your HOPS actions folder and scripts are kept.
# This script is the same for everyone and holds nothing from HOPS: the
# program it runs is the one already on this computer.
function Uninstall-HopsHelper {
    $ErrorActionPreference = 'Stop'
    if ($env:OS -ne 'Windows_NT') {
        Write-Host 'This is the Windows line, and this system has no HOPS helper from it. On Linux or macOS, use their uninstall line from HOPS (Settings > HOPS helpers).' -ForegroundColor Red
        return
    }
    # The 64-bit Program Files folder, even from a 32-bit PowerShell.
    $pf = $env:ProgramW6432
    if (-not $pf) { $pf = $env:ProgramFiles }
    if (-not $pf) { $pf = 'C:\Program Files' }
    $exe = Join-Path $pf 'HOPS helper\hops-helper.exe'
    if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
        $left = Join-Path ([Environment]::GetFolderPath('CommonApplicationData')) 'HOPS helper'
        if (Test-Path -LiteralPath $left) {
            Write-Host "The HOPS helper's program is gone from $exe, but its settings are still in $left. Security software may have removed the program: its notifications say so. Nothing was changed. To take the rest off, install the HOPS helper here again (in HOPS: Settings > HOPS helpers > Add a computer), then run this line again." -ForegroundColor Yellow
            return
        }
        Write-Host "The HOPS helper isn't installed here (there is no program at $exe), so nothing was changed." -ForegroundColor Yellow
        return
    }
    if (-not (Test-HopsAdministrator)) {
        Write-Host "This line needs PowerShell opened as administrator, and this one isn't. Nothing was changed. Click Start, type powershell, click `"Run as administrator`" on the right, click Yes, then paste the line again there." -ForegroundColor Red
        return
    }
    try {
        $stage = New-HopsHelperFolder
    } catch {
        Write-Host "The uninstall couldn't make a private folder of its own to work in: $($_.Exception.Message.TrimEnd('.')). Nothing was changed. Run the line again." -ForegroundColor Red
        return
    }
    $encoding = $null
    try {
        # A running program can't be deleted, so the uninstall runs from a copy.
        $copy = Join-Path $stage 'hops-helper.exe'
        Copy-Item -LiteralPath $exe -Destination $copy
        # The helper prints UTF-8; read with the console's old code page it would arrive garbled.
        try { $encoding = [Console]::OutputEncoding; [Console]::OutputEncoding = [Text.Encoding]::UTF8 } catch { }
        # Everything it prints is shown: with 'Stop', Windows PowerShell
        # would end at its first error line and lose the rest.
        $ErrorActionPreference = 'Continue'
        & $copy uninstall 2>&1 | ForEach-Object { Write-Host "$_" }
        $code = $LASTEXITCODE
        $ErrorActionPreference = 'Stop'
        if ($code -ne 0) {
            Write-Host "The uninstall didn't finish (exit code $code). If nothing above says why, something else on this computer stopped it. If this computer's security software stopped it, its notifications say so." -ForegroundColor Red
        }
    } catch {
        Write-Host "The uninstall didn't finish: $($_.Exception.Message.TrimEnd('.')). If this computer's security software stopped it, its notifications say so." -ForegroundColor Red
    } finally {
        if ($encoding) { try { [Console]::OutputEncoding = $encoding } catch { } }
        Remove-HopsHelperFolder $stage
    }
}
Uninstall-HopsHelper
