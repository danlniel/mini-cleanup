# mini-cleanup

A macOS smart disk cleaner for your terminal. One command scans your disk and
shows everything cleanable — **explained**: what each item is, whether it is
worth cleaning, and what deleting it costs you. Anything big it does *not*
recognize is surfaced too, so nothing hides. Removal goes to the Trash by
default, so everything is restorable.

Built for developers: it knows about Xcode DerivedData and per-device debug
symbols, iOS simulators, Gradle, node_modules, Next.js and Jest output,
CocoaPods/SPM, cargo, the Go build and module caches, the GOPATH that asdf and
mise hide inside each toolchain, uv, Maven, pub, Docker VMs, Homebrew and more
— the gigabytes that generic cleaners can't explain.

Caches kept one directory per version — device symbols, dated archives, IDE
caches — are listed one row per version with its age, so the stale ones can go
while the one you still use stays.

## Install

Download the archive for your Mac (Apple Silicon or Intel) from
[Releases](../../releases), then:

```sh
tar -xzf mini-cleanup_*.tar.gz
xattr -d com.apple.quarantine ./mini-cleanup   # unsigned binary: clear Gatekeeper quarantine
./mini-cleanup
```

The `xattr` step is needed because the binary is not yet signed/notarized, so
macOS Gatekeeper quarantines it on download (dropped once notarization or a brew
tap lands). No runtime, no dependencies.

Or build from source: `go build ./cmd/mini-cleanup`.

## Usage

```sh
mini-cleanup                 # scan the whole disk
mini-cleanup --path ~/dev    # scan one folder
mini-cleanup --min-size 500M # surface unrecognized items over 500 MB
mini-cleanup --permanent     # delete instead of moving to Trash
```

Keys: `j/k` move · `space` select · `a` select all safe · `enter` details ·
`/` filter · `c` clean selected · `q` quit.

## Safety model (read this)

- **Trash by default.** Items are moved to the Trash, never copied; restore
  anything until you empty it. `--permanent` requires double confirmation.
- **Explained, never opaque.** Every finding shows what it is and the cost of
  deleting it. Three levels: ♻ Safe (regenerates automatically), ⚠ Review
  (deletable with a real cost), ○ Info (unrecognized — never suggested).
- **Hard denylist.** Documents, Desktop, Pictures, Movies, Music,
  /Applications and system paths can never be deleted from this tool, no
  matter what a rule says.
- **Re-verified.** Every path is re-checked against its rule immediately
  before removal. Nothing is removed without the confirmation screen.

## Adding a rule

Detection rules are plain data — see [CONTRIBUTING.md](CONTRIBUTING.md).

## Roadmap

Linux rules · folder-size explorer for unknowns · brew tap · demo GIF
