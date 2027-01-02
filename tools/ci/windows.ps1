# What .github/workflows/build.yml does on Windows. Usage: windows.ps1 setup|build|try|test|explain
# The files to upload land in $env:RUNNER_TEMP\out.
param([Parameter(Mandatory)][ValidateSet("setup", "build", "try", "test", "explain")][string]$Part)
$ErrorActionPreference = "Stop"
Set-Location "$PSScriptRoot\..\.."
$temp = $env:RUNNER_TEMP
$out = "$temp\out"

function Invoke-Setup {
  "Microsoft's compiler files and LLVM, which the computer has already"
  $vswhere = "${env:ProgramFiles(x86)}\Microsoft Visual Studio\Installer\vswhere.exe"
  $vs = & $vswhere -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
  if (-not $vs) { throw "Visual Studio's C++ tools were not found" }
  Import-Module "$vs\Common7\Tools\Microsoft.VisualStudio.DevShell.dll"
  Enter-VsDevShell -VsInstallPath $vs -SkipAutomaticLocation -DevCmdArguments "-arch=x64 -host_arch=x64" | Out-Null
  foreach ($name in "INCLUDE", "LIB", "LIBPATH", "WindowsSdkDir", "WindowsSDKVersion", "VCToolsInstallDir") {
    $value = [Environment]::GetEnvironmentVariable($name)
    if ($value) { "$name=$value" >> $env:GITHUB_ENV }
  }
  "$env:ProgramFiles\LLVM\bin" >> $env:GITHUB_PATH
  & "$env:ProgramFiles\LLVM\bin\clang.exe" --version

  "Blood"
  $file = "blood-0.0.30-windows-x86_64.zip"
  curl.exe -fsSL --retry 3 -o "$temp\$file" "https://github.com/anomalyco/blood/releases/download/v0.0.30/$file"
  if ($LASTEXITCODE -ne 0) { throw "the download failed" }
  $line = Get-Content tools\ci\blood-0.0.30.sha256 | Where-Object { $_.EndsWith("  $file") }
  $sum = (Get-FileHash "$temp\$file" -Algorithm SHA256).Hash.ToLower()
  if (-not $line -or $line.Split(" ")[0] -ne $sum) { throw "wrong checksum: $sum" }
  Expand-Archive "$temp\$file" "$temp\blood"
  "$temp\blood\bin" >> $env:GITHUB_PATH
  & "$temp\blood\bin\blood.exe" --version
}

function Invoke-Build {
  New-Item -ItemType Directory -Force build, $out, "$out\pictures" | Out-Null
  # A Windows without the "Visual C++ Redistributable" has no VCRUNTIME140.dll, and Blood links against it. So the
  # linker finds Microsoft's static libraries first, under the names it asks for. The rest of the C library, ucrt,
  # belongs to Windows. Blood clears the variables LINK and CCC_OVERRIDE_OPTIONS, so those do not help.
  $static = "$temp\static"
  New-Item -ItemType Directory -Force $static | Out-Null
  Copy-Item "$($env:VCToolsInstallDir)lib\x64\libcmt.lib" "$static\msvcrt.lib"
  Copy-Item "$($env:VCToolsInstallDir)lib\x64\libvcruntime.lib" "$static\vcruntime.lib"
  Copy-Item "$($env:WindowsSdkDir)Lib\$($env:WindowsSDKVersion)ucrt\x64\ucrt.lib" "$static\libucrt.lib"
  $lib = $env:LIB
  $env:LIB = "$static;$lib"
  try { blood build wb_app.main -o build/whatsblood.exe } finally { $env:LIB = $lib }
  if ($LASTEXITCODE -ne 0) { throw "blood build failed" }
  $inside = [Text.Encoding]::GetEncoding("iso-8859-1").GetString([IO.File]::ReadAllBytes((Resolve-Path build\whatsblood.exe)))
  if ($inside -match "(?i)(vcruntime|msvcp)[0-9_]+\.dll") { throw "the program needs $($Matches[0]), which not every Windows has" }

  $p = Start-Process build\whatsblood.exe -ArgumentList "--version" -PassThru -Wait -NoNewWindow -RedirectStandardOutput "$temp\version.txt"
  $words = "$(Get-Content "$temp\version.txt" -Raw)".Trim()
  if ($p.ExitCode -ne 0 -or $words -notmatch "^Whatsblood (\d+\.\d+\.\d+)$") { throw "--version: $($p.ExitCode) '$words'" }
  # The release asks for it, and cannot start a program for Windows.
  $Matches[1] | Set-Content "$out\pictures\version.txt" -NoNewline
  # One file, nothing to unpack. The licences are in it.
  Copy-Item build\whatsblood.exe "$out\whatsblood-windows-x64-portable.exe"

  "the window with the real client for a test server, and that server"
  $copy = "$temp\window-source"
  New-Item -ItemType Directory $copy | Out-Null
  Copy-Item workspace.blood, package.lock, pkg, libs $copy -Recurse
  Copy-Item tools\window\main.blood "$copy\pkg\wb_app\main.blood"
  Push-Location $copy
  try { blood build wb_app.main -o "$temp\window-probe.exe" } finally { Pop-Location }
  if ($LASTEXITCODE -ne 0) { throw "the window for a test server could not be built" }
  Push-Location tools\fakeserver
  try { go build -o "$temp\fakeserver.exe" . } finally { Pop-Location }
  if ($LASTEXITCODE -ne 0) { throw "the test server could not be built" }
}

