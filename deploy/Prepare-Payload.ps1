# Run in the extracted checksum-verified G5TC-Deploy-ARM64 directory on Windows.
# Copies ONLY five already-installed executables from the owned House 2 router.
# Does not copy configuration, identity, passwords, private keys or state.
param([string]$SourceRouter = '192.168.254.1', [int]$SshPort = 2222)
$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$payload = Join-Path $root 'payload'
New-Item -ItemType Directory -Force $payload | Out-Null
if ($SourceRouter -notmatch '^\d{1,3}(\.\d{1,3}){3}$' -or $SshPort -lt 1 -or $SshPort -gt 65535) { throw 'Invalid router address or port' }
$src = [ordered]@{
  tailscale = '/data/tailscale/tailscale_1.106.4_arm64/tailscale'
  tailscaled = '/data/tailscale/tailscale_1.106.4_arm64/tailscaled'
  AdGuardHome = '/data/adguardhome/AdGuardHome'
  dnsprobe = '/data/g5tc-adblock/dnsprobe'
  lego = '/data/g5tc-manager/acme/lego'
}
foreach ($name in $src.Keys) {
  $remote = $src[$name]
  $destination = Join-Path $payload $name
  $remoteHashLine = & ssh -T -p $SshPort "root@$SourceRouter" "sha256sum '$remote'"
  if ($LASTEXITCODE -ne 0 -or "$remoteHashLine" -notmatch '^([a-fA-F0-9]{64})\s') { throw "Cannot read remote checksum: $name" }
  $expected = $Matches[1].ToLowerInvariant()
  if (Test-Path -LiteralPath $destination) {
    if ((Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash.ToLowerInvariant() -ne $expected) { throw "Existing file differs: $destination" }
    continue
  }
  $tmp = "$destination.partial"
  if (Test-Path -LiteralPath $tmp) { throw "Remove previous partial manually: $tmp" }
  $psi = New-Object System.Diagnostics.ProcessStartInfo
  $psi.FileName = (Get-Command ssh.exe).Source
  $psi.Arguments = "-T -p $SshPort root@$SourceRouter cat $remote"
  $psi.UseShellExecute = $false
  $psi.RedirectStandardOutput = $true
  $p = [System.Diagnostics.Process]::Start($psi)
  try {
    $stream = [System.IO.File]::Open($tmp, [System.IO.FileMode]::CreateNew)
    try { $p.StandardOutput.BaseStream.CopyTo($stream) } finally { $stream.Dispose() }
    $p.WaitForExit()
    if ($p.ExitCode -ne 0) { throw "SSH failed: $name" }
    if ((Get-FileHash -LiteralPath $tmp -Algorithm SHA256).Hash.ToLowerInvariant() -ne $expected) { throw "Checksum mismatch: $name" }
    Move-Item -LiteralPath $tmp -Destination $destination
    Write-Host "Verified: $name"
  } finally {
    $p.Dispose()
    if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp -Force }
  }
}
$recipient = Join-Path $env:LOCALAPPDATA 'G5TC-Backup\recipient.txt'
if (!(Test-Path -LiteralPath $recipient)) { throw 'Public recipient not found. Never use identity.txt.' }
$value = (Get-Content -LiteralPath $recipient -Raw).Trim()
if ($value -notmatch '^age1pq1[0-9a-z]+$') { throw 'Expected hybrid PUBLIC recipient only' }
[IO.File]::WriteAllText((Join-Path $root 'recipient.txt'), ($value + [char]10), [Text.Encoding]::ASCII)
Write-Host 'Executables and public recipient prepared. Fresh-house AdGuardHome.yaml and optional independent certificate pair are still required.'
Write-Host 'Run Complete-Payload.ps1 only after preparing the fresh-house configuration locally.'
