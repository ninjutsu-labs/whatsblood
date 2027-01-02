<h1 align="center">
  <a href="https://ninjutsu-labs.github.io/whatsblood/"><img src="assets/banner.svg" alt="Whatsblood: a small, fast desktop client for WhatsApp, written in Blood. Work in progress, and still early."></a>
</h1>

<p align="center">
  For Linux, macOS and Windows. No browser inside. Red by default, obviously.<br>
  <strong>Target: 100% <a href="https://github.com/anomalyco/blood">Blood</a>. Built 100% by AI agents.</strong>
</p>

> [!IMPORTANT]
> **Unofficial.** Whatsblood is an independent hobby project. It is not made by, associated with or endorsed by WhatsApp
> or Meta.

> [!WARNING]
> **Work in progress, and very early.** There is no release yet, and it cannot connect to WhatsApp yet.

## Screenshots

| Blood | Dark | Light |
|:---:|:---:|:---:|
| <img src="docs/screenshots/blood.png" width="270" alt="The Blood theme: a group chat with replies, reactions and a file"> | <img src="docs/screenshots/dark.png" width="270" alt="The dark theme: a chat with two pictures"> | <img src="docs/screenshots/light.png" width="270" alt="The light theme with the emoji picker open"> |

<sub>Drawn by the real program in its demo mode on Linux. Everybody in it is made up. Click a picture to see it big.</sub>

## What works today?

With your real WhatsApp: nothing, ha ha. But the demo, with made-up chats that write back, already does almost everything
you do in a day.

| In the demo | Windows | Linux |
|---|:---:|:---:|
| **Chats** | | |
| Direct chats and groups, filters for unread and groups | ✅ | ✅ |
| Pin, mute, archive, mark as unread, clear, delete | ✅ | ✅ |
| Start a new chat or group, add and remove members, make admins | ✅ | ✅ |
| Page about a chat: media, files, links, members | ✅ | ✅ |
| **Messages** | | |
| Text, links, every emoji | ✅ | ✅ |
| Reply, react, edit, forward, star, delete, select several | ✅ | ✅ |
| Name people with @, see who has read a message | ✅ | ✅ |
| Polls, contact cards, places, disappearing messages | ✅ | ✅ |
| **Photos, videos, files** | | |
| Send one or many, with a look and a caption first | ✅ | ✅ |
| Paste from the clipboard | ✅ | ✅ |
| Drag and drop | ✅ | 🔜 |
| Look at photos full size, with the others of the chat below | ✅ | ✅ |
| Watch videos | ✅ | in your video player |
| **Voice notes, stickers, GIFs** | | |
| Hear voice notes | ✅ | in your audio player |
| Record voice notes | ✅ | 🔜 |
| Send stickers, make your own from a picture | ✅ | ✅ |
| Play GIFs | ✅ | in your video player |
| **Around it** | | |
| Search in all chats, or inside one | ✅ | ✅ |
| Notifications, start with the computer | ✅ | ✅ |
| Themes Blood, Dark and Light, five sizes, soft animations | ✅ | ✅ |
| Settings for privacy, storage and the Enter key | ✅ | ✅ |

✅ works · 🔜 planned

**With WhatsApp: 🚧 being built.** Linking by QR code, encryption, receiving messages and loading the history work against our
own test server. They are switched off in the app until we trust them. The first version that links will only read.

**Later:** macOS, communities, status and channels. **Not planned yet:** calls.

What comes when: [the roadmap](docs/roadmap.md).

### Try the demo

