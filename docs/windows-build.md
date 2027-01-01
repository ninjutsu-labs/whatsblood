# A Windows build of the demo

Checked on 1 January 2027 with Blood 0.0.30. **Nobody has started the program on Windows yet.** What is proven and what is
not is marked below.

On Windows, Blood's window library draws with Direct3D 12 and DirectWrite from Windows itself. So the program needs no
extra DLL for drawing, unlike on Linux.

## Way 1: build on Windows (recommended)

Blood's release has a native Windows compiler, `blood-0.0.30-windows-x86_64.zip` (117 MB, checksum in `SHA256SUMS.txt`).
A Windows computer or a `windows-2025` runner also needs LLVM (Clang 16 or newer, with `lld-link`) and the Visual Studio
Build Tools with the Windows SDK. Then:

```powershell
blood build wb_app.main -o whatsblood.exe
.\whatsblood.exe --demo
```

Not tried yet.

## Way 2: translate on Linux, link on Windows

```sh
blood build wb_app.main --emit-ir --target x86_64-pc-windows-msvc -o build/win
```

**Proven:** this works. The whole app with its database becomes 274 LLVM files and Blood's own Windows C files, 195 MB, in 7
seconds. The folder needs no Blood on the other side: in the "x64 Native Tools" prompt of Visual Studio,
`powershell -File build\win\bootstrap.ps1` compiles and links it with Clang. This is how Blood builds its own Windows tools.

**Not tried:** the link on Windows. It cannot be done here, because it needs Microsoft's SDK.
Do not publish the folder: its `MANIFEST.txt` holds paths of the computer that made it.

## What the app itself still lacks on Windows

| Part | On Windows today |
|---|---|
| Window, text, emoji, database, search | The same code; should work, not tried |
| File picker, paste files, open a file, notifications | Say that they do not work; `libs/wb_desktop` is for Linux so far |
| Folders for settings and cache | Uses `XDG_CONFIG_HOME` or `HOME`; should become `%APPDATA%` and `%LOCALAPPDATA%` |
| Right-to-left lines | The repair in `bidi.blood` is for Linux only. Windows lays them out itself; look at the "Cousins" chat |

## Proposal

One workflow on GitHub's `windows-2025` runner that follows way 1, runs `blood test`, draws one picture with
`whatsblood.exe --demo --shot demo.png`, and keeps the program and the picture as files of the run. The runner has Clang
and the SDK already. No workflow is added until that is decided.
