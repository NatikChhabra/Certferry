# boottop brand

Locked 10 Dec 2026 by the owner. Change nothing here without the owner's say-so: a brand only builds value if it stays the same.

## The name

`boottop`, always lowercase, one word, even at the start of a sentence.

Boot-topping is the band of paint at a ship's waterline. It is wet one day and dry the next, so it fouls first and gets repainted more often than any other part of the hull. Certificates are the boot-top of a server: the part that has to be redone again and again, and that rots first when nobody does it.

## The mark

- **Wordmark.** Custom lettering, not a font. Every letter is drawn as a hull section: flat tops, a square corner where a stem meets a bowl, rounded bilge corners at the bottom, a slightly raked head on each t. The whole word is dipped at the waterline: mark white above, red oxide below, with no gap between the two.
- **Icon.** A padlock whose body is the same hull section, dipped at the same waterline. The squared shackle matches the letters, and it also reads as a hull with a bridge on top. Security at a glance, ship on a second look. In the lockup the icon's band sits exactly on the word's waterline (one line across the whole mark); the standalone icon keeps its own band height.
- Source: `gen7.py`, `gen6.py`, `final.py` (Python plus shapely). Edit the code and regenerate; never hand-edit the SVG paths.

## Files

| File | Use |
|---|---|
| `lockup.svg`, `lockup-light.svg` | Default. Icon plus wordmark, for dark and light grounds. Use it anywhere the product is introduced. |
| `lockup-mono.svg` | One colour (`currentColor`): print, stamps, etching. |
| `wordmark.svg`, `wordmark-light.svg`, `wordmark-mono.svg` | Wordmark alone, only where the icon already sits nearby. |
| `icon.svg`, `icon-light.svg`, `icon-mono.svg` | Favicon, small UI. |
| `icon-tile.svg` | App icon master (512, full bleed, the OS applies the corner mask). |
| `avatar.svg` | GitHub and social avatars, safe for a round crop. |
| `card.png` | Social preview, 1280x640. |
| `stress.png` | The checks below. |

## Rules

- Until people know the name, the icon never introduces the product alone. Use the icon by itself only for favicons, avatars and app tiles.
- Clear space: at least one x-height of the wordmark on every side of the lockup.
- Minimum sizes: icon 16 px, wordmark 16 px tall, lockup 120 px wide.
- Never stretch, outline, shadow, glow, rotate or recolour the mark outside this palette, and never move the waterline.

## Colour

| Role | Name | Hex |
|---|---|---|
| Ground | Hull black | `#14181b` |
| Surface | Plate | `#1e2428` |
| Raised surface | Topsides | `#2b3338` |
| Brand, lower field | Red oxide | `#a43d2a` |
| Lower field on dark grounds | Red oxide, lit | `#b8442f` |
| Ink | Mark white | `#f2efe8` |
| Muted text | Steel | `#8d969c` |
| OK, verified | Deck green | `#5fbf93` |
| Action needed | Draught yellow | `#f0b323` |
| Breaks | Oxide light | `#e8694e` |

Red oxide is the brand colour, never an error colour. On dark grounds the mark's lower field uses Red oxide, lit (3.3:1 on Hull black; plain Red oxide is 2.8:1 and the bottoms of the letters fade at nav size). Errors use Oxide light and always come with a word (BREAKS), never colour alone. Grounds are dark by default. The two text pairs are Mark white on Hull black and Hull black on Mark white.

## Type

- Display and text: Big Shoulders (OFL), 700 for headings and 500 for body (`bigshoulders.ttf`).
- Real command output only: Martian Mono (OFL, `martian.ttf`). Never use it for labels or decoration.
- The wordmark is lettering, so it never counts as a third family.

## Voice

Plain, specific, a little dry. Real numbers with their source and date. No em or en dashes, no hype words, no emoji. Say what breaks, when, and what the tool does about it.

Tagline: "TLS certificate renewal for machines that can't do it themselves."

## Checks (10 Dec 2026)

- Blind review by Gemini 4 and Opus 5.5 (Antigravity) of the first draft. Both named two technical issues, and both are fixed: the lower field faded on dark grounds (now Red oxide, lit), and the shackle read as a kettlebell handle (its legs are now thinner than the body edge).

- Side by side with the header logos of Linear, Raycast, Warp, Tailscale, Teamble, iBanFirst, CertKit and Certify the Web, at nav size.
- Stress sheet: 16 px to large, light and dark, one colour, greyscale, round avatar crop, app tile.
- Name: free on npm, PyPI, crates.io, Homebrew, .dev and .io. 6 unrelated GitHub repos use the word. No software product was found by web search.
- Trademarks (10 Dec 2026): USPTO search for "boottop" found 0 live and 0 dead marks. TMview (EUIPO, WIPO and national offices) found 2 marks, both dead and both for clothing: BOOTTOPPER (Canada, expired 1988) and ISABOOTTOPPER (US, ended). Nothing in classes 9 or 42. The closest live US mark is BOOTOP PIN (class 7, hardware). This is a search, not legal clearance.
