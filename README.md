# pogocalc

Screenshot in, Great League ranks out. A Go rewrite of the Python app IV_Reader.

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
`GET /uuid` returns a new random UUID as plain text and saves it in the `users` table.
Each IP address may ask for `UUID_PER_HOUR` IDs an hour (default 30), after that the
reply is status 429. Issued IDs are remembered in memory, so the database is asked once
per ID. If the database cannot answer, the ID is accepted. Without a database any UUID
is accepted.
`GET /health` returns the status. Request log lines go to standard output.

## Reply rules

Plain text: one summary line per Pokemon, then rank, percentage of rank 1,
CP and level for each. If that would exceed 18 lines, only the best ranked get details.
🟢 is rank 100 or better, 🟡 500 or better, 🔴 the rest.

- Lists the Pokemon sent and everything it can evolve into.
- Hides species that cannot reach 1400 CP at level 50 even with 15/15/15.
- Ranks are for Great League (1500 CP), up to level 51.
- Equal stat products are ranked by CP, higher first.

## Data

- `data/pokedex.json`: base stats, copied from the Python app.
- `data/pokemon_species.csv`: evolution links from PokeAPI.

`testdata/golden_ranks.json` holds the Python results, with ties ordered by CP; see
`testdata/gen_golden.py` to regenerate it after changing stats.

## Known limits

- A screenshot does not show the regional form. The plain form is used, and
  species such as Perrserker (Galarian Meowth only) are listed for any Meowth.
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

When the queue is full, or a wait passes 10 seconds, the reply is
`Busy right now, try again in a moment.`

## Database and dashboard

Each upload is saved to Postgres and shown in Grafana. Besides `TUNNEL_TOKEN`,
`.env` needs the three passwords listed in `.env.example`.

Open Grafana on port 3000 and log in as `admin`. It only listens on the server
itself; from another computer run `ssh -L 3000:localhost:3000 you@server` and
open http://localhost:3000.

- The UUID is kept, since it is what counts users over time. It is not written to
  the log lines.
- IP addresses are removed after `IP_RETENTION_DAYS` (default 30). The rest of
  each row is kept.
- Screenshots are not saved.
- The database passwords are applied when the volumes are first created.
  Changing `.env` later does not change them.

To import the Python app's log (IP addresses are left out; safe to repeat):

    docker compose run --rm -v /path/to/upload_log.txt:/tmp/old.log:ro \
        pogocalc pogocalc import /tmp/old.log

## Image

GitHub Actions tests every push and pull request. Pushes to `main` publish
`ghcr.io/vidarnilsson/pogocalc` tagged `sha-<commit>` and `latest`. A tag such
as `v0.1.0` also publishes `0.1.0`. The workflow then commits that
version to `chart/values.yaml`, so Argo CD deploys it. Run `git pull` afterwards.
Tags with a suffix, such as `v1.0.0-rc1`, are not deployed.

## Kubernetes

`chart/` is deployed by Argo CD into the namespace `pogocalc`. It needs the
CloudNativePG and Sealed Secrets operators, and Traefik.

1. Run `scripts/seal-secrets.sh <sealed-secrets-cert.pem>` and commit the two
   files it writes. They only work in this cluster and namespace. It asks for the
   Grafana admin password and generates the database one. Running it again
   changes both, so then restart Grafana:
   `kubectl -n pogocalc rollout restart deployment/grafana`.
2. Point an Argo CD application at `chart/`.

Grafana is public at the `grafana.host` value and requires a login.
There are no database backups yet.
