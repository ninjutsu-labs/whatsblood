# Notes on Blood

What we met in Blood 0.0.30 while building the window and the database, and our way round. Nothing of this was reported
anywhere yet. "Seen" says how we know.

## Faults

**1. Mixed lines with right-to-left text come out in the wrong order on Linux.**
The whole line is laid out in the direction of its first letter. A Hebrew line with "cake 23:30" in it shows "ekac 03:32".
Smallest example: `v.text("t", "שלום cake 23:30", style)`. Seen in a picture.
Our way: `pkg/wb_app/bidi.blood` puts the letters into the order of the screen before drawing.

**2. Arabic is not joined when the line begins with another script.**
The line is shaped with the script of its first letter, so Arabic letters after Hebrew or Latin stand alone.
Seen in the header of the "Cousins" chat. No way round yet.

**3. A full-text search with very many hits fails.**
`SELECT … WHERE words MATCH '"b"*' ORDER BY rowid DESC LIMIT 50` on 2 million messages ends with "query exceeds resource
limit" (128 MiB for one query), although only 50 rows are wanted. With 100,000 messages it takes 45 ms.
Our way: the month in front of each word (`pkg/wb_store/words.blood`).

**4. "The newest rows of one group" reads the whole group.**
With an index on `(chat, n)`, `WHERE chat = ? AND n < ? ORDER BY n DESC LIMIT 61` takes 7 to 17 ms in a chat of 300,000 messages
and 0.4 ms in a small one. `SELECT max(n) … WHERE chat = ?` takes 164 ms.
Our way: ask for one day first, then 16, 256, and then all (`SPANS` in `pkg/wb_store/store.blood`).

## Missing

- **Dropping files** on the window does nothing on Linux; the window library refuses them.
- **File picker, notifications, pasting files or pictures:** not there on Linux. `libs/wb_desktop` does it over D-Bus and with
  `wl-paste` or `xclip`.
- **Embedding a file** into the program: not possible, so the logo is a copy in the code, and a test compares the two.
- **`EXPLAIN`** in bsqlite: not there. Our test that no question reads everything counts the bytes read instead.
- **`PRAGMA quick_check`** in bsqlite: not there, only the full `integrity_check`.
- **The rule for brackets** in lines of both directions (Unicode UAX 9, N0) is missing in Blood's own order of letters. Ours leaves it out too.

## Good to know

- When a C file does not compile, Blood hides the message of the C compiler. Run the compiler by hand to read it.
- Tests of a package with C libraries are never taken from the cache.
- Blood proves that a thread touches nothing unsafe. Reading the environment counts as unsafe, so do it on the main thread.
- A database must be closed on every path, also after an error. The compiler insists, which found two places here.
- `bsqlite.Database.open_rw` reads the whole file; `open_rw_trusted` does not. Only for our own file, with a check beside it.
