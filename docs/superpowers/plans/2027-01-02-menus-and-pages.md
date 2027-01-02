# Menus, lists and pages: the plan of part 1

Goal: everything one can do with a chat is where people look for it. Two deliveries: A the menus, filters, lists, block and export; B the pages about a
person and a group, the page for a new chat, and joining by link. Each: tests first, real clicks for every button, pictures in three looks, gate, one review.

## What holds everywhere

- The demo and the real client answer the same orders. Nothing changes in the window before the answer is there, and a no gets a short sentence.
- `Can` says what the client is able to do: `block`, `lists`, `pin`, `mute`, `archive`, `clear`, `vanish`, `groups`, `join`. All are false until the client says yes
  after its start. What it cannot do is not offered; what is set is still shown. The demo can do everything.
- Names and texts of others: one line, limited, signs that turn the direction taken out, as everywhere.
- No slow frame: 5,000 contacts, 1,000 members, 75 common groups, 2,000,000 messages in an export. Long lists draw only what is seen.
- Not offered: locked chats, reporting somebody.

## New orders and answers (wb_model)

| Order | Answer |
|---|---|
| `Block { serial, person, on }` | `Blocked { people }`, always the whole list, also after each start; then `Done` |
| `NewList { serial, name, chats }`, `RenameList`, `DropList`, `PutInList { serial, list, chat, on }` | `Lists { lists }`, always all of them; then `Done` |
| `AskExport { serial, chat, after }` | `ExportPage { serial, messages, next }`, the oldest first, 500 at once |
| `AskCommon { serial, person }` | `Common { serial, chats }`, and never before the list is opened |
| `AskInvite { serial, code }` | `Invite { serial, name, about, people, member, asks, why }`, `asks` when an admin has to agree; asks the server, so only after a click |
| `JoinInvite { serial, code }` | `Opened`, or `Refused` with `Why.Waiting` when an admin has to agree first |
| `AskShelf` with the new shelves `Stars` and `Changes` | `ShelfPage` as now |

- The favourites are a list too, with a fixed id. The chats in a list stand as in the chat list. Of the lists from the phone all are shown; only our own are limited.
- `Body.Notice` says what it is about: `Members`, `Security` or `Other`. "Member changes" needs it, and later the folding of many notices in a row.
- `Info` gets `made_by`, `made_at` and how many groups we share. `Member` gets `phone`. All empty when not known.
- The store: step 13 adds the lists and the blocked people, step 14, with delivery B, what a notice is about. Shelves 5 (stars of a chat) and 6 (changes) fill themselves.

## Delivery A: the menus

1. **Model and store.** The orders and answers above, step 13, and the demo that answers them. Tests: a list survives a new start; a chat that is gone leaves all lists;
   two chats that become one stay in a list once; an old file goes to step 13 and keeps everything.
2. **Filters.** All, Unread, Favourites, Groups, an arrow. The number is the count of chats with something unread, muted ones too, archived ones not, none at 0. What does
   not fit is only in the menu behind the arrow, with own lists, "New list" and "Edit lists". The chat icon on the left has the number of all. Counted once per change, not
   per frame.
3. **Lists.** Make, rename, choose chats, delete after a question. At most 20 lists, names up to 50 signs. A list that is deleted while it is chosen leads to All.
4. **The menu of a chat**, three dots and right click, in the order of the wish, with lines between the groups, and by keyboard. In a group "Add member" first, "Group info",
   and "Leave group" instead of "Block". Higher than the window: it scrolls.
5. **Block.** A question says what it means. In the chat "You blocked NAME" with "Unblock" stands where one writes, and nothing can be sent, not by keyboard, dropped file,
   forwarding or a draft either. The list of blocked people is under Privacy.
6. **Close chat**, also by Escape when nothing else is open. What was written stays as a draft.
7. **Main menu** beside the plus: New group, Starred messages, Settings, Unlink this computer (only with an account, asks first). Keyboard and About move there and into the
   settings, and leave the bar.
8. **Export.** A question says that the file is not protected, and that messages that vanish and those to view once are left out. Then a folder, with or without files.
   One line for each message: date, name, text; further lines are indented, so nobody can forge a line of somebody else. A file that is not here is only named, nothing is
   loaded. Written in pieces with progress and "Stop"; a stopped or failed export leaves no half file under the final name, and never overwrites.

## Delivery B: the pages

1. **About a person:** large picture, name, number (a click copies it), Message and Search, about, media with the three newest and an arrow, starred, mute as a switch,
   disappearing messages with its value, groups in common (three, then "View all"), block and delete in red.
2. **About a group:** the same frame; name and description with a pencil, who made it and when, members with search, "Add member", "Member changes", clear and leave in red.
3. The tabs go. Media, files, links, starred, changes and all members are pages inside the page, with an arrow back; Escape goes one back.
4. It opens from the head of the chat, the menu, a member, and the name above a message.
5. **New chat** in the place of the list, with an arrow back: one field, "New group", "Join by link", contacts from A to Z, names that begin with a sign or digit last, the
   number beside two people of the same name. The search above the chats offers people without a chat too.
6. **Join by link:** a question with name and number of members first. A link of that kind in a message asks the same, and never opens the browser by itself.
7. The picture of the writer beside the first message of a row in groups; a mark for the kind of a file, and a button to save.

## Most likely to go wrong, each with its own test

- A chat is blocked, deleted or joined with another while its menu, question or export is open.
- A name with line breaks or signs that turn the direction, in the menu, a list, and above all in the exported file.
- The export while messages arrive, are deleted, or the disk is full.
- A narrow window: the filters and the menu still fit, and everything can be reached by keyboard.
- The client that only reads: nothing that changes something is offered, and an order sent all the same is refused in its layer too.
