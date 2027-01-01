# pogocalc

Screenshot in, Great, Ultra and Master League ranks out. A Go rewrite of the Python app IV_Reader.

Needs Go.

    go run .          # listens on :5001, set PORT to change
    go test ./...

`POST /upload` takes the raw image (JPEG or PNG) as the request body, with two
required headers: `Pokemon`, the name the client read from the screenshot, and
`UUID`, an ID the Shortcut got once from `GET /uuid` and keeps. Without a `UUID`
the reply says the Shortcut is out of date. A `UUID` the server did not issue
(edited, invented or malformed) is refused and the reply tells the user to delete
their ID file and run the Shortcut again. The optional `Version` header (`v1`)
is stored to count versions; a missing or invalid one is ignored.
Bodies over 100 000 bytes are rejected, so crop the screenshot before sending it.
The reply is an HTML page, errors included, with status 200.
`GET /uuid` returns a new random UUID as plain text and saves it in the `users` table.
Each IP address may ask for `UUID_PER_HOUR` IDs an hour (default 30), after that the
reply is status 429. Issued IDs are remembered in memory, so the database is asked once
per ID. If the database cannot answer, the ID is accepted. Without a database any UUID
is accepted.
`GET /health` returns the status. Request log lines go to standard output.

A Shortcut that sends `Version: v2` gets JSON from `POST /upload` instead of the page:
`card`, the same page with a line about its two buttons, and `link`, the address of the
full page for that Pokémon. The link is `https` on the host the request came to, and is
there for errors too.

