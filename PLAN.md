# Plan: `/maxout`, the candy and stardust needed to evolve and max out

Status: implemented, not committed (2026-12-25); the Shortcut side (CP prompt, `CP` header, call to `/maxout`) is still to do. Written 2026-12-25 after the cost data arrived; the open
questions were answered the same day, and a card mock was drafted and approved (the HTML file has since been
deleted; `data/maxout.html` is the real template).

## Goal

After `/upload`, the same Shortcut can call a second endpoint, `POST /maxout`. It tells the
player what it costs to evolve the Pokemon (if it can) and power it up to the highest level
that stays under each league's CP cap, and replies with an HTML page of cards, like `/upload`.

## Decisions so far

- **Request:** the same as `/upload`: the cropped IV-bars image as the body (the Shortcut still has
  it), plus `Pokemon`, `UUID` and `Version`, and a new `CP` header. The player types the CP into a
  Shortcut prompt. The server reads the IVs from the image itself, so nothing has to be parsed out of
  HTML. (Considered and rejected: sending the `/upload` reply back. It ties the endpoint to the page's
  layout, which has changed many times.)
- **Target level per league:** the highest level that stays under the league's CP cap, which is the
  `Lv` already shown on the `/upload` cards. Master League has no cap, so its target is level 51.
- **Regular Pokemon only.** No shadow, lucky or purified costs.
- **The Pokemon and leagues listed** are the same as on `/upload`: the Pokemon and its evolutions that
  are listed in a league.
- **Reply:** HTML cards per league, in the same style as `/upload`, with costs on each card.
  Errors are HTML cards too, with status 200.
- **Level 50 -> 51 is free** in stardust and candy, as it is for XL candy.
- **Forms with different costs** use the Normal cost, with a line naming the other form's cost.
- **Evolutions without a candy cost** (below) are an edge case: the card shows a line instead of costs.
- **No footnote about items, trades or buddy walks** that some evolutions need. The page does not mention them.
- **Source of truth for costs:** the two tables supplied by the owner (below), not numbers typed
  from memory.

## The cost data

Two files, both checked on 2026-12-25.

### `powerup_costs.json` (now `testdata/powerup_costs.json`): power-up costs per half-level

98 entries, one for each step from level 1 to 50 (1 -> 1.5 up to 49.5 -> 50). Each entry repeats its own
level, which is redundant, so the code uses the compact table of 31 bands below. The original file
goes into `testdata/powerup_costs.json` as the source of truth, and a test expands the bands and
compares every one of the 98 steps against it.

Checks against what we already had: the XL column matches the XL table verified on 2026-12-19
(10, 12, 15, 17, 20 per power-up from level 40; 296 in total), and the totals are 270,000 stardust and
304 candy for levels 1 to 40, and 250,000 stardust and 296 XL candy for levels 40 to 50.

Cost per power-up (half a level), from the level up to but not including the next:

| From | To | Stardust | Candy | XL candy |
|---|---|---|---|---|
| 1 | 3 | 200 | 1 | 0 |
| 3 | 5 | 400 | 1 | 0 |
| 5 | 7 | 600 | 1 | 0 |
| 7 | 9 | 800 | 1 | 0 |
| 9 | 11 | 1000 | 1 | 0 |
| 11 | 13 | 1300 | 2 | 0 |
| 13 | 15 | 1600 | 2 | 0 |
| 15 | 17 | 1900 | 2 | 0 |
| 17 | 19 | 2200 | 2 | 0 |
| 19 | 21 | 2500 | 2 | 0 |
| 21 | 23 | 3000 | 3 | 0 |
| 23 | 25 | 3500 | 3 | 0 |
| 25 | 26 | 4000 | 3 | 0 |
| 26 | 27 | 4000 | 4 | 0 |
| 27 | 29 | 4500 | 4 | 0 |
| 29 | 31 | 5000 | 4 | 0 |
| 31 | 33 | 6000 | 6 | 0 |
| 33 | 35 | 7000 | 8 | 0 |
| 35 | 37 | 8000 | 10 | 0 |
| 37 | 39 | 9000 | 12 | 0 |
| 39 | 40 | 10000 | 15 | 0 |
| 40 | 41 | 10000 | 0 | 10 |
| 41 | 42 | 11000 | 0 | 10 |
| 42 | 43 | 11000 | 0 | 12 |
| 43 | 44 | 12000 | 0 | 12 |
| 44 | 45 | 12000 | 0 | 15 |
| 45 | 46 | 13000 | 0 | 15 |
| 46 | 47 | 13000 | 0 | 17 |
| 47 | 48 | 14000 | 0 | 17 |
| 48 | 49 | 14000 | 0 | 20 |
| 49 | 50 | 15000 | 0 | 20 |
| 50 | 51 | 0 | 0 | 0 |

