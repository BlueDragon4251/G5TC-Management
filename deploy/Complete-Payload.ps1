# Generate local payload checksums after fresh-house configuration is prepared.
$ErrorActionPreference = 'Stop'
$dir = Join-Path $PSScriptRoot 'payload'
$files = @('tailscale','tailscaled','AdGuardHome','dnsprobe','lego','AdGuardHome.yaml')
$lines = foreach ($name in $files) {
  $p = Join-Path $dir $name
  if (!(Test-Path -LiteralPath $p -PathType Leaf)) { throw "Missing $name" }
  "$((Get-FileHash -LiteralPath $p -Algorithm SHA256).Hash.ToLowerInvariant())  $name"
}
[IO.File]::WriteAllText((Join-Path $dir 'SHA256SUMS'), (($lines -join [char]10) + [char]10), [Text.Encoding]::ASCII)
Write-Host 'Payload checksums created. Do not upload the prepared directory to GitHub: local configuration may contain secrets.'
