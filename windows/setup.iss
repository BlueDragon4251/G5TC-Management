[Setup]
AppId=G5TC.Windows.Agent
AppName=G5TC Agent
AppVersion=1.0.0
DefaultDirName={localappdata}\Programs\G5TC-Agent
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
SetupIconFile=Agent\agent.ico
UninstallDisplayIcon={app}\G5TC-Agent.exe
OutputBaseFilename=G5TC-Agent-Setup-1.0.0
OutputDir=out
Compression=lzma2
WizardStyle=modern
MinVersion=10.0
[Languages]
Name: "de"; MessagesFile: "compiler:Languages\German.isl"
[Tasks]
Name: "desktop"; Description: "Desktop-Verknüpfung erstellen"; Flags: unchecked
[Files]
Source: "bin\*"; DestDir: "{app}"; Excludes: "*.pdb"; Flags: ignoreversion
Source: "QRCoder-License.txt"; DestDir: "{app}"
Source: "README.md"; DestDir: "{app}"
[Icons]
Name: "{userprograms}\G5TC Agent"; Filename: "{app}\G5TC-Agent.exe"
Name: "{userdesktop}\G5TC Agent"; Filename: "{app}\G5TC-Agent.exe"; Tasks: desktop
[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueName: "G5TC Agent"; Flags: dontcreatekey uninsdeletevalue
[Run]
Filename: "{app}\G5TC-Agent.exe"; Description: "G5TC Agent öffnen"; Flags: postinstall nowait skipifsilent
[Code]
function InitializeSetup(): Boolean;
var
  ReleaseValue: Cardinal;
begin
  Result := RegQueryDWordValue(HKLM, 'SOFTWARE\Microsoft\NET Framework Setup\NDP\v4\Full', 'Release', ReleaseValue) and (ReleaseValue >= 528040);
  if not Result then MsgBox('Microsoft .NET Framework 4.8 erforderlich.', mbError, MB_OK);
end;
