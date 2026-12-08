; FastPick-Setup.exe: installs FastPick for this Windows user (no admin). Built by tools/build.ps1:
;   ISCC /DAppVersion=x.y.z installer\fastpick.iss   (expects dist\FastPick.exe)

#ifndef AppVersion
  #error Pass /DAppVersion=x.y.z
#endif

[Setup]
AppId=FastPick
AppName=FastPick
AppVersion={#AppVersion}
AppVerName=FastPick {#AppVersion}
AppPublisher=Coldobird
AppPublisherURL=https://github.com/Coldobird/stremio-fastpick
AppSupportURL=https://github.com/Coldobird/stremio-fastpick/issues
UninstallDisplayName=FastPick (Stremio add-on)
UninstallDisplayIcon={app}\FastPick.exe
DefaultDirName={localappdata}\Programs\FastPick
DisableDirPage=yes
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
CloseApplications=no
SetupIconFile=..\assets\logo.ico
WizardSmallImageFile=wizard-small-58.bmp,wizard-small-110.bmp
WizardImageAlphaFormat=defined
WizardStyle=modern
Compression=lzma2/ultra64
SolidCompression=yes
OutputDir=..\dist
OutputBaseFilename=FastPick-Setup
VersionInfoVersion={#AppVersion}
VersionInfoProductName=FastPick
VersionInfoDescription=FastPick setup

[Messages]
ReadyLabel2b=Setup will:%n%n- install FastPick and start it with Windows%n- turn on a local debug port in Stremio (127.0.0.1:9223), so FastPick can update its list and see your add-ons (on some PCs Windows asks you to allow this once)%n- restart Stremio if needed, so that setting takes effect%n%nUninstalling FastPick undoes all of this. Click Install to continue.
FinishedLabel=FastPick is running and starts with Windows.%n%nIf Stremio asks, click Install.
UninstalledAll=FastPick was removed from this PC.%n%nIn Stremio, remove it too: Add-ons > FastPick > Uninstall.

[InstallDelete]
; left by FastPick.exe 1.1.x
Type: files; Name: "{app}\logo.png"

[Files]
Source: "..\dist\FastPick.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\FastPick"; Filename: "{app}\FastPick.exe"; Comment: "FastPick settings"

[Run]
Filename: "{app}\FastPick.exe"; Parameters: "--setup"; StatusMsg: "Starting FastPick..."; Flags: waituntilterminated

[UninstallRun]
Filename: "{app}\FastPick.exe"; Parameters: "--uninstall"; RunOnceId: "StopFastPick"; Flags: waituntilterminated

[UninstallDelete]
; settings, history and log
Type: filesandordirs; Name: "{app}"

[Code]
// The running FastPick.exe would lock the file being replaced.
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Code: Integer;
begin
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM FastPick.exe', '', SW_HIDE, ewWaitUntilTerminated, Code);
  Sleep(500);
  Result := '';
end;