On Linux with [Blood](https://github.com/anomalyco/blood) 0.0.30 and Clang. It needs no account and no network:

```sh
make setup
make run-demo
```

Downloads for Windows and Linux will follow with the first release.

## Why

<img src="assets/mascot.svg" align="right" width="150" alt="The Whatsblood mascot: a dripping red chat bubble with googly eyes and vampire fangs">

The official desktop app is slow and uses a lot of memory. We want the same familiar way of working in one small native
program.

And honestly: we just wanted to play around with [Blood](https://github.com/anomalyco/blood). It is a young programming
language, and a chat client is a fun way to find out what it can do.

## The plan

Version 1 links to your phone by QR code and does the everyday things fast: direct and group chats, text, emoji, replies,
reactions, search, and sending all kinds of media: photos, videos, audio, documents, stickers and voice notes. Status comes
later. Calls are out for now.

- **All Blood:** see [below](#how-much-of-it-is-blood) for what is and what is not.
- **Native:** it talks to WhatsApp directly, as a linked device. It does not wrap WhatsApp Web.
- **Fast, also with a huge history:** it should feel the same with 2 million messages as with 2,000. Goals: usable in under a
  second, first search results in under 100 ms.
- **Light:** the goal is under 100 MB of memory with a chat open. What we measured so far, and
  what we missed: [docs/measurements.md](docs/measurements.md).
- **Local:** your chats stay on your computer. No telemetry.
- **Three themes:** Blood (the default), Dark and Light.

The full design: [docs/superpowers/specs/2027-01-01-whatsblood-design.md](docs/superpowers/specs/2027-01-01-whatsblood-design.md).

## How much of it is Blood?

The target is 100%: everything we write for the app is Blood, without a single C file of ours. Some things around it are
not, and we would rather show them than hide them:

| Part | Blood? |
|---|---|
| Window, chats, search, WhatsApp protocol | 🩸 Yes |
| Database: [`bsqlite`](https://github.com/anomalyco/blood/tree/HEAD/pkg/bsqlite), a SQLite written in Blood | 🩸 Yes |
| Encryption and secure connection | 🩸 Yes |
| Blood's window library | Mostly. It contains C and Objective-C code to talk to each system's graphics |
| `wgpu-native`, the graphics library on Linux | No, it is written in Rust |
| Test tools, such as our fake WhatsApp server | No, Go. They are not part of the app |

## Built by agents

All of Whatsblood is written by AI coding agents: the code, the tests, the design, this page, and even the logo. A human
has the ideas, makes the decisions and tries the result. Agents also review each other's work, but that does not replace
an independent human security check, and there has not been one.

## Before you use it, once there is something to use

- WhatsApp does not approve unofficial clients. It may restrict or ban an account that uses one. Use a spare account.
- The encryption is written entirely in Blood and has had no outside audit, neither our part nor Blood's own. Do not rely on
  it for anything sensitive.
- It will have no features for bulk messages, scraping or watching other people.

## Standing on the shoulders of

Whatsblood would not be possible without the people who worked all this out first. Thank you.

| Project | What we learn or port from it | Licence |
|---|---|---|
| [Whats4Linux](https://github.com/lugvitc/whats4linux) | Our reference for a native client: features, behaviour and the idea of a demo mode | AGPL-3.0 |
| [whatsmeow](https://github.com/tulir/whatsmeow) | The WhatsApp protocol: linking, messages, groups, sync, media | MPL-2.0 |
| [Signal's specifications](https://signal.org/docs/) | The end-to-end encryption, which we write from these documents | Public domain |
| [whatsapp-rust](https://github.com/oxidezap/whatsapp-rust) | Showed us how a fast client can be built. We copy no code from it | MIT, parts BSD-3-Clause |
| [libsignal-protocol-go](https://github.com/tulir/libsignal-protocol-go) | A second source to check our encryption against | GPL-3.0 |
| [libopus](https://github.com/xiph/opus) | How voice messages are encoded. Our encoder is a port of the part we need | BSD-3-Clause |
| [Blood](https://github.com/anomalyco/blood) | The language, its window library and its database | MIT |

## Licence

Everything here is open source. The folder tells you which licence applies:

| Part | Licence | In short |
|---|---|---|
| The app (`pkg/` and everything not listed below) | [AGPL-3.0](LICENSE) | Use, change and share it. Every version you share stays open source |
| WhatsApp protocol (`libs/wb_protocol`) | [MPL-2.0](libs/wb_protocol/LICENSE) | Use it in any program. Share your changes to our files |
| Encryption (`libs/wb_signal`) | [MIT](libs/wb_signal/LICENSE) | Use it for anything, keep the notice |
| QR code (`libs/wb_qr`) | [MIT](libs/wb_qr/LICENSE) | The same |
| Voice messages (`libs/wb_opus`) | [MIT, parts BSD-3-Clause](libs/wb_opus/LICENSE) | The same, keep both notices |
| Desktop parts (`libs/wb_desktop`) | [MIT](libs/wb_desktop/LICENSE) | The same |
| Fake server for tests (`tools/fakeserver`) | [GPL-3.0](tools/fakeserver/LICENSE) | A test tool, no part of the app |

**Why not one licence for everything?**

- **The app is AGPL** because it should stay open: whoever shares a changed version, or runs one as a service, shares the
  code too.
- **The libraries are as open as their sources allow.** Blood is young and has few libraries, so we want everybody to be able
  to use ours, in any program.
- **The protocol library is MPL** because we port it from whatsmeow, which is MPL. We keep the licence its authors chose.
- **The fake server is GPL** because it uses libsignal-protocol-go, which is GPL.

A file ported from another project keeps that project's notice and licence.

---

WhatsApp is a trademark of its owner. We use the name only to say what this client connects to.