`GET /pokemon?name=Drapion&atk=0&def=12&sta=5` is the full page: the same ranks, with a
form to change the name and IVs and a link to Discord. Its cards open for two nicknames to copy (`ⒼSwam#2` and `Swampert#2`, at most 12
characters; none for Mega forms), the PvPoke link and,
once a CP is typed (`cp=1132`, the CP it has now), what it costs to get there, worked out as
for `/maxout`. A shadow pays 1.2 times as much to power up, a purified Pokémon 0.9 times to
power up and evolve, and is at least level 25. A Mega form costs what it takes to power up to
where the Mega fits the league; Mega Energy is not counted. For species with a shadow it also
has a switch for Shadow (`mode=shadow`), and with that on one for the purified ranks
(`purified=1`). `data/pvpoke_species.txt` lists which have one, as `_shadow` ids from
PvPoke's `gamemaster.json`. A species with several forms also gets a menu of them and
`All forms`; `form=Alola` ranks that form and what it evolves into. A change fetches the page for the
new address and takes over what differs, without a reload; the script for that is `data/lookup.js`,
the only one the security policy allows. It needs no `UUID`, is limited
per IP address (`UPLOADS_PER_MINUTE_IP`, counted on its own). Requests that name a Pokémon are saved in the table `page_views`, see
[Database](#database-and-dashboard).

`POST /maxout` takes the same request as `/upload` (the cropped IV bars as the
body, and the `Pokemon`, `UUID` and `Version` headers) plus a `CP` header, the CP
the player typed into the Shortcut. The IVs come from the image. The reply is an
HTML page with what it costs to evolve the Pokémon and power it up to the best
level for each league; see below. Errors are pages too, with status 200:
no `CP` header, a `CP` that is not a number from 10 to 9999, or a CP no level
gives for these IVs.

`POST /purified` is `/upload` for a Pokémon that is about to be purified: the same
request and reply, but every IV read from the image is raised by 2 (up to 15) before
ranking, and the rows show the raised IVs. It shares the limits of `/upload` and is
saved with `endpoint = 'purified'`; the IVs saved are the ones read from the image.

## Max out

`maxout.go` finds the level from the CP (the lowest one if several levels give it,
and the page says so), then walks the Pokémon and everything it evolves into.
For every league the goal is the highest level that stays under the cap, or 51
for Master League. The template is `data/maxout.html`, the page is built in `maxout_page.go`.

- Power-up costs (`powerup.go`) are in bands of levels. `testdata/powerup_costs.json`
  lists every step, and a test checks the bands against it. Level 50 to 51 is free.
- Evolve costs are in `data/evolution_candy.json`, summed along the path
  (Charmander to Charizard is 125 candy). A form with another cost is noted on the card.
- Evolutions that cannot be made with candy (Stantler, Girafarig, Duraludon, Gimmighoul)
  say so instead of showing costs; see `evolution.go`.
- A card says why instead of costs when the Pokémon is over the league's CP cap,
  now or after evolving.
- Only regular Pokémon are handled: shadow, lucky and purified ones cost differently.
- `/maxout` has its own limits (`MAXOUT_PER_MINUTE`, and the IP limit of `/upload`),
  so uploads do not use them up. Requests are saved with `endpoint = 'maxout'` and the `cp`;
  the dashboard's upload panels count everything but `maxout`, so `purified` is included.

## Reply rules

An HTML page (`page.go`, template in `data/page.html`) with a section per league.
Each row has the rank, percentage of rank 1, CP, level and the XL candy needed
from level 40, for a regular and a shadow Pokemon. Rank colors: green is rank 100
or better, yellow 1000 or better, red the rest.

- Lists every form of the Pokemon sent and everything they can evolve into, in every league they are
  listed in. `/maxout` leaves out the forms that cannot have the typed CP.
- `/upload` and `/purified` also rank the Mega and Primal forms, with the CP cap applied to the Mega
  CP, as in the Mega Edition leagues. They show no shadow XL candy, as a shadow cannot Mega Evolve.
- A species is listed in a league only if 15/15/15 at level 50 reaches that league's minimum CP:
  1400 (Great, cap 1500), 2400 (Ultra, cap 2500), 3000 (Master, no cap).
- Ranks go up to level 51. Master League ranks everything at level 51.
- Ranked like pvpivs.com: stat product rounded to a whole number, then attack stat, HP, CP and stamina IV, each higher first.
- XL candy (`powerup.go`): level 50 to 51 costs none. Shadow Pokemon pay 1.2 times, rounded up per power-up.

## Data

- `data/pokedex.json`: base stats, copied from the Python app.
- `data/pokemon_species.csv`: evolution links from PokeAPI.
- `data/forms.json`: regional and other forms, and which form evolves into which. Loaded
  (`forms.go`); replies list every form.
- `data/megas.json`: stats and PvPoke ids of Mega and Primal forms, from PvPoke's
  `src/data/gamemaster/pokemon.json`. Listed by `/upload` and `/purified` (`megas.go`).

`data/pvpoke_species.txt` lists the species ids PvPoke has pages for (the `speciesId` values in
its `src/data/gamemaster/pokemon.json`, without the `_shadow` and `_xl` ones). A species without a page
gets no PvPoke link. Update it when PvPoke adds species. The cards from `/upload` and
`/purified` have a `›` on each row, except the one for `Version: v2`, where the full page has the links.

`data/` also holds the page template. `cpm.go` has the CP multipliers at the precision pvpivs.com uses.

`testdata/pvpivs_reference.json` is the source of truth for ranks, levels and CPs. It comes from
running pvpivs.com's own `calculate.js` in a sandbox; see `testdata/gen_pvpivs.js` to regenerate it.
It covers 24 species in all three leagues, with a hash of every rank and a few readable IV spreads.

## Known limits

- A screenshot does not show the form, so replies list all of them. `/maxout`
  can only rule out a form whose stats give no level for the typed CP.
- Evolutions that only work during events are not listed.
- `/maxout` does not list Mega or Primal forms.
- Image reading has only been tested on generated screenshots.

## Docker Compose with Cloudflare Tunnel

1. In the Cloudflare dashboard, create a tunnel and copy its token.
2. Put the token in `.env` as `TUNNEL_TOKEN=...` (see `.env.example`).
3. In the tunnel's public hostname settings, set the service to
   `http://pogocalc:5002`. Do not use `localhost`; inside the tunnel container
   that means the tunnel itself.
4. Run `docker compose up -d --build`.

Logs: `docker compose logs -f`. The app is also on `127.0.0.1:5002`.

## Performance

IV tables are computed at startup, so ranking is a lookup. The cost of a
request is decoding the screenshot.

| Variable | Default | Meaning |
|---|---|---|
| `OCR_WORKERS` | CPU cores | Uploads processed at once |
| `OCR_QUEUE` | 10 x workers | Uploads allowed to wait |
| `UUID_PER_HOUR` | 30 | IDs one IP address may ask `GET /uuid` for per hour |
| `UPLOADS_PER_MINUTE` | 30 | Uploads one issued ID may send per minute |
| `UPLOADS_PER_MINUTE_IP` | 150 | Uploads one IP address may send per minute (looser, since mobile networks share addresses). `/maxout` and `/pokemon` each have a separate count with the same limit |
| `MAXOUT_PER_MINUTE` | 30 | Max-out requests one issued ID may send per minute |

When the queue is full, or a wait passes 10 seconds, the reply is
`Busy right now, try again in a moment.`

Past either upload limit the reply is `You’re sending screenshots too fast. Wait a
moment and try again.` The address is checked first, then the ID (only IDs this
server issued get that far), and only then is the image read. Refused uploads are
logged but not saved to the database, so a flood does not become a flood of
writes. Both limits count every request from that address or ID, refused ones too.

Images above 8 million pixels are refused before they are decoded (an iPhone Pro
Max screenshot is about 3.8 million). A decoded image takes about 5 bytes a pixel,
so one upload is at most about 40 MB. Docker Compose limits the app to 512 MB with
`OCR_WORKERS=4` and `GOMEMLIMIT=400MiB`; the chart uses `app.goMemLimit` in
pogocalc-deploy. With 45 large uploads at once the container peaked at about
265 MB.

## Database and dashboard

Each upload is saved to Postgres and shown in Grafana. Besides `TUNNEL_TOKEN`,
`.env` needs the three passwords listed in `.env.example`.

Open Grafana on port 3000 and log in as `admin`. It only listens on the server
itself; from another computer run `ssh -L 3000:localhost:3000 you@server` and
open http://localhost:3000.

Compose reads the dashboards from a checkout of
[pogocalc-deploy](https://github.com/vidarnilsson/pogocalc-deploy) next to this
one. Clone it first, or Grafana starts without them.

- The UUID is kept, since it is what counts users over time. It is not written to
  the log lines.
- IP addresses are removed after `IP_RETENTION_DAYS` (default 30). The rest of
  each row is kept.
- Screenshots are not saved.
- `page_views` has a row for each `GET /pokemon` with a name, without UUID or IP address. `change` is
  the field that was changed (`name`, `iv`, `cp`, `form`, `shadow` or `purified`, sent by the page's
  script in the header `Changed`), or NULL when the page was opened. A reload counts as opened.
- The database passwords are applied when the volumes are first created.
  Changing `.env` later does not change them.

## Image

GitHub Actions tests every push and pull request. Pushes to `main` publish
`ghcr.io/vidarnilsson/pogocalc` tagged `sha-<commit>` and `latest`. The workflow
then commits the `sha-` tag to `chart/values.yaml` in
[pogocalc-deploy](https://github.com/vidarnilsson/pogocalc-deploy), so Argo CD
deploys it. It needs the secret `DEPLOY_REPO_KEY`, a deploy key with write access
to that repo. To roll back, revert that commit there.

A tag such as `v0.1.0` is an optional release marker. It publishes `0.1.0` but
deploys nothing.

## Kubernetes

The Helm chart is in
[pogocalc-deploy](https://github.com/vidarnilsson/pogocalc-deploy), which Argo CD
deploys. Its README covers the hostnames and secrets.
