# Measurements

Real numbers, also the ones we miss. Every change that makes one clearly worse has to explain itself.

**Where:** 1 January 2027, Linux, AMD EPYC 9355 (32 cores, shared with other work, load 10 to 15), Blood 0.0.30, release build.
**No graphics card:** a virtual screen (Xvfb), and the processor draws everything in software. So "showing it" is slower here
than on a normal computer, and the memory holds a software graphics driver that a normal computer does not load.

**The test set `real`:** 2,000,000 messages in 3,000 chats, one chat with 300,000, over 46 months. Text like in real chats:
65,000 different words in Latin, Cyrillic, Arabic, Hebrew and Chinese script, a few words in most messages and most words
rare, one link in 25 messages, one message in 330 with 600 words. Everybody in it is made up by a formula.

## How to measure

```sh
blood build wb_app.main -o build/whatsblood
blood build wb_store.bench.main --release -o build/bench
build/bench fill build/real.db real                         # once, 4 minutes; "huge" is simpler text, nothing is 100,000 messages
build/bench ask build/real.db                               # the database alone, 5 seconds
build/bench export build/real.db                            # reading the first large chat as an export does, 6 seconds
tools/measure.sh build/whatsblood build/real.db             # the real window, 50 seconds
cp build/real.db build/busy.db
tools/measure.sh build/whatsblood build/busy.db --grow      # while new messages are saved without a pause, 10 seconds
tools/measure.sh build/whatsblood build/real.db --cold      # like the first start of the day, 3 times, 30 seconds
```

## The window, with 2 million messages

"On screen" means from the key or click until the answer was drawn and shown. Each number is the worst of all runs.
"Cold" is like the first start after the computer was switched on: nothing of the file is in the system's memory yet (nine runs).

| What | Goal | Warm | Cold | While saving without a pause |
|---|---|---|---|---|
| Chat list and newest messages on screen after the start | under 1 s | **0.15 s** | **0.17 s** | **0.16 s** |
| Open a chat, slowest of 40 | under 50 ms | **30 ms** | **39 ms** | **49 ms** |
| Open the biggest chat | under 50 ms | **13 ms** | **20 ms** | **25 ms** |
| The very first search, one letter | under 100 ms | **51 ms** | 137 ms, **missed** | **58 ms** |
| The other searches, slowest of 7 | under 100 ms | **55 ms** | **49 ms** | **49 ms** |
| A frame while scrolling, our own work, slowest of 600 | under 16 ms | **6 ms** | **11 ms** | **9 ms** |
| A frame while scrolling, showing it, 99 of 100 | | 17 ms | 21 ms | 20 ms |
| A frame while scrolling, showing it, slowest of 600 | | 24 ms | 43 ms | 25 ms |
| A frame while typing, our own work, slowest of 100 | under 16 ms | **1.6 ms** | **2.3 ms** | **4.0 ms** |
| Processor time in 10 s of doing nothing | close to 0 | **0 ms** | | |

The links of the biggest chat, 60 at once, are on its page after 18 ms at most, and the list of starred messages, empty here, after 13 ms. The
test messages hold no photos and no stars, so those two lists are not measured with content yet. The first start with a file from
before these lists takes about 4 seconds, once.

Reading 300,000 messages of one chat for an export takes 5.6 s, its slowest page of 500 takes 15 ms. Writing them comes on top, in a
thread of its own. With the menus, lists and the export of 2 January 2027 (load 12 to 28) a frame while scrolling took up to 7.4 ms of our own
work in three of four runs, and 30.5 ms once, in the fourth, right after a build. The program itself held 47 MB.

On 2 January 2027, with the computer busy with other work (load about 40), the start took up to 0.19 s, and in one of five runs one
frame while scrolling took 37 ms. The slowest frame of the other four was 9 ms. The table has the numbers without that load.
Six more runs on the same day under a load of 50 to 70, 3600 frames in all, did not bring that frame back: the slowest took 7.4 ms.
What caused it is not known.

With the names after an @, the settings and the notifications, still on 2 January and under a load of 34 to 46 (two runs): opening a chat took
up to 27 ms, the biggest one up to 12 ms, a frame while scrolling up to 5.9 ms of our own work (1200 frames), while typing up to 1.1 ms, and
doing nothing still 0 ms. The memory was 150 MB.
With files, the state of the chats and the kept names merged, under a load of about 30: a chat up to 28 ms, the biggest 14 ms, a frame while
scrolling up to 8.8 ms (600 frames), typing 1.1 ms, 150 MB. At rest one of four rounds counted 10 ms, the smallest step there is, the others 0.

With the menu of a chat, stickers, GIFs and voice notes, on the same day under a load of 35 to 38 (one run): opening a chat took 11.4 ms in the
middle and 20.9 ms at worst, the biggest chat 9.6 ms, our own work for a frame while scrolling 6.2 ms at worst, typing 1.3 ms at worst, and
showing a frame while scrolling 17.4 ms at worst. At rest the program did nothing in 10 seconds. Memory stayed at 150 MB.

