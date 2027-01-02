# Rules for agents in this repository

Whatsblood is an unofficial desktop client for WhatsApp, written in Blood. The design, with its goals and limits:
`docs/superpowers/specs/2027-01-01-whatsblood-design.md`.

**This repository is public.** Everything pushed can be read by anybody, work branches and hidden refs too.

- **No private data** in files, test data, commit messages or branch names: no names of companies or people, no mail addresses,
  no phone numbers, no paths of your computer. Everybody in test data is made up.
- **Reviews are not committed.** `docs/reviews/` is ignored, because reviews name open weaknesses and local settings. This
  replaces any general rule to commit them. Keep them on your computer. Write what stays open and is harmless into the docs in
  your own words, and report open security problems to the coordinator, not in a file here.
- **All Blood.** What we ship is written in Blood, with no C file of our own. Test tools may use another language.
- **The folder decides the licence.** `pkg/` is the app (AGPL-3.0). `libs/` holds libraries that never depend on `pkg/` and never
  contain code from Whats4Linux, libsignal-protocol-go or whatsapp-rust's `wacore/libsignal`. A ported file names its source,
  commit and licence at the top.
- **Speed is a feature.** A change that makes a number in the design clearly worse is not merged without a reason.
- **Never use a real WhatsApp account** in tests. The real server is contacted by hand only, and only as far as the QR code.

## Push and gate

Push: direct. Only the coordinator moves `main`. Work branches go to hidden refs.

Before anything reaches `main`, all of this passes on the exact state that is merged:

```sh
blood check
blood lint
blood run wb_page.main -- . --check
blood test --all-reaching
(cd tools/fakeserver && go vet ./... && go test -race ./...)
```

A change in `pkg/wb_web`, `pkg/wb_page`, `tools/web` or `docs/index.html` also needs `make web`: it builds the page with the demo and tries it in a real Chrome.

A change of documents, pictures or the web page alone (`README.md`, `docs/`, `assets/`, this file) needs a look at the result
instead. Exceptions: `assets/icon.svg`, which a test compares with the app, and the numbers in `README.md` and `docs/features.md`, which
`blood run wb_page.main -- . --check` counts. To write them again: `make numbers`.
