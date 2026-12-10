# Terminal style

## Overview

This package is the one place where orca-bots' appearance on a terminal is decided. It follows gadfly's style package, which follows loupe's style package: the same palette, the same roles and the same rule for when color is on. The code is in [style.go](./style.go).

## Interface

- `New(terminal, lookup)` builds a `Style` for one output. `terminal` says whether the output is a terminal, and `lookup` reads an environment variable. [style.go:New]
- `Plain()` is the style with no color. `ForProfile(profile, dark)` builds a style for what a terminal can show and for its background, which a test uses to get color without a terminal. [style.go:Plain] [style.go:ForProfile]
- **Roles.** `Bold`, `Dim`, `Accent`, `Good`, `Warn`, `Bad`, `Brand` and `Match`. A caller names a role and never a color. `Brand` is for the program's name, and `Match` for the part of a line that a search found. [style.go:Style]
- `Paint(role, text)` renders text in a role. `Box(text, width)` draws a rounded border around one line. `Strip(text)` removes every escape sequence. [style.go:Paint] [style.go:Box] [style.go:Strip]

## Invariants

- **When color is on.** Only when the output is a terminal, `NO_COLOR` is empty or not set, and the terminal's variables (`TERM`, `COLORTERM` and the others that colorprofile reads) say that it has color. A `TERM` of `dumb`, and no `TERM` at all, give none. Any value of `NO_COLOR` that is not empty turns color off, and wins over `CLICOLOR_FORCE`. [style.go:New]
- **With color off, no escape sequence is written at all.** Every role renders its text as it is, `Paint` returns the text, and `Box` returns the text with no border. [style.go:ForProfile] [style.go:Paint] [style.go:Box]
- **The palette is Catppuccin,** with loupe's values: Mocha on a dark background and Latte on a light one. Each color carries the two colors that stand in for it on a terminal with 256 or 16 of them, so a lower terminal still gets color. A change to loupe's palette needs the same change here. [style.go:catppuccin] [style.go:swatch]
- **The background is dark unless `COLORFGBG` says otherwise.** Its last number below 7, or 8, is dark. [style.go:New]
- `Dim` is a color and not the faint attribute, which some terminals draw unevenly. [style.go:ForProfile]
- `Box` is always three lines of the given width. Text that is longer than the room inside is cut. [style.go:Box]

## Side Effects

- None. The package reads the environment only through the function that it is given, and writes nothing.

## Verification

- Run: `mise run check` from the repository root, or `go test ./internal/style/`.
