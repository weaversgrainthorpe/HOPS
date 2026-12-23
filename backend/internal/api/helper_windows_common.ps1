# True when this PowerShell was opened as administrator.
function Test-HopsAdministrator {
    $me = [Security.Principal.WindowsIdentity]::GetCurrent()
    (New-Object Security.Principal.WindowsPrincipal($me)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

# Makes a new folder in Windows' own Temp folder that only administrators
# can open or change, and gives its path. The program is checked and run in
# there, so nothing else on this computer can swap it in between.
function New-HopsHelperFolder {
    $admins = New-Object Security.Principal.SecurityIdentifier('S-1-5-32-544')
    $system = New-Object Security.Principal.SecurityIdentifier('S-1-5-18')
    $dir = Join-Path (Join-Path ([Environment]::GetFolderPath('Windows')) 'Temp') ('hops-helper-' + [guid]::NewGuid().ToString('N'))
    if (Test-Path -LiteralPath $dir) { throw "$dir is there already" }
    $sec = New-Object Security.AccessControl.DirectorySecurity
    $sec.SetOwner($admins)
    $sec.SetAccessRuleProtection($true, $false)
    $inherit = [Security.AccessControl.InheritanceFlags]'ContainerInherit,ObjectInherit'
    foreach ($who in $system, $admins) {
        $sec.AddAccessRule((New-Object Security.AccessControl.FileSystemAccessRule($who, [Security.AccessControl.FileSystemRights]'FullControl', $inherit, [Security.AccessControl.PropagationFlags]::None, [Security.AccessControl.AccessControlType]::Allow)))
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
    if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or ($made.GetOwner([Security.Principal.SecurityIdentifier]) -ne $admins)) {
        throw "$dir isn't the administrators' own folder"
    }
    $dir
}

# Removes that folder. Windows may hold a program for a moment after it ends.
function Remove-HopsHelperFolder([string]$Dir) {
    for ($i = 0; ; $i++) {
        try {
            Remove-Item -LiteralPath $Dir -Recurse -Force -ErrorAction Stop
            return
        } catch {
            if ($i -lt 10) { Start-Sleep -Milliseconds 500; continue }
            Write-Host "(The folder $Dir was left behind: Windows said $($_.Exception.Message.TrimEnd('.')). It holds only a copy of the HOPS helper, and nothing uses it. You can leave it, or delete that folder in File Explorer, which asks for administrator permission.)"
            return
        }
    }
}
