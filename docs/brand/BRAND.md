# boottop brand

Locked 10 Dec 2026. Change nothing here without the owner's say-so: the point of a brand is that it stays the same.

## The name

`boottop`, always lowercase, one word. In a sentence that starts with it, write "boottop" anyway.

Boot-topping is the band of paint on a ship's hull at the waterline. It sits wet one day and dry the next, so it fouls fastest and gets repainted more often than any other part of the hull. Certificates are the boot-top of a server: the part that has to be redone again and again, and that rots first when nobody does it.

## The idea

The load line painted on a hull says how deep a ship may sit. Ours says how long a certificate may live: 398 days until 15 March 2026, 200 days now, 100 days from 15 March 2027, 47 days from 15 March 2029 (CA/Browser Forum ballot SC-081v3). The card draws those four caps to one scale, beside the mark: a ring cut where the waterline crosses it, the way a hull stencil is cut.

## Logo files

| File | Use |
|---|---|
| `lockup.svg` | Default. Icon plus wordmark. Use it everywhere until people know the name. |
| `wordmark.svg` | Wordmark alone, when the icon already sits nearby (a nav bar next to a favicon). Uses `currentColor`. |
| `icon.svg`, `icon-16.svg` | App icon, favicon. The o of the wordmark as a stencil ring, cut at the waterline: top arc in the hull, bottom arc in red oxide. |
| `avatar.svg` | GitHub and social avatars. Circle-safe: nothing is cut by a round crop. |
| `icon-mono-black.svg`, `icon-mono-white.svg` | One-colour print, stamps, laser-etching, places that allow one colour. |
| `card.png` | Social preview (1280x640). |

Rules:

- The icon never appears alone in a place that introduces the product (site hero, README top, launch posts). Icon alone is only for favicons, avatars and app tiles.
- The wordmark is Big Shoulders Stencil (OFL) at weight 800, converted to outlines, with tracking set for the mark. Use the SVG; never retype it.
- Clear space: at least the height of one o of the wordmark on every side of the lockup.
- Minimum sizes: icon 16 px (use `icon-16.svg` below 32 px); wordmark 14 px tall; lockup 120 px wide.
- Never stretch, squash, outline, add shadows or glows, rotate, recolour outside the palette, or put the icon on a busy photo.

## Colour

| Role | Name | Hex |
|---|---|---|
| Ground | Hull black | `#14181b` |
| Surface | Plate | `#1e2428` |
| Icon top | Topsides | `#2b3338` |
| Brand | Red oxide | `#a43d2a` |
| Ink | Mark white | `#f2efe8` |
| Muted text | Steel | `#8d969c` |
| OK, verified | Deck green | `#5fbf93` |
| Action needed | Draught yellow | `#f0b323` |
| Breaks | Oxide light | `#e8694e` |

Red oxide is the brand colour and the lower field, never an error colour. Errors use Oxide light, always with a word (BREAKS), never colour alone. Dark ground by default; Mark white on Hull black is the light-on-dark pair, Hull black on Mark white the reverse.

## Type

- Wordmark only: Big Shoulders Stencil 800 (`BigShouldersStencil.ttf` here), the lettering painted on hulls.
- Display and text: Big Shoulders (OFL), 700 for headings, 500 for body.
- Real command output only: Martian Mono (OFL). Never for labels or decoration.
- Big Shoulders and its stencil cut count as one family; with Martian Mono that is two, no more.

## Voice

Plain, specific, a little dry. Real numbers with their source and date. No em or en dashes, no hype words, no emoji. Say what breaks, when, and what the tool does about it.

Tagline: "TLS certificate renewal for machines that can't do it themselves."

## Checks this brand passed (10 Dec 2026)

- Stress test (`stress.png`): one colour black and white, light and dark grounds, 16 px to billboard, greyscale, GitHub avatar crop.
- Review by a different model family (Gemini, 10 Dec): first draft scored 4/10 distinct, 3/10 professional; it called the drawn wordmark hobby-like, the two-ring icon an infinity sign, and the disc diagram random. All three were replaced: stencil wordmark, waterline-cut ring, disc removed.
- Blind reads by separate models: "what does this product do?" answered "TLS certificate renewal for sysadmins" each time.
- Name: not on any of the name lists Gemini, Sonnet or Haiku give for this product; free on npm, PyPI, crates.io and Homebrew and as .dev and .io domains; 6 unrelated GitHub repos use the word; no software product or US trademark found by web search. A formal trademark search is still to do before any paid launch.
