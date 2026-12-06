# Single interactive launch from Windows after the target router is rooted.
# Requires PowerShell 7, verified deployment bundle and prepared public payload.
# The decryption identity never leaves this Windows machine.
# Example: pwsh -File .\Install-House.ps1 -House 1
#requires -Version 7.0
param(
  [Parameter(Mandatory)][ValidateSet(1,2)][int]$House,
  [ValidateRange(1,65535)][int]$SshPort = 2222
)
$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$target = if ($House -eq 1) { '192.168.8.1' } else { '192.168.254.1' }
$backupDir = Join-Path $env:LOCALAPPDATA 'G5TC-Backup'
$identity = Join-Path $env:LOCALAPPDATA 'G5TC-Backup-Key\identity.txt'
$verifier = Join-Path $root 'windows\g5tc-backup.exe'
if (!(Test-Path -LiteralPath $identity -PathType Leaf)) { throw 'Private identity not found on Windows' }
if (!(Test-Path -LiteralPath $verifier -PathType Leaf)) { throw 'Matching Windows verifier missing' }
$ssh = (Get-Command ssh.exe).Source
$tar = (Get-Command tar.exe).Source
function Invoke-SSH {
  param([string]$Command,[switch]$Tty)
  $mode = if ($Tty) { '-t' } else { '-T' }
  & $ssh $mode -p $SshPort "root@$target" $Command
  if ($LASTEXITCODE -ne 0) { throw "SSH operation failed (exit $LASTEXITCODE)" }
}
function Start-SSHStream {
  param([string]$Command,[bool]$Upload,[string]$File)
  $psi = [Diagnostics.ProcessStartInfo]::new()
  $psi.FileName = $ssh
  $psi.UseShellExecute = $false
  foreach ($a in @('-T','-p',"$SshPort","root@$target",$Command)) { $psi.ArgumentList.Add($a) }
  $psi.RedirectStandardInput = $Upload
  $psi.RedirectStandardOutput = !$Upload
  $p = [Diagnostics.Process]::Start($psi)
  try {
    if ($Upload) {
      $src = [IO.File]::OpenRead($File)
      try { $src.CopyTo($p.StandardInput.BaseStream); $p.StandardInput.BaseStream.Flush() } finally { $src.Dispose(); $p.StandardInput.Close() }
    } else {
      $dst = [IO.File]::Open($File,[IO.FileMode]::CreateNew)
      try { $p.StandardOutput.BaseStream.CopyTo($dst) } finally { $dst.Dispose() }
    }
    $p.WaitForExit()
    if ($p.ExitCode -ne 0) { throw "SSH stream failed (exit $($p.ExitCode))" }
  } finally { $p.Dispose() }
}
function Check-Manifest {
  param([string]$Directory,[string]$Manifest,[bool]$Project)
  $names = [Collections.Generic.List[string]]::new()
  foreach ($line in (Get-Content -LiteralPath $Manifest)) {
    if ($line -notmatch '^([a-fA-F0-9]{64})  (.+)$') { throw 'Invalid checksum manifest' }
    $hash = $Matches[1].ToLowerInvariant()
    $name = $Matches[2]
    if ($Project) {
      if ($name -notmatch '^\./[A-Za-z0-9._/-]+$') { throw 'Invalid project file path' }
      $name = $name.Substring(2)
    } elseif ($name -notin @('tailscale','tailscaled','AdGuardHome','dnsprobe','lego')) { throw 'Unexpected payload file' }
    if ($name.Split('/') -contains '..' -or $name.Split('/') -contains '.' -or $name -match '//') { throw 'Unsafe path' }
    if ($names.Contains($name)) { throw 'Duplicate manifest entry' }
    $path = Join-Path $Directory $name
    if (!(Test-Path -LiteralPath $path -PathType Leaf)) { throw "Missing $name" }
    if ((Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant() -ne $hash) { throw "Checksum mismatch: $name" }
    $names.Add($name)
  }
  if ($names.Count -eq 0) { throw 'Empty manifest' }
  return $names.ToArray()
}
$project = @(Check-Manifest $root (Join-Path $root 'SHA256SUMS') $true)
$payload = @(Check-Manifest (Join-Path $root 'payload') (Join-Path $root 'payload\SHA256SUMS') $false)
if ($payload.Count -ne 5) { throw 'Incomplete executable payload' }
$recipient = (Get-Content -LiteralPath (Join-Path $root 'recipient.txt') -Raw).Trim()
if ($recipient -notmatch '^age1pq1[0-9a-z]+$') { throw 'Public hybrid recipient required' }
$knownRecipient = (Get-Content -LiteralPath (Join-Path $backupDir 'recipient.txt') -Raw).Trim()
if ($knownRecipient -ne $recipient) { throw 'Recipient differs from local backup configuration' }
$work = Join-Path ([IO.Path]::GetTempPath()) ('G5TC-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null
$remote = '/tmp/g5tc-install-' + [guid]::NewGuid().ToString('N')
$archive = Join-Path $work 'bundle.tgz'
$list = Join-Path $work 'files.txt'
$files = @($project) + @('SHA256SUMS','recipient.txt','payload/SHA256SUMS') + @($payload | ForEach-Object { "payload/$_" })
# Exact allowlist: never send identity.txt, local backups or unrelated files.
[IO.File]::WriteAllText($list,(($files -join [char]10) + [char]10),[Text.Encoding]::ASCII)
try {
  & $tar -czf $archive -C $root -T $list
  if ($LASTEXITCODE -ne 0) { throw 'Cannot create deployment archive' }
  $sum = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
  Write-Host "Uploading verified bundle to house $House ($target)"
  $cmd = "set -eu; umask 077; mkdir '$remote'; cat > '$remote/bundle.tgz'; echo '$sum  $remote/bundle.tgz' | sha256sum -c; mkdir '$remote/files'; tar -xzf '$remote/bundle.tgz' -C '$remote/files'; rm '$remote/bundle.tgz'"
  Start-SSHStream -Command $cmd -Upload $true -File $archive
  # Keep the original root session open while the operator verifies a second
  # login, then force an independent password-only connection from this wrapper.
  Invoke-SSH -Tty -Command "cd '$remote/files' && sh ./credentials.sh $House root"
  Write-Host 'Enter the NEW root SSH password to independently verify authentication.'
  & $ssh -T -o PubkeyAuthentication=no -o PreferredAuthentications=password,keyboard-interactive -o ControlMaster=no -o ControlPath=none -o BatchMode=no -p $SshPort "root@$target" 'set -eu; test "$(id -u)" = 0; test -f /data/g5tc-credentials/root-changed || test -f /data/g5tc-credentials/root-verified; umask 077; touch /data/g5tc-credentials/root-verified; echo root_password_login_verified=true'
  if ($LASTEXITCODE -ne 0) { throw 'New root password login failed; deployment stopped' }
  Invoke-SSH -Tty -Command "cd '$remote/files' && sh ./credentials.sh $House agent"
  Invoke-SSH -Tty -Command "cd '$remote/files' && sh ./g5tc-install.sh --house $House"
  $pattern = "^/data/g5tc-backups/house$House-baseline-\d{8}\.tar\.gz\.age$"
  $remoteFiles = @(Invoke-SSH -Command "ls -1 /data/g5tc-backups/house$House-baseline-*.tar.gz.age")
  $candidates = @($remoteFiles | Where-Object { $_ -match $pattern } | Sort-Object)
  if ($candidates.Count -eq 0) { throw 'No baseline to verify' }
  $source = $candidates[-1]
  $filename = $source.Substring($source.LastIndexOf('/') + 1)
  $download = Join-Path $work $filename
  Start-SSHStream -Command "cat '$source'" -Upload $false -File $download
  $result = @(& $verifier verify $identity $download)
  if ($LASTEXITCODE -ne 0 -or $result -notcontains 'verified=true' -or $result -notcontains "house=$House") { throw 'Baseline verification failed: cron NOT enabled' }
  $result | Write-Host
  New-Item -ItemType Directory -Force $backupDir | Out-Null
  $final = Join-Path $backupDir $filename
  if (Test-Path -LiteralPath $final) {
    if ((Get-FileHash -LiteralPath $final).Hash -ne (Get-FileHash -LiteralPath $download).Hash) { throw 'Existing local baseline differs; refusing overwrite' }
  } else { Move-Item -LiteralPath $download -Destination $final }
  Invoke-SSH -Command '/data/g5tc-backup/ensure-schedule.sh && touch /data/g5tc-deploy/backup-enabled'
  Invoke-SSH -Command "rm -rf '$remote'"
  Write-Host "House $House deployment stages complete; verified baseline saved at $final."
  Write-Host 'Check mesh, normal internet, IPv4/IPv6 opt-in filtering, portal and remote Master. Pairing and reboot are separate checks.'
} finally {
  if (Test-Path -LiteralPath $work) { Remove-Item -LiteralPath $work -Recurse -Force }
}