# Starts the program, lets it draw a picture of its window and end.
function Test-Picture([string]$exe, [string]$png, [string[]]$more = @()) {
  $p = Start-Process $exe -ArgumentList (@("--demo", "--quiet", "--shot", "`"$png`"") + $more) -PassThru -RedirectStandardError "$temp\shot.txt"
  $null = $p.Handle # Without this the exit code is lost.
  $ended = $p.WaitForExit(60000)
  Get-Content "$temp\shot.txt"
  if (-not $ended) { $p.Kill(); throw "the picture took longer than a minute" }
  if ($p.ExitCode -ne 0) { throw "the picture failed: $($p.ExitCode)" }
  if ((Get-Item $png).Length -lt 100000) { throw "the picture is too small to be one" }
}

# What the Task Manager shows as memory: what is really in use and not shared. Room that is only set aside does not count.
function Get-Used([int]$id) {
  $found = Get-CimInstance Win32_PerfRawData_PerfProc_Process -Filter "IDProcess = $id"
  if (-not $found) { throw "no such process: $id" }
  "in use: $([math]::Round($found.WorkingSetPrivate / 1MB)) MB"
}

function Save-Screen([string]$png) {
  $r = [Windows.Forms.Screen]::PrimaryScreen.Bounds
  $b = New-Object Drawing.Bitmap $r.Width, $r.Height
  $g = [Drawing.Graphics]::FromImage($b)
  $g.CopyFromScreen($r.Location, [Drawing.Point]::Empty, $r.Size)
  $b.Save($png)
  $g.Dispose(); $b.Dispose()
}

# A message comes while another window has the keys and covers ours. Windows is set to "do not disturb" on this computer, so it shows
# no banner: the notification lies in the list that opens with the Windows key and N. It is clicked there.
function Show-Notification([string]$exe) {
  Add-Type -AssemblyName System.Windows.Forms, System.Drawing
  Add-Type -Namespace Try -Name User -MemberDefinition @"
[DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
[DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr w);
[DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
[DllImport("user32.dll")] public static extern void mouse_event(uint how, uint x, uint y, uint data, UIntPtr more);
[DllImport("user32.dll")] public static extern void keybd_event(byte key, byte scan, uint how, UIntPtr more);
[DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr w, int how);
"@
  $p = Start-Process $exe -PassThru
  Start-Sleep -Seconds 3
  $other = Start-Process notepad -PassThru
  try {
    Start-Sleep -Seconds 2
    $other.Refresh(); $p.Refresh()
    $null = [Try.User]::SetForegroundWindow($other.MainWindowHandle)
    $null = [Try.User]::ShowWindow($other.MainWindowHandle, 3) # As large as the screen.
    "before: the program has the keys: $([Try.User]::GetForegroundWindow() -eq $p.MainWindowHandle)"
    Start-Sleep -Seconds 6
    $known = Get-ItemProperty "HKCU:\Software\Classes\AppUserModelId\Whatsblood" -ErrorAction SilentlyContinue
    "its name in the registry: $($known.DisplayName)"
    "its picture: $($known.IconUri), $(if ($known.IconUri -and (Test-Path $known.IconUri)) { (Get-Item $known.IconUri).Length } else { 'no such file' })"
    foreach ($k in @(0x5B, 0), @(0x4E, 0), @(0x4E, 2), @(0x5B, 2)) { [Try.User]::keybd_event($k[0], 0, $k[1], [UIntPtr]::Zero) }
    Start-Sleep -Seconds 3
    Save-Screen "$out\pictures\whatsblood-windows-screen-list.png"
    "with the list open: the program has the keys: $([Try.User]::GetForegroundWindow() -eq $p.MainWindowHandle)"
    # The list does not tell other programs what is in it. The newest notification is always at the same place, the top right, and
    # the other window covers ours, so only the notification can bring it back.
    $null = [Try.User]::SetCursorPos([Windows.Forms.Screen]::PrimaryScreen.Bounds.Right - 180, 262)
    [Try.User]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero)
    [Try.User]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero)
    Start-Sleep -Seconds 2
    Save-Screen "$out\pictures\whatsblood-windows-screen-clicked.png"
    "after the click: the program has the keys: $([Try.User]::GetForegroundWindow() -eq $p.MainWindowHandle)"
  } finally { foreach ($x in $other, $p) { if (-not $x.HasExited) { $x.Kill() } } }
}

# Whether things really move in the window. The program counts its pictures. This computer draws in software and is slow, so what
# counts is that there are some on the way, and not how many. A server comes with the animations of Windows turned off, and then only
# soft changes stay. So both are looked at. Where nothing moves there is one picture.
function Test-Motion([string]$exe) {
  Add-Type -Namespace Try -Name Calm -MemberDefinition @"
[DllImport("user32.dll", EntryPoint = "SystemParametersInfoW")] public static extern bool Get(uint what, uint a, ref int on, uint how);
[DllImport("user32.dll", EntryPoint = "SystemParametersInfoW")] public static extern bool Set(uint what, uint a, IntPtr on, uint how);
"@
  $on = -1
  $null = [Try.Calm]::Get(0x1042, 0, [ref]$on, 0)
  $was = $on
  "the animations of Windows were: $on"
  try {
    foreach ($want in 0, 1) {
      if (-not [Try.Calm]::Set(0x1043, 0, [IntPtr]$want, 0)) { throw "the animations of Windows cannot be set" }
      $null = [Try.Calm]::Get(0x1042, 0, [ref]$on, 0)
      "the animations of Windows are now: $on"
      $level = if ($want) { "full" } else { "reduced" }
      $names = if ($want) { "panel", "react", "look", "send", "drop", "photo" } else { "panel", "look" }
      foreach ($name in $names) {
        $chat = if ($name -eq "photo") { "grandma" } else { "owls" }
        $p = Start-Process $exe -ArgumentList "--demo", "--quiet", "--chat", $chat, "--move", $name -PassThru -RedirectStandardError "$temp\move.txt"
        for ($i = 0; $i -lt 40 -and -not (Select-String -Path "$temp\move.txt" -Pattern "pictures in the window|could not begin" -Quiet); $i++) { Start-Sleep -Milliseconds 500 }
        if (-not $p.HasExited) { $p.Kill() }
        $p.WaitForExit()
        $said = Get-Content "$temp\move.txt" | Select-String "pictures in the window|could not begin"
        "moves: $said"
        if (-not ("$said" -match ": (\d+) pictures.*motion $level") -or [int]$Matches[1] -lt 3) { throw "nothing moves in the window, or not as Windows wishes: $name, $level" }
      }
    }
  } finally { $null = [Try.Calm]::Set(0x1043, 0, [IntPtr]$was, 0) }
}

# Who starts the program a second time gets the window that is open already. A window that was killed keeps nobody out.
function Test-Second([string]$exe, [string[]]$more) {
  # A type can be made once only.
  if (-not ("Try.Front" -as [type])) {
  Add-Type -Namespace Try -Name Front -MemberDefinition @"
[DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
[DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr w, int how);
[DllImport("user32.dll")] public static extern bool IsIconic(IntPtr w);
"@
  }
  $first = Start-Process $exe -ArgumentList $more -PassThru
  Start-Sleep -Seconds 3
  $first.Refresh()
  $window = $first.MainWindowHandle
  $null = [Try.Front]::ShowWindow($window, 6) # Small, in the bar at the bottom.
  Start-Sleep -Seconds 1
  "the first window is small: $([Try.Front]::IsIconic($window))"
  $second = Start-Process $exe -ArgumentList $more -PassThru
  $null = $second.Handle
  $ended = $second.WaitForExit(10000)
  "the second program ended: $ended, the first window is small: $([Try.Front]::IsIconic($window)), has the keys: $([Try.Front]::GetForegroundWindow() -eq $window)"
  if (-not $ended) { $second.Kill(); $first.Kill(); throw "the second program stayed" }
  if ($second.ExitCode -ne 0 -or [Try.Front]::IsIconic($window)) { $first.Kill(); throw "the second program did not bring the first window back: $($second.ExitCode)" }
  $first.Kill()
  $first.WaitForExit()
  $third = Start-Process $exe -ArgumentList $more -PassThru
  $null = $third.Handle
  if ($third.WaitForExit(4000)) { throw "a window that was killed keeps others out: $($third.ExitCode)" }
  $third.Kill()
  $third.WaitForExit()
}

# The folder for the files must not be a link itself: then a window says why nothing starts, and nothing is made. A link further up, like a
# user folder that was moved, is fine.
function Test-Link([string]$exe) {
  Add-Type -AssemblyName System.Windows.Forms, System.Drawing
  Add-Type -Namespace Try -Name Box -MemberDefinition @"
[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassName(IntPtr w, System.Text.StringBuilder name, int most);
"@
  New-Item -ItemType Directory -Force "$temp\elsewhere", "$temp\moved" | Out-Null
  New-Item -ItemType Junction -Path "$temp\linked.db-files" -Target "$temp\elsewhere" | Out-Null
  $p = Start-Process $exe -ArgumentList "--store", "`"$temp\linked.db`"" -PassThru
  Start-Sleep -Seconds 3
  $p.Refresh()
  $class = New-Object System.Text.StringBuilder 100
  $null = [Try.Box]::GetClassName($p.MainWindowHandle, $class, 100)
  "a folder that is a link: window '$($p.MainWindowTitle)' of the kind $class"
  Save-Screen "$out\pictures\whatsblood-windows-screen-link.png"
  $ended = $p.HasExited
  if (-not $ended) { $p.Kill(); $p.WaitForExit() }
  # #32770 is the kind of every message box.
  if ($ended -or "$class" -ne "#32770") { throw "no window says that the folder is a link" }
  if (Test-Path "$temp\linked.db") { throw "chats were made although the program did not start" }

  New-Item -ItemType Junction -Path "$temp\profile" -Target "$temp\moved" | Out-Null
  $before = $env:LOCALAPPDATA
  $env:LOCALAPPDATA = "$temp\profile"
  try { Test-Picture $exe "$temp\moved.png" } finally { $env:LOCALAPPDATA = $before }
  if (-not (Test-Path "$temp\moved\Whatsblood\cache\demo")) { throw "a moved user folder was not used" }
  "a link further up is fine"
}

# The window with the real client against the test server on this computer, never the real WhatsApp: it links by a picture of the screen,
# gets a message, starts again and is logged out. Its files have to lie where they belong and be closed to others.
function Test-Account {
  Add-Type -AssemblyName System.Windows.Forms, System.Drawing
  $home_ = "$temp\account-home"
  $empty = "$temp\account-empty"
  New-Item -ItemType Directory $home_, $empty | Out-Null
  # Closed to others, like the folder of a user. What lies below has to stay so.
  icacls $home_ /inheritance:r /grant:r "$($env:USERNAME):(OI)(CI)F" "SYSTEM:(OI)(CI)F" "Administrators:(OI)(CI)F" | Out-Null
  $server = Start-Process "$temp\fakeserver.exe" -PassThru -RedirectStandardOutput "$temp\ready.txt" -RedirectStandardError "$temp\fakeserver.txt"
  $before = $env:LOCALAPPDATA
  $env:LOCALAPPDATA = $home_
  $w = $null
  try {
    Wait-Until "the test server is there" { (Get-Content "$temp\ready.txt" -Raw) -match "root_key" }
    $ready = Get-Content "$temp\ready.txt" -Raw | ConvertFrom-Json
    $to = @("--url", $ready.ws, "--root", $ready.root_key, "--app-folder")
    $state = { Invoke-RestMethod "$($ready.control)/state" }
    $start = { param($more) Start-Process "$temp\window-probe.exe" -ArgumentList ($to + $more) -WorkingDirectory $empty -PassThru -RedirectStandardError "$temp\window.txt" }
    $close = { param($p) $null = $p.Handle; $p.Refresh(); $null = $p.CloseMainWindow(); if (-not $p.WaitForExit(20000)) { throw "the window does not close" } }

    $w = & $start @()
    Start-Sleep -Seconds 4
    Save-Screen "$out\pictures\whatsblood-windows-account-before.png"
    if ((& $state).dials -ne 0) { throw "a connection without a yes" }
    "memory before anything is linked"
    try { & "$PSScriptRoot\memory.ps1" -Id $w.Id -Inside } catch { "no answer: $_" }
    & $close $w

    $w = & $start @("--agreed")
    Wait-Until "the phone has read the code from the screen" {
      Save-Screen "$temp\code.png"
      try { (Invoke-RestMethod "$($ready.control)/scan-image" -Method Post -InFile "$temp\code.png" -ContentType "image/png") -match "ok" } catch { $false }
    }
    Wait-Until "linked" { (& $state).phase -eq "ready" }
    $null = Invoke-RestMethod "$($ready.control)/send" -Method Post -Body "The moon is up" -ContentType "text/plain"
    Wait-Until "the message has arrived" { (& $state).delivered }
    Start-Sleep -Seconds 2
    Save-Screen "$out\pictures\whatsblood-windows-account-linked.png"
    "memory just after linking"
    try { & "$PSScriptRoot\memory.ps1" -Id $w.Id -Inside } catch { "no answer: $_" }
    & $close $w
    Wait-Until "the server sees that nobody is there" { (& $state).phase -eq "closed" }

    "its files"
    Get-ChildItem $home_ -Recurse | ForEach-Object { "$($_.FullName.Substring($home_.Length)) $($_.Length)" }
    if (Get-ChildItem $empty -Force) { throw "files in the folder it was started from: $((Get-ChildItem $empty -Recurse -Force).FullName)" }
    $keys = Get-ChildItem $home_ -Recurse -Directory -Filter "*-keys"
    if (@($keys).Count -ne 1) { throw "there is not one folder for the keys: $($keys.FullName)" }
    foreach ($place in @($keys.Parent.FullName, $keys.FullName) + @(Get-ChildItem $keys.FullName -File).FullName) {
      $who = (Get-Acl $place).Access | Where-Object { $_.AccessControlType -eq "Allow" } | ForEach-Object { $_.IdentityReference.Value }
      "$($place.Substring($home_.Length)): $($who -join ", ")"
      $others = $who | Where-Object { $_ -match "\\Users$|Everyone|Authenticated Users" }
      if ($others) { throw "$others may open $place" }
    }

    $w = & $start @()
    Wait-Until "there again after a new start" { (& $state).phase -eq "ready" }
    Start-Sleep -Seconds 2
    Save-Screen "$out\pictures\whatsblood-windows-account-again.png"
    # As long as the demo has before it is measured.
    Start-Sleep -Seconds 6
    $w.Refresh()
    "memory of its own with an account: $([math]::Round($w.PrivateMemorySize64 / 1MB)) MB"
    $used = try { Get-Used $w.Id } catch { "no answer: $_" }
    $used
    try { & "$PSScriptRoot\memory.ps1" -Id $w.Id -Inside } catch { "no answer: $_" }
    # The goal is under 100 MB, as the Task Manager shows it. Without an answer there is nothing to judge.
    if ($used -match "in use: (\d+)" -and [int]$Matches[1] -gt 100) { throw "with an account $($Matches[1]) MB are in use" }
    $null = Invoke-RestMethod "$($ready.control)/unlink" -Method Post
    Start-Sleep -Seconds 3
    Save-Screen "$out\pictures\whatsblood-windows-account-out.png"
    & $close $w
  } catch {
    "what was said"; Get-Content "$temp\window.txt", "$temp\fakeserver.txt" -Tail 30 -ErrorAction SilentlyContinue
    Save-Screen "$out\pictures\whatsblood-windows-account-wrong.png"
    throw
  } finally {
    $env:LOCALAPPDATA = $before
    foreach ($p in $w, $server) { if ($p -and -not $p.HasExited) { $p.Kill(); $p.WaitForExit() } }
  }
}

function Wait-Until([string]$what, [scriptblock]$done) {
  for ($i = 0; $i -lt 60; $i++) { if (& $done) { return }; Start-Sleep -Milliseconds 500 }
  throw "after 30 seconds still not: $what"
}

function Invoke-Try {
  $exe = "$out\whatsblood-windows-x64-portable.exe"
  Test-Picture $exe "$out\pictures\whatsblood-windows.png"
  # A server comes without what plays videos; every Windows at home has it.
  $null = Install-WindowsFeature Server-Media-Foundation
  # The emoji come from Windows itself, so somebody should see them.
  Test-Picture $exe "$out\pictures\whatsblood-windows-emoji.png" @("--over", "emoji")
  foreach ($name in "flags", "proof", "files", "sending", "hanging", "photo", "film", "find", "rich", "key", "menu", "select", "forward", "info", "people", "crowd", "call", "prefs", "privacy", "phone", "before", "record", "recorded", "stickers", "qr", "coming", "unlink", "unlinked", "readers", "about", "license") { Test-Picture $exe "$out\pictures\whatsblood-windows-$name.png" @("--over", $name) }
  foreach ($name in "votes", "ask") { Test-Picture $exe "$out\pictures\whatsblood-windows-$name.png" @("--over", $name, "--chat", "werewolves") }
  Test-Picture $exe "$out\pictures\whatsblood-windows-cards.png" @("--chat", "dentist")
  Test-Motion $exe
  Test-Picture $exe "$out\pictures\whatsblood-windows-sticker.png" @("--chat", "grandma")
  Test-Picture $exe "$out\pictures\whatsblood-windows-voice.png" @("--chat", "werewolves")
  # Blood orders Hebrew and Arabic differently on each system, so somebody should see them too.
  Test-Picture $exe "$out\pictures\whatsblood-windows-names.png" @("--over", "names", "--chat", "cousins")

  "the licences"
  $p = Start-Process $exe -ArgumentList "--licenses" -PassThru -Wait -NoNewWindow -RedirectStandardOutput "$temp\licenses.txt"
  if ($p.ExitCode -ne 0 -or -not (Select-String -Quiet -SimpleMatch "GNU AFFERO GENERAL PUBLIC LICENSE" "$temp\licenses.txt")) { throw "--licenses does not print them" }

  "under another name, from a folder it may not write to"
  $locked = "$temp\read only"
  New-Item -ItemType Directory $locked | Out-Null
  $odd = "$locked\Meine Fledermaus $([char]0x05E9)$([char]0x05DC).exe"
  Copy-Item $exe $odd
  icacls $locked /deny "$($env:USERNAME):(OI)(CI)(WD,AD)" | Out-Null
  $refused = $false
  try { Set-Content "$locked\x.txt" "x" -ErrorAction Stop } catch { $refused = $true }
  if (-not $refused) { throw "the folder can be written to, so this proves nothing" }
  Push-Location $locked
  try { Test-Picture $odd "$temp\odd.png" } finally { Pop-Location }

  "like a double click"
  $p = Start-Process $exe -PassThru
  $null = $p.Handle
  if ($p.WaitForExit(8000)) { throw "the program closed by itself: $($p.ExitCode)" }
  $p.Refresh()
  $mb = [math]::Round($p.PrivateMemorySize64 / 1MB)
  "window: '$($p.MainWindowTitle)', memory of its own: $mb MB"
  try { Get-Used $p.Id } catch { "no answer: $_" }
  try { & "$PSScriptRoot\memory.ps1" -Id $p.Id -Inside } catch { "no answer: $_" }
  $p.Kill()
  # It was 92 MB on 2 January 2027, and 142 with coloured edges of letters.
  if ($mb -gt 120) { throw "the program takes $mb MB, more than the 120 it may" }

  "a second start"
  Test-Second $exe @("--demo")
  Test-Second $exe @("--store", "`"$temp\second.db`"")

  "links"
  Test-Link $exe

  "an account"
  Test-Account

  "a notification"
  # It only tells what it sees: whether Windows shows one depends on the computer, and a person looks at the pictures.
  try { Show-Notification $exe } catch { "no answer: $_" }

  "the installer"
  $version = Get-Content "$out\pictures\version.txt" -Raw
  & "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe" /Qp "/DVersion=$version" "/DProgram=$exe" "/DOut=$out" tools\windows\whatsblood.iss
  if ($LASTEXITCODE -ne 0) { throw "the installer could not be built" }

  "install, start, remove"
  $app = "$env:LOCALAPPDATA\Programs\Whatsblood"
  $link = "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Whatsblood.lnk"
  $chats = "$env:LOCALAPPDATA\Whatsblood\kept.txt"
  $quiet = "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART"
  New-Item -ItemType File -Force $chats | Out-Null
  $p = Start-Process "$out\whatsblood-windows-x64-setup.exe" -ArgumentList ($quiet + "/LOG=`"$temp\setup.txt`"") -PassThru
  $null = $p.Handle
  if (-not $p.WaitForExit(120000)) { $p.Kill(); throw "installing took longer than two minutes" }
  if ($p.ExitCode -ne 0) { throw "installing failed: $($p.ExitCode)" }
  if (-not (Test-Path $link)) { throw "it is not in the start menu" }
  if (Test-Path "$([Environment]::GetFolderPath("Desktop"))\Whatsblood.lnk") { throw "an icon on the desktop that nobody asked for" }
  $files = (Get-ChildItem $app -Recurse -File | Sort-Object Name).Name -join " "
  if ($files -ne "unins000.dat unins000.exe whatsblood.exe") { throw "other files were installed: $files" }
  Test-Picture "$app\whatsblood.exe" "$temp\installed.png"
  $run = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
  Set-ItemProperty $run -Name Whatsblood -Value "`"$app\whatsblood.exe`""
  Start-Process "$app\unins000.exe" -ArgumentList $quiet
  Wait-Until "the program is gone" { -not (Test-Path $app) -and -not (Test-Path $link) }
  if ((Get-Item $run).GetValue("Whatsblood")) { throw "removing the program left it starting with the computer" }
  if (Test-Path "HKCU:\Software\Classes\AppUserModelId\Whatsblood") { throw "removing the program left its name in the registry" }
  if (-not (Test-Path $chats)) { throw "removing the program took the chats with it" }
}

function Invoke-Test {
  blood test --all-reaching
  if ($LASTEXITCODE -ne 0) { throw "blood test failed" }
}

# What helps to find the cause after something failed.
function Invoke-Explain {
  $ErrorActionPreference = "Continue"
  "--- compiler"; Get-Command clang, lld-link, link, blood -ErrorAction SilentlyContinue | Format-Table Name, Source -AutoSize | Out-String -Width 200
  "--- graphics"; Get-CimInstance Win32_VideoController | Format-List Name, DriverVersion
  "--- files"; Get-ChildItem build, $out -Recurse -Depth 2 -ErrorAction SilentlyContinue | Format-Table Length, FullName -AutoSize | Out-String -Width 200
  "--- what the programs said"; Get-Content "$temp\version.txt", "$temp\shot.txt" -ErrorAction SilentlyContinue
  Get-Content "$temp\setup.txt" -Tail 40 -ErrorAction SilentlyContinue
  if (Test-Path build\whatsblood.exe) { "--- libraries it needs"; llvm-readobj --coff-imports build\whatsblood.exe | Select-String "^  Name:" }
  "--- crashes"; Get-WinEvent -FilterHashtable @{ LogName = "Application"; ProviderName = "Application Error", "Windows Error Reporting"; StartTime = (Get-Date).AddMinutes(-60) } -ErrorAction SilentlyContinue | Select-Object -First 5 | Format-List TimeCreated, Message
}

switch ($Part) {
  "setup" { Invoke-Setup }
  "build" { Invoke-Build }
  "try" { Invoke-Try }
  "test" { Invoke-Test }
  "explain" { Invoke-Explain }
}
"OK: windows $Part, next: the next part"
exit 0
