# The HOPS helper's uninstall script, from HOPS for this computer.
# It takes the HOPS helper off this Windows: it asks Windows for administrator
# (a prompt, once) and runs the helper's own uninstall in a new window that
# stays open until you press Enter. Your HOPS actions folder and scripts are kept.
# This script is the same for everyone and holds nothing from HOPS: the
# program it runs is the one already on this computer.
function Uninstall-HopsHelper {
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
        Write-Host "The HOPS helper isn't installed here (there is no program at $exe), so nothing was changed." -ForegroundColor Yellow
        return
    }
    # The path goes into the elevated window's command inside single quotes.
    $q = $exe.Replace("'", "''")
    try {
        Start-Process powershell.exe -Verb RunAs -ErrorAction Stop -ArgumentList '-NoProfile', '-Command', "& '$q' uninstall; Read-Host 'Press Enter to close this window'"
    } catch {
        $e = $_.Exception
        # Clicking No is Windows' ERROR_CANCELLED (1223) when the error carries it, else PowerShell's
        # own words ("...canceled by the user"; on a Windows in another language that falls to the
        # next case). Safe under Set-StrictMode: the code is read only from a Win32Exception.
        if (($e.InnerException -and $e.InnerException -is [ComponentModel.Win32Exception] -and $e.InnerException.NativeErrorCode -eq 1223) -or $e.Message -match 'cancell?ed by the user') {
            Write-Host 'You clicked No, so nothing was changed.'
        } else {
            Write-Host "The uninstall didn't start, so nothing was changed: $($e.Message)"
        }
    }
}
Uninstall-HopsHelper
