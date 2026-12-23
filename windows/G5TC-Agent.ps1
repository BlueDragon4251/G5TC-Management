#requires -Version 7.2
[CmdletBinding()]
param(
    [ValidateSet('1','2')][string]$House = '1',
    [string]$Fingerprint,
    [switch]$AllowLock,
    [switch]$AllowShutdown,
    [switch]$SelfTest
)
$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'Windows mit interaktiver Anmeldung erforderlich.' }
if (-not ('G5tcAgentTransport' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.Net.Http;
using System.Net.Security;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
public static class G5tcAgentTransport {
    [DllImport("user32.dll", SetLastError=true)]
    public static extern bool LockWorkStation();
    public static HttpClient Create(string pin) {
        var handler = new HttpClientHandler { AllowAutoRedirect = false, UseProxy = false, UseCookies = false };
        handler.ServerCertificateCustomValidationCallback = (request, cert, chain, errors) =>
            cert != null && (errors & SslPolicyErrors.RemoteCertificateNameMismatch) == 0 &&
            cert.NotBefore <= DateTime.Now && cert.NotAfter > DateTime.Now &&
            String.Equals(cert.GetCertHashString(HashAlgorithmName.SHA256),pin,StringComparison.OrdinalIgnoreCase);
        return new HttpClient(handler) { Timeout=TimeSpan.FromSeconds(6), MaxResponseContentBufferSize=4096 };
    }
}
'@ -ReferencedAssemblies 'System.Net.Http','System.Net.Security','System.Security.Cryptography','System.Security.Cryptography.X509Certificates','System.Runtime.InteropServices','System.Net.Primitives'
}
function Get-G5PairCode([string]$Secret) {
    return [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::ASCII.GetBytes($Secret))).ToLowerInvariant()
}
function Test-G5Action([string]$Action, [bool]$Lock, [bool]$Power) {
    return (($Action -ceq 'pc-lock' -and $Lock) -or ($Action -ceq 'pc-shutdown' -and $Power))
}
if ($SelfTest) {
    $probe = [G5tcAgentTransport]::Create(('a' * 64))
    $probe.Dispose()
    if ((Get-G5PairCode 'abc') -cne 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad') { throw 'Pairing' }
    if ((Test-G5Action 'pc-lock' $false $false) -or (Test-G5Action 'pc-shutdown' $true $false) -or (Test-G5Action 'other' $true $true) -or !(Test-G5Action 'pc-lock' $true $false)) { throw 'Action policy' }
    Write-Output 'Agent self-test passed'
    return
}
if (!$Fingerprint) { $Fingerprint = Read-Host 'SHA-256 aus der gekoppelten Master-App' }
$pin = $Fingerprint.Replace(':','').Trim().ToUpperInvariant()
if ($pin -cnotmatch '^[A-F0-9]{64}$') { throw 'Ungültiger Router-Fingerabdruck' }
$ip = if ($House -eq '1') { '192.168.8.1' } else { '192.168.254.1' }
$uri = "https://$($ip):9443/v1/pc"
$folder = Join-Path $env:LOCALAPPDATA 'G5TC'
[void][IO.Directory]::CreateDirectory($folder)
$file = Join-Path $folder ("pc-$House-$pin.xml")
if (!(Test-Path -LiteralPath $file)) {
    $value = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
    ConvertTo-SecureString -String $value -AsPlainText -Force | Export-Clixml -LiteralPath $file -NoClobber
}
$secure = Import-Clixml -LiteralPath $file
$token = [Net.NetworkCredential]::new('', $secure).Password
if ($token -cnotmatch '^[0-9a-f]{64}$') { throw 'Lokale Kopplung ungültig' }
Write-Host "Haus $House · Öffentlicher Kopplungscode für Master"
Write-Host (Get-G5PairCode $token) -ForegroundColor Cyan
Write-Host "Sperren $AllowLock · Herunterfahren $AllowShutdown · Strg+C beendet den Agenten."
$client = [G5tcAgentTransport]::Create($pin)
$client.DefaultRequestHeaders.Authorization = [Net.Http.Headers.AuthenticationHeaderValue]::new('Bearer', $token)
$client.DefaultRequestHeaders.Add('X-Home-Protect','1')
$ack = ''
$ok = $false
$last = ''
try {
    while ($true) {
        try {
            $os = Get-CimInstance -ClassName Win32_OperatingSystem -Property FreePhysicalMemory,Version
            $json = @{
                Name=$env:COMPUTERNAME; OS="Windows-$($os.Version)"
                RAMMiB=[long]($os.FreePhysicalMemory / 1024)
                FreeMiB=[long]([IO.DriveInfo]::new('C').AvailableFreeSpace / 1MB)
                Ack=$ack; OK=[bool]$ok
            } | ConvertTo-Json -Compress
            $payload = [Net.Http.StringContent]::new($json,[Text.Encoding]::UTF8,'application/json')
            $response = $null
            try {
                $response = $client.PostAsync($uri,$payload).GetAwaiter().GetResult()
                if (!$response.IsSuccessStatusCode) { throw "Status $([int]$response.StatusCode)" }
                $cmd = $response.Content.ReadAsStringAsync().GetAwaiter().GetResult() | ConvertFrom-Json
            } finally {
                $payload.Dispose()
                if ($null -ne $response) { $response.Dispose() }
            }
            if ($last -ne 'OK') { Write-Host 'Verbunden'; $last='OK' }
            if ($cmd.ID -cmatch '^[0-9a-f]{64}$' -and $cmd.ID -cne $ack -and $cmd.Action) {
                $ack = $cmd.ID
                $ok = $false
                if (Test-G5Action $cmd.Action $AllowLock.IsPresent $AllowShutdown.IsPresent) {
                    if ($cmd.Action -ceq 'pc-lock') { $ok = [G5tcAgentTransport]::LockWorkStation() }
                    elseif ($cmd.Action -ceq 'pc-shutdown') {
                        $confirmation = (New-Object -ComObject WScript.Shell).Popup('G5TC Master möchte diesen PC herunterfahren. Jetzt zulassen?',15,'G5TC Master',292)
                        if ($confirmation -eq 6) {
                            & "$env:SystemRoot\System32\shutdown.exe" /s /t 0
                            $ok = $LASTEXITCODE -eq 0
                        }
                    }
                }
            }
        } catch {
            if ($last -ne 'Error') { Write-Warning 'Warte auf LAN, Kopplung und passenden Router-Fingerabdruck.'; $last='Error' }
        }
        Start-Sleep -Seconds 8
    }
} finally { $client.Dispose() }
