<p align="center">
  <img src="assets/icon.svg" width="120" alt="Whatsblood icon: a dripping red chat bubble with a blood drop inside">
</p>

<h1 align="center">Whatsblood</h1>

<p align="center">
  <strong>A small, fast desktop client for WhatsApp, written in <a href="https://github.com/anomalyco/blood">Blood</a>.</strong><br>
  For Linux, macOS and Windows. No browser inside. Red by default, obviously.<br>
  <strong>Target: 100% Blood. Built 100% by AI agents.</strong>
</p>

> [!IMPORTANT]
> **Unofficial.** Whatsblood is an independent hobby project. It is not made by, associated with or endorsed by WhatsApp
> or Meta.

> [!WARNING]
> **There is nothing to run yet.** The project is in its design phase. This page describes what we are building.

## Why

<img src="assets/mascot.svg" align="right" width="150" alt="The Whatsblood mascot: a dripping red chat bubble with googly eyes and vampire fangs">

The official desktop app is slow and uses a lot of memory. We want the same familiar way of working in one small native
program.

And honestly: we just wanted to play around with [Blood](https://github.com/anomalyco/blood). It is a young programming
language, and a chat client is a fun way to find out what it can do.

## The plan

Version 1 links to your phone by QR code and does the everyday things fast: direct and group chats, text, emoji, replies,
reactions, search, and sending all kinds of media: photos, videos, audio and documents. Recording voice notes, stickers
and status come later. Calls are out for now.

- **All Blood:** see [below](#how-much-of-it-is-blood) for what is and what is not.
- **Native:** it talks to WhatsApp directly, as a linked device. It does not wrap WhatsApp Web.
- **Light:** the goal is under 110 MB of memory with a chat open. We will publish what we measure.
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
| [whatsapp-rust](https://github.com/oxidezap/whatsapp-rust) | The end-to-end encryption | MIT, parts BSD-3-Clause |
| [libsignal-protocol-go](https://github.com/tulir/libsignal-protocol-go) | A second source to check our encryption against | GPL-3.0 |
| [Blood](https://github.com/anomalyco/blood) | The language, its window library and its database | MIT |

## Licence

Everything here is open source. The folder tells you which licence applies:

| Part | Licence | In short |
|---|---|---|
| The app (`pkg/` and everything not listed below) | [AGPL-3.0](LICENSE) | Use, change and share it. Every version you share stays open source |
| WhatsApp protocol library (`libs/wb_protocol`) | MPL-2.0 | Use it in any program. Share your changes to our files |
| Other libraries (`libs/`): encryption, QR code, desktop | MIT | Use it for anything, keep the notice |
| Fake server for tests (`tools/fakeserver`) | GPL-3.0 | A test tool, no part of the app |

The libraries are meant for any Blood program, not only for this app. A file ported from another project keeps that project's
notice and licence. The folders appear as the code arrives.

---

WhatsApp is a trademark of its owner. We use the name only to say what this client connects to.
