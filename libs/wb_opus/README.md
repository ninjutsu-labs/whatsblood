# wb_opus

Writes speech as a voice message: Opus in an Ogg file, one voice. Plain Blood, needs nothing.

```blood
let w = wb_opus.Writer.new(1)
let file = w.add(sound)        // 16-bit numbers, 48,000 for each second, in parts of any size
file.append_move(w.end())
```

- **Ported from [libopus](https://github.com/xiph/opus)**, commit 02ba31e11009478dfde4a0604f2e56a8cefd7548, and only the part that is
  needed: the half for music (CELT) with fixed settings. 32 kbit/s, pieces of 20 ms, up to 12 kHz. It does not read Opus.
- **Checked** with the decoder of libopus, that of ffmpeg and that of Windows.
- **By hand:** `blood build wb_opus.trial.main --release -o trial`, then `trial IN OUT`. IN is raw sound, for example from
  `ffmpeg -i in.mp3 -ar 48000 -ac 1 -f s16le IN`.

Licence: [MIT](LICENSE). The parts of libopus keep their BSD licence, which is in the same file.
