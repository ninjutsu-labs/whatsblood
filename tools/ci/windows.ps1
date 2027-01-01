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
  New-Item -ItemType Directory -Force build, $out, "$out\pictures", "$temp\static" | Out-Null
  $lib = "$($env:VCToolsInstallDir)lib\x64"
  $ucrt = "$($env:WindowsSdkDir)Lib\$($env:WindowsSDKVersion)ucrt\x64\ucrt.lib"
  Copy-Item "$lib\libcmt.lib" "$temp\static\msvcrt.lib"
  Copy-Item "$lib\libvcruntime.lib" "$temp\static\vcruntime.lib"
  Copy-Item $ucrt "$temp\static\libucrt.lib"
  $was = $env:LIB
  foreach ($way in "folder", "link", "clang") {
    "=== $way"
    if ($way -eq "folder") { $env:LIB = "$temp\static;$was" }
    if ($way -eq "link") { $env:LINK = "libcmt.lib libvcruntime.lib ucrt.lib" }
    if ($way -eq "clang") { $env:BLOOD_WIN_DIRECT_LLD = "0"; $env:CCC_OVERRIDE_OPTIONS = "# s/-lmsvcrt/-llibcmt/ s/-lvcruntime/-llibvcruntime/ +-Wl,/NODEFAULTLIB:msvcrt +-Wl,/NODEFAULTLIB:vcruntime +-Wl,/NODEFAULTLIB:libucrt" }
    "// $way" | Add-Content pkg\wb_app\words.blood
    $t = Get-Date
    blood build wb_app.main -o "build/$way.exe"
    "way ${way}: exit $LASTEXITCODE after $([math]::Round(((Get-Date) - $t).TotalSeconds)) s"
    $env:LIB = $was; $env:LINK = $null; $env:BLOOD_WIN_DIRECT_LLD = $null; $env:CCC_OVERRIDE_OPTIONS = $null
    if (Test-Path "build/$way.exe") {
      $inside = [Text.Encoding]::GetEncoding("iso-8859-1").GetString([IO.File]::ReadAllBytes((Resolve-Path "build\$way.exe")))
      "way ${way}: needs $(([regex]::Matches($inside, '(?i)(vcruntime|msvcp|api-ms-win-crt-|ucrtbase)[a-z0-9_-]*\.dll') | ForEach-Object Value | Sort-Object -Unique) -join ' ')"
      $p = Start-Process "build\$way.exe" -ArgumentList "--version" -PassThru -Wait -NoNewWindow
      "way ${way}: starts with $($p.ExitCode)"
      Copy-Item "build\$way.exe" "$out\$way.exe"
      foreach ($name in "files", "hanging") { Test-Picture "$out\$way.exe" "$out\pictures\$way-$name.png" @("--over", $name) }
      "way ${way}: draws"
    }
  }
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

function Wait-Until([string]$what, [scriptblock]$done) {
  for ($i = 0; $i -lt 60; $i++) { if (& $done) { return }; Start-Sleep -Milliseconds 500 }
  throw "after 30 seconds still not: $what"
}

function Invoke-Try {
  "left out"
}

function Invoke-Test {
  "left out"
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
