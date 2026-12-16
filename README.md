# pogocalc

Screenshot in, Great League ranks out. A Go rewrite of the Python app IV_Reader.

Needs Go and `tesseract` with English data.

    go run .          # listens on :5001, set PORT to change
    go test ./...

`POST /upload` takes the raw image (JPEG or PNG) as the request body.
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
request is reading the screenshot with Tesseract.

| Variable | Default | Meaning |
|---|---|---|
| `OCR_WORKERS` | CPU cores | Uploads processed at once |
| `OCR_QUEUE` | 10 x workers | Uploads allowed to wait |

When the queue is full, or a wait passes 10 seconds, the reply is
`Busy right now, try again in a moment.`