The last row is the Best Buddy boost: 50 -> 51 costs nothing (confirmed by the owner).

In code this replaces `xlBands` in `candy.go` with one table that has all three columns. `xlCandy` keeps
its behaviour (regular and shadow XL candy from level 40, shadow = ceil(1.2 x regular) per power-up)
and the existing `TestXLCandy` must pass unchanged.

### `pokemon_candy_to_evolve.json` (now `data/evolution_candy.json`): candy to evolve each species

566 entries, grouped by cost (12, 25, 50, 100, 200, 400). Each entry is the candy it takes to evolve
that species (Ivysaur 100 means Ivysaur -> Venusaur costs 100). It is keyed by species id and form.
It is embedded as it is and loaded into a map from id to form to cost.

Checks: no duplicates or conflicts; every id exists in `pokemon_species.csv`; no entry belongs to a
species that does not evolve.

Findings:

- **Missing costs.** Four evolutions that have stats in our `pokedex.json` have no cost in the file:
  Stantler -> Wyrdeer, Girafarig -> Farigiraf, Duraludon -> Archaludon and Gimmighoul -> Gholdengo.
  The first three cannot be evolved in the game yet; Gimmighoul can, but with Gimmighoul Coins and
  not candy. They go in a small table of evolutions without a candy cost, each with the line its card
  shows: "Can't be evolved yet." for the first three and "Evolves with Gimmighoul Coins, not candy."
  for Gholdengo. The card shows that line instead of costs. A test requires that every evolution that
  has stats either has a candy cost or is in that table, and never both, so that when Niantic adds a
  cost to the data the table entry has to go.
- **Forms with different costs.** Three species cost differently by form: Zigzagoon (Galarian 25,
  Normal 50), Sinistea (Antique 400, Phony 50) and Poltchageist (Artisan 400, Counterfeit 50). The
  screenshot does not show the form, so the card uses the Normal cost and adds a line naming the
  other form's cost.
- **Not in the data:** items, trades, buddy walks and times of day that some evolutions need. They are
  not shown and not mentioned.

## Calculation

1. **Current level.** Every half-level from 1 to 51 where `cpAt(species, IVs, level)` equals the typed CP.
   Level 51 is allowed, because a Best Buddy shows the boosted CP. No match means the CP does not fit
   the IVs (a typo or a misread). Several matches can occur at low levels: use the lowest, so a player
   never plans for less than the real cost, and add a line "Level could be 12 or 12.5". This is rare:
   measured over every species with stats and all 4096 IV combinations, neighbouring half-levels share
   a CP in only 1.6% of cases, nearly all at levels 1 to 3.5 where the CP floor of 10 and tiny numbers
   collide, plus a handful of very low-stat species such as Shedinja. It never happens between levels
   5 and 25. For Nidoran, where the name cannot tell the sexes apart, check both.
