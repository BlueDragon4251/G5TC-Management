$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
Add-Type -AssemblyName System.Drawing
$bmp = [Drawing.Bitmap]::new(64,64)
$g = [Drawing.Graphics]::FromImage($bmp)
$g.Clear([Drawing.Color]::FromArgb(8,17,31))
$p = [Drawing.Pen]::new([Drawing.Color]::DeepSkyBlue,4)
$g.DrawRectangle($p,12,12,40,40)
foreach($i in 20,32,44){
  $g.DrawLine($p,$i,4,$i,12)
  $g.DrawLine($p,$i,52,$i,60)
  $g.DrawLine($p,4,$i,12,$i)
  $g.DrawLine($p,52,$i,60,$i)
}
$g.FillRectangle([Drawing.Brushes]::DeepSkyBlue,22,22,20,20)
$g.Dispose()
$icon = [Drawing.Icon]::FromHandle($bmp.GetHicon())
$stream = [IO.File]::Create("$PSScriptRoot\Agent\agent.ico")
$icon.Save($stream)
$stream.Dispose()
$bmp.Dispose()
dotnet build Agent/Agent.csproj -c Release -o bin
if ($LASTEXITCODE) {throw 'Build failed'}
$compiler = Join-Path ([Environment]::GetFolderPath('ProgramFilesX86')) 'Inno Setup 6\ISCC.exe'
if (!(Test-Path $compiler)) {choco install innosetup -y --no-progress}
& $compiler setup.iss
if ($LASTEXITCODE) {throw 'Installer failed'}
Copy-Item README.md out/
if ($env:GITHUB_ACTIONS -eq 'true') {
  $dir = "$env:RUNNER_TEMP\G5TC-Test"
  function Invoke-CheckedProgram($file,$arguments){
    $proc = Start-Process $file -ArgumentList $arguments -PassThru
    if (!$proc.WaitForExit(60000)) { $proc.Kill(); throw "Timeout $file" }
    if ($proc.ExitCode -ne 0) {throw "$file exited $($proc.ExitCode)"}
  }
  Invoke-CheckedProgram '.\out\G5TC-Agent-Setup-1.0.0.exe' "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /DIR=`"$dir`""
  Invoke-CheckedProgram "$dir\G5TC-Agent.exe" '--self-test'
  Invoke-CheckedProgram "$dir\unins000.exe" '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART'
  if (Test-Path "$dir\G5TC-Agent.exe") {throw 'Uninstall failed'}
}
