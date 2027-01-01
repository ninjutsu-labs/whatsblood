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
  New-Item -ItemType Directory -Force build, $out | Out-Null
  blood build wb_app.main -o build/whatsblood.exe
  if ($LASTEXITCODE -ne 0) { throw "blood build failed" }

  $p = Start-Process build\whatsblood.exe -ArgumentList "--version" -PassThru -Wait -NoNewWindow -RedirectStandardOutput "$temp\version.txt"
  $words = "$(Get-Content "$temp\version.txt" -Raw)".Trim()
  if ($p.ExitCode -ne 0 -or $words -notmatch "^Whatsblood (\d+\.\d+\.\d+)$") { throw "--version: $($p.ExitCode) '$words'" }
  $version = $Matches[1]
  $top = "$out\whatsblood-$version"
  New-Item -ItemType Directory "$top\licenses-blood" | Out-Null
  Copy-Item build\whatsblood.exe $top
  Copy-Item LICENSE "$top\LICENSE.txt"
  Copy-Item libs\wb_desktop\LICENSE "$top\LICENSE-wb_desktop.txt"
  (Get-Content tools\release\README-windows.txt -Raw).Replace("@VERSION@", $version) | Set-Content "$top\README.txt" -NoNewline
  foreach ($name in "LICENSE", "THIRD-PARTY-NOTICES.md", "UNICODE-LICENSE.txt") { Copy-Item "$temp\blood\$name" "$top\licenses-blood" }
}

# Draws a picture, and starts the program like a double click.
function Invoke-Try {
  $exe = (Get-Item "$out\whatsblood-*\whatsblood.exe").FullName
  $png = "$out\whatsblood-windows.png"
  $p = Start-Process $exe -ArgumentList "--demo", "--quiet", "--shot", "`"$png`"" -PassThru -RedirectStandardError "$temp\shot.txt"
  $null = $p.Handle # Without this the exit code is lost.
  $ended = $p.WaitForExit(60000)
  Get-Content "$temp\shot.txt"
  if (-not $ended) { $p.Kill(); throw "the picture took longer than a minute" }
  if ($p.ExitCode -ne 0) { throw "the picture failed: $($p.ExitCode)" }
  if ((Get-Item $png).Length -lt 100000) { throw "the picture is too small to be one" }

  $p = Start-Process $exe -PassThru
  $null = $p.Handle
  if ($p.WaitForExit(8000)) { throw "the program closed by itself: $($p.ExitCode)" }
  $p.Refresh()
  "window: '$($p.MainWindowTitle)', memory of its own: $([math]::Round($p.PrivateMemorySize64 / 1MB)) MB"
  $p.Kill()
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
