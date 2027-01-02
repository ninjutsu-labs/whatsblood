; The installer for Windows, for Inno Setup 6. tools/ci/windows.ps1 builds and tries it:
;   ISCC /DVersion=0.1.0 /DProgram=C:\...\whatsblood.exe /DOut=C:\...\out tools\windows\whatsblood.iss
; It installs for the person who starts it, so it needs no administrator.

#ifndef Version
  #error "Say which version: /DVersion=0.1.0"
#endif

[Setup]
AppId={{6F0B7C52-2C0E-4B7B-9E0D-5B1D2A7E4C11}
AppName=Whatsblood
AppVersion={#Version}
AppVerName=Whatsblood {#Version}
AppPublisher=The Whatsblood project
AppPublisherURL=https://github.com/ninjutsu-labs/whatsblood
AppSupportURL=https://github.com/ninjutsu-labs/whatsblood/issues
PrivilegesRequired=lowest
DefaultDirName={autopf}\Whatsblood
DisableProgramGroupPage=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
SetupIconFile=..\..\assets\icon.ico
UninstallDisplayIcon={app}\whatsblood.exe
UninstallDisplayName=Whatsblood
OutputDir={#Out}
OutputBaseFilename=whatsblood-windows-x64-setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern

[Messages]
ConfirmUninstall=Remove %1 from this computer?%n%nYour chats and settings stay.
UninstalledAll=%1 was removed.%n%nYour chats and settings are still there. To delete them too, delete the folder Whatsblood in AppData\Local, and the one in AppData\Roaming if version 0.1.0 left it there.

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; Flags: unchecked

[Files]
Source: "{#Program}"; DestDir: "{app}"; DestName: "whatsblood.exe"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\Whatsblood"; Filename: "{app}\whatsblood.exe"
Name: "{autodesktop}\Whatsblood"; Filename: "{app}\whatsblood.exe"; Tasks: desktopicon

[Registry]
; The program writes its name there for the notifications.
Root: HKCU; Subkey: "Software\Classes\AppUserModelId\Whatsblood"; Flags: dontcreatekey uninsdeletekey
; And here, when the person wants it to start with the computer.
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: none; ValueName: "Whatsblood"; Flags: dontcreatekey uninsdeletevalue

[Run]
Filename: "{app}\whatsblood.exe"; Description: "{cm:LaunchProgram,Whatsblood}"; Flags: nowait postinstall skipifsilent

[Code]
procedure CurStepChanged(CurStep: TSetupStep);
begin
  if (CurStep = ssPostInstall) and not FileExists(ExpandConstant('{sys}\vcruntime140.dll')) then
    SuppressibleMsgBox('Whatsblood needs one more thing: the "Microsoft Visual C++ Redistributable" (x64). Please install it from Microsoft before you start Whatsblood.', mbInformation, MB_OK, IDOK);
end;
