# Plan: three leagues, XL candy, HTML replies

Status: phases 1 to 4 are implemented, and the ranking now matches pvpivs.com
(CP multipliers and tie-break order, see Phase 5). Phase 5 has the pvpivs reference test; reply and
XL candy tests are done too. Python golden files are removed.

## Goals

1. Rank IVs for **Great (1500)**, **Ultra (2500)** and **Master (no cap)** League.
2. Show **XL candy from level 40** to the level each league reaches, for **both regular and shadow**, always, since we do not know which one the user has.
3. Return every reply, errors included, as **HTML**, so the 18-line notification limit no longer applies.
4. Move the tests' source of truth from the old Python app to **pvpivs.com**.

## Decisions

- Show the same stats for every league: rank, percent, CP, level, and XL candy (regular and shadow).
- "Full evolutions": the searched Pokemon and everything it evolves into that passes the league cutoff. Species that fail the cutoff are left out (Eevee itself is not listed in Great League, its eight evolutions are).
- Cutoffs are a per-league display filter, using 15/15/15 at level 50:

  | League | Cap | Cutoff (min CP of 15/15/15 at level 50) | Top level for ranks |
  |---|---|---|---|
  | Great | 1500 | 1400 | 51 |
  | Ultra | 2500 | 2400 | 51 |
  | Master | none | 3000 | 51 |

  The cutoff check uses level 50 for all three leagues, which is what the code does today (`usefulCPLevel`), so Great League output does not change. Ranks and levels still go up to 51. `usefulCPLevel` stays one shared constant, not a `league` field.
- XL candy counts from level 40, never from the current level.
- Going from level 50 to 51 costs no XL candy, so the cost at 51 equals the cost at 50 (296 regular, 360 shadow).
- Shadow ranks equal regular ranks (the x1.2 attack and /1.2 defense cancel in the stat product), so shadows need no extra tables. Only the candy differs.
- The HTML reply and its logic live in their own Go file (see Phase 4).
- Error replies are HTML as well, so the Shortcut only ever receives one format. The Shortcut can display HTML.

## XL candy costs

Cost per power-up (half a level), as supplied. Each row covers 4 power-ups.

| Levels | Regular per power-up | Regular subtotal | Shadow per power-up | Shadow subtotal |
|---|---|---|---|---|
| 40 to 42 | 10 | 40 | 12 | 48 |
| 42 to 44 | 12 | 48 | 15 | 60 |
| 44 to 46 | 15 | 60 | 18 | 72 |
| 46 to 48 | 17 | 68 | 21 | 84 |
| 48 to 50 | 20 | 80 | 24 | 96 |
| 50 to 51 | 0 | 0 | 0 | 0 |
| **40 to 51** | | **296** | | **360** |

- The shadow cost matches ceil(1.2 x regular) at every row (14.4 becomes 15, 20.4 becomes 21). The rounding happens **per power-up**, so store two per-power-up arrays and sum them. Do not multiply a regular total by 1.2.
- The 40 to 50 numbers are verified. Note in a code comment that they were verified by hand, with the date.
- Level 51 has other requirements in the game besides candy. Decide whether the page mentions them.

## To check first

| Item | How to settle it |
|---|---|
| How many species pass 2400 and 3000 at level 50 | Quick script, so the lists are the size you expect |
| pvpivs reference values at level 51, per league | Copy a few for the tests |

## Phase 1: league as a parameter (no behavior change)

- Add a small `league` struct in `calc.go`: name, CP cap, minimum useful CP, top level for ranks (51).
- Replace `greatLeagueCap` and `minUsefulCP` with fields of `league`. Keep `usefulCPLevel` (50) as a shared constant for the cutoff check.
- `newIVTable(base, league)` and `buildTables` take a league. `species.table` becomes one table per league.
- `Results` returns data per league and keeps the evolution walk.
- Great League must behave exactly as before. `TestRanksMatchPython` and `TestTablesMatchRanking` still pass at this point.
- The "Nothing here reaches 1400 CP" message becomes per league.

