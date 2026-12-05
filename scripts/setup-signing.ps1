# Run on YOUR Windows PC (PowerShell 7, JDK 17+ and authenticated gh CLI).
# First create the android-release environment on GitHub and restrict it to main.
[CmdletBinding()]
param([string]$KeyPath = "$HOME\.g5tc-signing\g5tc-release.p12", [switch]$Upload)
$ErrorActionPreference = 'Stop'
if ($PSVersionTable.PSVersion.Major -lt 7) { throw 'PowerShell 7 required.' }
$repo = 'BlueDragon4251/G5TC-Management'
$alias = 'g5tc-release'
$keytool = (Get-Command keytool -ErrorAction Stop).Source
if ($Upload) {
    $gh = (Get-Command gh -ErrorAction Stop).Source
    & $gh auth status
    if ($LASTEXITCODE -ne 0) { throw 'Authenticate gh first.' }
}
$KeyPath = [IO.Path]::GetFullPath($KeyPath)
if ([IO.Path]::GetExtension($KeyPath) -ne '.p12') { throw 'Use a .p12 path.' }
New-Item -ItemType Directory -Path (Split-Path $KeyPath) -Force | Out-Null
if (Test-Path $KeyPath) {
    Write-Host 'Existing key will be reused. No new key will be generated.'
}
$secure = Read-Host 'Keystore password (new key: at least 12 characters)' -AsSecureString
$ptr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
$cert = [IO.Path]::GetTempFileName()
function Send-GhSecret([string]$Name,[string]$Value) {
    $psi = [Diagnostics.ProcessStartInfo]::new()
    $psi.FileName = $gh
    $psi.UseShellExecute = $false
    $psi.RedirectStandardInput = $true
    foreach($arg in @('secret','set',$Name,'--repo',$repo,'--env','android-release')) {
        $psi.ArgumentList.Add($arg)
    }
    $p = [Diagnostics.Process]::Start($psi)
    try {
        $p.StandardInput.Write($Value)
        $p.StandardInput.Close()
        $p.WaitForExit()
        if ($p.ExitCode -ne 0) { throw "GitHub secret update failed: $Name" }
    } finally { $p.Dispose() }
}
try {
    $password = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($ptr)
    if ($password.Length -lt 12 -or $password -match '[\r\n]') { throw 'Password must be at least 12 characters, no line breaks.' }
    $env:G5TC_KEYTOOL_PASS = $password
    if (!(Test-Path $KeyPath)) {
        & $keytool -genkeypair -storetype PKCS12 -keystore $KeyPath -alias $alias -keyalg RSA -keysize 3072 -sigalg SHA256withRSA -validity 10000 -dname 'CN=G5TC Management, O=G5TC Management' -storepass:env G5TC_KEYTOOL_PASS -keypass:env G5TC_KEYTOOL_PASS
        if ($LASTEXITCODE -ne 0) { throw 'Key generation failed.' }
    }
    & $keytool -exportcert -keystore $KeyPath -storetype PKCS12 -alias $alias -storepass:env G5TC_KEYTOOL_PASS -file $cert
    if ($LASTEXITCODE -ne 0) { throw 'Key or password invalid.' }
    $fingerprint = (Get-FileHash -LiteralPath $cert -Algorithm SHA256).Hash.ToLowerInvariant()
    Write-Host "Public APK signing certificate SHA256: $fingerprint"
    Write-Host "Private key file: $KeyPath"
    Write-Host 'Keep a secure offline backup of this file and password. Never commit or share the key.'
    if ($Upload) {
        # Refuse replacing an already-pinned release certificate with a different key.
        $old = & $gh variable list --repo $repo --env android-release --json name,value
        if ($LASTEXITCODE -ne 0) { throw 'Cannot inspect environment variables. Create android-release first.' }
        $entry = @($old | Out-String | ConvertFrom-Json) | Where-Object name -eq 'G5TC_SIGNING_CERT_SHA256'
        if ($entry -and $entry.value -ne $fingerprint) { throw 'Existing release certificate differs. Refusing key rotation.' }
        Send-GhSecret 'G5TC_SIGNING_KEY_B64' ([Convert]::ToBase64String([IO.File]::ReadAllBytes($KeyPath)))
        Send-GhSecret 'G5TC_SIGNING_PASSWORD' $password
        & $gh variable set G5TC_SIGNING_CERT_SHA256 --body $fingerprint --repo $repo --env android-release
        if ($LASTEXITCODE -ne 0) { throw 'Certificate pin upload failed.' }
        Write-Host 'Signing environment configured. Run Signed Android releases on main.'
    }
} finally {
    Remove-Item Env:G5TC_KEYTOOL_PASS -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath $cert -Force -ErrorAction SilentlyContinue
    $password = $null
    [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($ptr)
    $secure.Dispose()
}