2. **Per listed Pokemon and league** (`Results` already gives the target level `T`), with `L` the current
   level:
   - **Over the cap:** `L > T`. The card shows a line instead of costs. For an evolution it says
     "Evolving takes it to CP 1623, over the Great League cap of 1500." When it is the Pokemon the
     player has, it says "Already CP 1623, over the Great League cap of 1500." CP only rises with level,
     so this is the same as the CP being over the cap. Master League has no cap, so it never applies.
   - **Already there:** `L == T`. No power-ups are needed; if the Pokemon still has to evolve, only the
     evolution candy is shown.
   - **Normal:** evolution candy along the path, then stardust, candy and XL candy for the power-ups
     from `L` to `T`, and the CP at `T`.
3. **Evolution path.** From the Pokemon the player has to each listed evolution, summing the cost of
   every Pokemon that has to evolve on the way (Charmander -> Charizard is 25 + 100). Branching
   evolutions such as Eevee are separate cards.
4. **Power-up costs do not depend on the species**, and powering up before or after evolving costs the
   same. Candy for evolving and for powering up is the same family candy, so a card shows both and
   their sum.

## Endpoint and shared code

- `POST /maxout`. Split the first half of `process` (rate limits, ID check, body read, image decode,
  IV reading) into a function that both endpoints use. Only what follows differs.
- New errors, shown as HTML cards: no `CP` header or a value that is not a number in range, and
  "That CP doesn't match these IVs for *Name*. Check the CP you typed." Each gets its own error kind.
- **Rate limit:** `/maxout` gets its own per-ID and per-IP buckets (`MAXOUT_PER_MINUTE`, default 30,
  and the existing IP limit), so using both endpoints each time does not halve the allowance.
- **Storage:** `endpoint` and `cp` columns on `uploads`, added with `ADD COLUMN IF NOT EXISTS` like the
  earlier migrations (default `'upload'`). The Grafana dashboards in pogocalc-deploy are
  checked and filtered so upload counts do not include `/maxout`.

## Reply page

A new template, `data/maxout.html`. The header, styling and footer are shared with `page.go`'s page
(split into shared template blocks), so both stay in step. Cards per league with dividers.

The mock (now deleted) was built from the real example in the project's own screenshot: a
Charmeleon with IVs 2/15/14, CP 1132, level 26. Its numbers are computed from the cost tables, and the
rank page's header, colours and dividers are reused. A card has the name, the goal (`CP` and `Lv` at the
target), a line with the level and CP change, then rows: evolve candy (for evolutions only), stardust,
candy, XL candy (purple, only from level 40) and the candy total (evolution plus power-up, which are the
same family candy). The other states replace the rows with one line: over the cap (yellow), already at
its best level, can't be evolved (grey). The part of the mock under "MOCK ONLY" shows those states and is
not part of a real reply; its numbers are made up.

## Tests

- Bands against `testdata/powerup_costs.json` for all 98 steps, and the totals (270,000 / 304 and
  250,000 / 296).
- `TestXLCandy` and the existing pages unchanged.
- Level from CP: unique, ambiguous, no match, level 51, Nidoran.
- The three card states, including over the cap for an evolution and for the Pokemon itself.
- Evolution path sums: Charmander -> Charizard 125, Caterpie -> Butterfree 62, Magikarp -> Gyarados 400,
  Eevee -> Vaporeon 25.
- Every evolution that has stats has a cost.
- The three species with form-dependent costs.
- HTML escaping, the endpoint end to end, and the `/maxout` rate limit.

## Docs and the Shortcut

README: the endpoint, the headers and the settings. Frontend: a FAQ entry, and the setup guide once the
Shortcut is ready. The Shortcut changes are the owner's: a prompt for the CP, and a second request that
sends the same cropped image with the `CP` header, after `/upload`.

## Order of work

1. Data: the power-up band table and the evolution cost loader, with their tests.
2. The calculation and card states, with tests.
3. The endpoint, errors, rate limit and storage.
4. The template, once the mock is in.
5. Docs and frontend.

## Open questions

1. Is the mock right, or what should change? In particular: the "Candy in total" row, the yellow over-cap
   line, and whether a card with only a line (for example Gholdengo, which can be powered up but not
   evolved with candy) should still show the power-up costs. The plan shows only the line.