With everything that moves, on the same day under a load of 20 to 26 (two runs, 2 million messages): our own work for a frame took at worst
2.1 ms while a panel comes, 10.3 ms while the emoji come, 1.2 ms while the theme changes, 1.6 ms for a reaction and 2.9 ms for the drop.
Showing such a frame took 3 to 12 ms in the middle, and up to 61 ms at worst, which is software drawing on a busy computer. Scrolling took up to
7.5 ms of our own work, opening a chat up to 26 ms, typing 1.4 ms. At rest the program did nothing in 10 seconds, and memory stayed at 153 MB.
In the real window, filmed from the screen, a panel has 23 pictures on its way, a change of the theme 46 and a reaction 72.

On Windows (the test server, 2 January) the program had 142 MB of its own with coloured edges of letters (ClearType) and 92 MB without them,
one measurement each. Side by side the letters look equally sharp, so the program turns the coloured edges off. `BLOOD_UI_CLEARTYPE=1` brings
them back for a comparison.

The two searches were that slow in the one run that also brought the file to a new version. In the run after it they took 36 ms and
34 ms.

**Missed:**

- The first one-letter search after the computer was switched on: 106 to 137 ms. In one run of the database alone it
  took 257 ms. The search has to read its part of the file from the disk first. Every later search is fast.
- Opening a chat while messages are saved without a pause takes up to 49 ms, so there is no room left under the 50 ms.
- The slowest frames go over 16 ms in showing them, which is software drawing here. This has to be measured again on a
  computer with a graphics card.

## Memory

After 30 seconds idle at 1280x800 with a chat open and 2 million messages: **149 MB** PSS (2 January 2027). The goal is under 100 MB, so it is
**missed here**. Where it goes (resident memory, 154 MB together):

| Part | MB |
|---|---|
| Software graphics driver (LLVM and lavapipe), only without a graphics card | 61 |
| Heap: our own data, Blood, the window library, and what the software driver puts there | 42 |
| Graphics memory: pictures, letters, the window itself; with a card it lies on the card | 19 |
| System libraries | 11 |
| Fonts and emoji | 8 |
| The program file with Blood's runtime, SQLite and our code | 7 |
| `wgpu-native` | 6 |

- A real driver comes on top of the rest. **On a Windows computer with a graphics card the Task Manager shows 113.9 MB** (version
  0.1.0, demo, 0 % processor at rest), so the goal is missed there too. What these are is not looked at yet.
- **On GitHub's Windows computer, which has no graphics card, it is 92 MB, of that 48 in use** (demo at rest, 2 January 2027; 142 before the coloured edges of letters were off).
  Windows draws everything by itself there, in the memory of the program. It is measured at every build, so a change that makes it
  grow is seen; it says little about a computer with a card.
- **The colour of the emoji had cost about 65 MB there:** 125 MB before them, 196 to 206 MB with them. Each size of emoji kept a
  drawing engine of Windows for itself. Now one draws all sizes, and is given back five seconds after the last new emoji.
- **The history costs next to nothing:** the heap is 42 MB with 2 million messages and 39 MB in a demo chat without any message.
- The app keeps at most 860 messages of one chat in memory.

**With an account** against the fake server (2 January 2027, Linux without a graphics card, measured alone): 110 MB, of that
42 MB of its own. The rest are libraries, most of it the software graphics driver; beside three other windows, which share them, it is 82 MB. While
200,000 old messages come in, 64 MB are its own. When they are through, the store lets go of what it kept and the system gets it back: 46 MB, and 43 after
the next start. They are saved after 14 seconds, and **no picture needed 8 ms of work** meanwhile, also not while the memory goes back. At rest, linked or stopped: 0 ms of work in 4 seconds.
To measure: `tools/window/build.sh`, then `tools/window/try.py … load reads`.

**With an account on GitHub's Windows computer** (2 January 2027): 35 MB are in use, which is what the Task Manager shows, and 82 MB are set aside. The demo with
its pictures: 48 and 92. Every build measures it, and fails when an account has more than 100 MB in use.