## Phase 2: Ultra and Master

- Add both leagues. Master uses a cap far above any CP (for example `math.MaxInt`), which `rankTable` already handles.
- Sanity checks for Master: 15/15/15 is rank 1, and every IV combination has level 51.
- Cutoffs use level 50 here too, with 2400 and 3000.
- Startup builds up to three tables per species that passes a cutoff, about 12 KB each. Measure startup time before and after.
- A species can pass one cutoff and not another. The page shows only the leagues it passes, and a Pokemon that passes none shows a clear message.

## Phase 3: XL candy

- Two per-power-up cost arrays (regular and shadow) for levels 40 to 51 (the 50 to 51 step is 0), plus cumulative sums indexed by level. Computed at lookup from the level already stored per IV, so there is no per-IV storage.
- Zero for any IV at level 40 or below.
- In Master League all IVs share level 51, so candy is one constant per species and league.
- Unit tests check the arrays against the table above: 296 and 360 for 40 to 51, each row subtotal, and that 51 costs the same as 50.

## Phase 4: HTML reply in its own file

Keep the page out of `reply.go` and `main.go`. Suggested split:

- **`page.go`** (new): a view model plus the builder. It turns `[]Result` (and errors) into plain, ready-to-print values: league sections, rows, rank colors, formatted percent, level, CP, regular and shadow XL candy. All decisions live here (which leagues to show, how to format "not reachable", rank emoji or color thresholds), so they can be unit tested without parsing HTML.
- **Template**: kept dumb, only loops and prints. Use `html/template` so names are escaped. The `Dockerfile` only copies `*.go` and `data/`, so either put the template in `data/` and `go:embed` it, or keep it as a string constant in `page.go`, or add a `COPY` line. Pick one before writing it.
- **`reply.go`** shrinks to the pieces still needed (rank colors, `logSummary`), or is merged into `page.go`.
- `upload` in `main.go` sets `Content-Type: text/html; charset=utf-8` and writes the page.
- `failureReply` returns an HTML page for every error (unknown species, no name, no bars, busy, server error, no stats). Status stays 200 so the Shortcut shows it. Escape any text that comes from the request, such as the OCR'd name.
- Remove `maxReplyLines`, `detailLines` and `detailed()`.
- `logSummary` and the request log stay one line each and gain the league ranks.
- Stored results: `StoredResult{Name, Rank}` has one rank. Add a rank per league. The column is `jsonb`, so no migration is needed, but check the queries in `chart/files/dashboards/pogocalc.json` before changing the shape, and decide how old rows are read.

## Phase 5: tests

Replace the Python-based checks with pvpivs as the source of truth.

- **Reference cases:** table-driven, per league, a handful of species with known IVs and the rank, percent, level and CP pvpivs reports. Include ties (like the drapion cases), a low-level case and a species at a cutoff edge. Add XL candy values, regular and shadow.
- **Table vs ranking:** extend `TestTablesMatchRanking` to all leagues.
- **Master checks:** 15/15/15 is rank 1, one level (51) for all IVs.
- **Cutoff tests:** a species just under and just over each cutoff at level 50 (1400, 2400, 3000), and the lists for 2400 and 3000 match the script's counts.
- **Page tests:** test the view model in `page.go` directly. Add a few checks on the rendered HTML: escaping of a hostile name, every error type returns HTML, Eevee in Great League lists its eight evolutions and not Eevee.
- **Rewrite** `TestLongReplyFitsNotification` (asserts the line limit) and `TestReplyText` for the new output. Keep the Eevee count check.
- **Golden hashes:** keep only as a regression guard. After the pvpivs cases pass, regenerate them from the Go code and drop `gen_golden.py` and its dependency on the `IV_Reader` folder.

## Docs and housekeeping

- README: "Ranks are for Great League (1500 CP), up to level 51" and the header comment in `main.go` need updating.
- Frontend: check whether it describes the backend as Great League only.
