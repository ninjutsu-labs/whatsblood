# A Windows build of the demo

Checked on 1 January 2027 with Blood 0.0.30. **The program runs on Windows 11**, tried by hand and by every run of
`.github/workflows/build.yml`, which builds it, draws a picture, installs and removes it, and runs all tests.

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

This is what `tools/ci/windows.ps1` does.

## Way 2: translate on Linux, link on Windows

```sh
blood build wb_app.main --emit-ir --target x86_64-pc-windows-msvc -o build/win
```

**Proven:** this works. The whole app with its database becomes 274 LLVM files and Blood's own Windows C files, 195 MB, in 7
seconds. The folder needs no Blood on the other side: in the "x64 Native Tools" prompt of Visual Studio,
`powershell -File build\win\bootstrap.ps1` compiles and links it with Clang. This is how Blood builds its own Windows tools.

**Not tried:** the link on Windows. It cannot be done here, because it needs Microsoft's SDK.
Do not publish the folder: its `MANIFEST.txt` holds paths of the computer that made it.

## What the download holds

Two files, each complete: `whatsblood-windows-x64-setup.exe` installs for one person, `whatsblood-windows-x64-portable.exe` is the
program itself and runs from any folder under any name. Both keep their data in the same folders of the user. The licences are in
the program: the page "About", or `--licenses`. `tools/release/licenses.py` puts them there.

Choosing, pasting, dragging in and opening files, and copying the Print key's picture, go through Windows' own functions in
`libs/wb_windows`.

## What the app itself still lacks on Windows

| Part | On Windows today |
|---|---|
| Emoji in colour | Blood draws text in one colour there. Direct2D paints each emoji into a picture (`libs/wb_windows`), and we put it between the words (`pkg/wb_app/emoji.blood`). Still in one colour: while typing in the message field, and in lines with right-to-left letters. Windows has no pictures of flags and shows two letters |
| Notifications | `libs/wb_windows` shows them through Windows itself. For that the program writes its name into the registry, `HKCU\Software\Classes\AppUserModelId\Whatsblood`; the uninstaller takes it out again |
| Start with the computer | A line in `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, only after the person switched it on in the settings; the uninstaller takes it out again |
| Right-to-left lines | The repair in `bidi.blood` is for Linux only. Windows lays them out itself; look at the "Cousins" chat |
| Check for a damaged file | Only one connection can have the file open there. So the thread of the store reads it through itself, after half a minute without a question, and stops as soon as somebody asks for something |

## How to read the memory on Windows

1. Start `whatsblood.exe --demo`, click a chat, do not touch it for 30 seconds.
2. Task Manager, "Details", right click on the column titles, "Select columns": "Memory (active private working set)" and
   "Dedicated GPU memory". Note both for `whatsblood.exe`, and the name of the graphics card.
3. Optional, with 2 million messages (4 minutes, 1 GB of disk): `blood build wb_store.bench.main --release -o bench.exe`,
   `bench.exe fill real.db real`, then `whatsblood.exe --store real.db` and the same again.

Windows counts differently from the PSS in [measurements.md](measurements.md): shared system libraries are left out.