**What the graphics library reserves:** on Linux, Blood draws with `wgpu-native`. Its official build, which we use, reserves
graphics memory in blocks that start at 128 MiB on the card and 64 MiB visible to the processor. Reserved is not used, so here it
does not count as memory. How a real driver counts it is not known yet. **It cannot be set from outside**: no
environment variable and no call does it. It takes a build from source with one changed line (Blood's `pkg/ui/README.md`), and
then the blocks start at 8 and 4 MiB. We have not tried that. On Windows it does not matter, because Blood uses Direct3D 12
there, without `wgpu-native`.

## Photos in a conversation

They are decoded on a thread of their own, at the size in which they are shown. A chat with large photos, before and after:

| | In the window's thread | Beside it |
|---|---|---|
| Slowest frame while they appear | 171.6 ms | **1.4 ms** |
| The newest photo is on screen after | 191 ms | **109 ms** |

## Search in the database alone

`build/bench ask` on a warm file, slowest of four, 50 results, inside one chat up to 1000, because one steps through
them. "First" is when the window shows the first ones. The rest comes month by month from another thread, and typing on stops
it. Inside a chat "all" means up to 1000 results, for which every month is read; the load was 19 there.

| Search | First | All |
|---|---|---|
| one letter: `b`, `t` | 22, 24 ms | 19, 25 ms |
| a very common word: `the` | 10 ms | 11 ms |
| four common words together | 4 ms | 4 ms |
| `ba`, `bat` | 10, 4 ms | 10, 4 ms |
| a Chinese sign: `日` | 2 ms | 2 ms |
| a word that is only in the oldest month | 6 ms | 5 ms |
| two frequent words that never meet (50,000 messages each) | | 12 ms |
| a word that does not exist | | 5 ms |
| in the biggest chat: `b`, `the`, `pancakes`, a word that is not there | 12, 5, 1 ms | 11, 4, 181, 18 ms |
| in a small chat: `b`, `the`, two words that never meet | 5, 2 ms | 335, 133, 11 ms |

**How:** a plain full-text index does not do it. With 2 million messages a one-letter search ends with "query exceeds resource
limit", because bsqlite collects all hits before it gives the newest. So every word is stored with its month in front. The
search asks the newest month first and stops when it has enough.

**Price:** the file has 923 MB for 2 million messages (631 MB with the simpler text). Saving makes about 8,000 messages a second.

## Hours of reading

The real client, without the window and only reading, against our own server for 150 minutes. First 50,000 old messages, then 44,868 new
ones from a person, a group of 50 and the own phone, about five in a second. The line broke 18 times.

| after | memory | work of the processor so far |
|---|---|---|
| 1 minute | 33.4 MB | 2 s |
| 51 minutes | 30.4 MB | 21 s |
| 101 minutes | 25.8 MB | 40 s |
| 150 minutes | 26.4 MB | 57 s |

Memory does not grow. Every new message is in the store exactly once, none had to be asked for again, and nothing went out that is not on
the list for reading. The log had 132 kB at the end. To run it: `WB_MINUTES=150 go test -timeout 4h -run HoursOfReading -v .` in
`tools/fakeserver`.

## Clearing a chat

With the real client against our own server, on a busy computer (a load of 37), a chat with one person:

| Messages | not seen any more after | gone from the file after | a new message meanwhile: middle, 95 %, worst |
|---|---|---|---|
| 20,000 | 27 ms | 1.2 s | 12, 13, 14 ms |
| 100,000 | 87 ms | 6.7 s | 13, 15, 24 ms |

**How:** the chat hides everything up to the last cleared message at once. The messages then go 200 at a time, each step with its
own save and a pause after it, and after a new start it goes on where it was.

**The worst case:** an older message of this chat arrives in the middle of it, a star is taken away, or two chats turn out to be one
person. Then the rest is cleared in one go first, so that nothing goes that nobody has cleared. New messages wait for that: 1.0 s with
20,000 messages, 8.5 s with 100,000.

## Who has read a message in a big group

A group of 1,000 people, with the real client against our own server (a load of 20). Each of them says that they have my message, and
later that they have read it. The numbers are the work of the processor for all 1,000 of one kind together:

| How they come | page with the readers closed: has it, read it | page open: has it, read it |
|---|---|---|
| all at once | 20, 40 ms | 50, 30 ms |
| one by one | 0.65, 0.74 s | 1.2, 1.2 s |

**How:** counting comes first. Who it was is looked up only when enough people are there for a new tick, and not any more when everybody
has read it. The open page rests after each update for twenty times as long as the update took. Before that, a receipt that came alone
cost 10 ms.

## Somebody with a new phone number

The chat stays, and every message in the file is looked at once, so that nothing in it names the old number any more. 1.9 s with
2 million messages, on a busy computer. It happens once for each new number, and only the database waits for it
(`build/bench commit COPY`, the last line).

## The check of the file

Opening reads only what is needed (0.4 to 15 ms). Blood's normal opening reads the whole file, 0.5 to 3 s. So the full check runs
on its own thread beside the work, 7.5 s for 631 MB: after the program ended badly, and once a week. Damage gives a
message and stops all saving. It finds every broken page of the test file, but not a letter that changed inside a text: SQLite
keeps no checksum of the content.
On Windows the thread of the store does it itself when nobody has asked for anything for 30 s. Measured on Linux with 2 million messages
in 927 MB: 12.2 s (10.3 s beside the work), 43 MB of memory. A question stops it after 57 µs, and opening the file again takes 8 ms.

## Tests

419 tests of all packages, among them a power cut at every single write while saving, and a full disk:

| `blood test --all-reaching` | |
|---|---|
| all of them run | 18 s |
| again without a change | 16 s (the tests of the window always run, because Blood cannot prove that its C libraries stayed the same) |
| `make check`, all of the gate, with the Go tests | 20 to 35 s |
