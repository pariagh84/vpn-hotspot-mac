; The installer for Windows. desktop.sh gives it the names.
[Setup]
AppId=pariagh84.{#Id}
AppName={#Name}
AppVersion={#Version}
AppPublisher=pariagh84
AppPublisherURL=https://github.com/pariagh84
DefaultDirName={autopf}\{#Name}
DisableProgramGroupPage=yes
DisableDirPage=yes
DisableReadyPage=yes
WizardStyle=modern
SetupIconFile={#Icon}
UninstallDisplayIcon={app}\{#Id}.exe
OutputDir={#Out}
OutputBaseFilename={#Id}-{#Version}-windows-{#Arch}-setup
Compression=lzma2/max
SolidCompression=yes
MinVersion=10.0.17763
; The tunnel is started as administrator, so no other program may change its files.
PrivilegesRequired=admin
CloseApplications=yes
#if Arch == "arm64"
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#else
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
#endif
#if Files == "1"
ChangesAssociations=yes
#endif

[Files]
Source: "{#Source}\*"; DestDir: "{app}"; Flags: recursesubdirs ignoreversion

[Icons]
Name: "{autoprograms}\{#Name}"; Filename: "{app}\{#Id}.exe"; Comment: "{#About}"
Name: "{autodesktop}\{#Name}"; Filename: "{app}\{#Id}.exe"; Tasks: desktop

[Tasks]
Name: desktop; Description: "Put an icon on the desktop"

#if Files == "1"
[Registry]
Root: HKA; Subkey: "Software\Classes\{#Id}.file"; ValueType: string; ValueData: "VPN configuration"; Flags: uninsdeletekey
Root: HKA; Subkey: "Software\Classes\{#Id}.file\DefaultIcon"; ValueType: string; ValueData: "{app}\{#Id}.exe,0"
Root: HKA; Subkey: "Software\Classes\{#Id}.file\shell\open\command"; ValueType: string; ValueData: """{app}\{#Id}.exe"" ""%1"""
Root: HKA; Subkey: "Software\Classes\.ehi\OpenWithProgids"; ValueType: string; ValueName: "{#Id}.file"; ValueData: ""; Flags: uninsdeletevalue
Root: HKA; Subkey: "Software\Classes\.hat\OpenWithProgids"; ValueType: string; ValueName: "{#Id}.file"; ValueData: ""; Flags: uninsdeletevalue
Root: HKA; Subkey: "Software\Classes\.ha\OpenWithProgids"; ValueType: string; ValueName: "{#Id}.file"; ValueData: ""; Flags: uninsdeletevalue
#endif

[Run]
Filename: "{app}\{#Id}.exe"; Description: "Open {#Name}"; Flags: nowait postinstall skipifsilent runasoriginaluser
