package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// parseOldLine reads one line of the Python app's upload_log.txt. IP addresses
// are deliberately not imported.
func (d *Dex) parseOldLine(line string) (Upload, bool) {
	parts := strings.Split(line, " | ")
	at, err := time.ParseInLocation("[2006-01-02 15:04:05]", parts[0], time.UTC)
	if err != nil {
		return Upload{}, false
	}
	fields := map[string]string{}
	for _, part := range parts[1:] {
		if key, value, ok := strings.Cut(part, ": "); ok {
			fields[key] = value
		}
	}
	u := Upload{At: at, Source: "import", Error: fields["Error"], UserAgent: fields["User-Agent"]}
	size, _ := strings.CutSuffix(fields["Size"], " bytes")
	u.Size, _ = strconv.ParseInt(size, 10, 64)
	var iv IVs
	if _, err := fmt.Sscanf(fields["IVs"], "%d/%d/%d", &iv.Atk, &iv.Def, &iv.Sta); err == nil {
		u.IV = &iv
	}
	name := fields["Pokemon"]
	if name != "Unknown" { // the old app's word for "no name found"
		u.Pokemon = d.displayName(name)
	}
	switch {
	case u.Error == "":
	case name == "Unknown" || name == "":
		u.ErrorKind = "no_name"
	default:
		u.ErrorKind = "unknown_pokemon"
	}
	return u, true
}

// importLog replaces all previously imported rows with the contents of the log,
// so running it twice does not duplicate anything.
func importLog(ctx context.Context, url string, dex *Dex, log io.Reader) (imported, skipped int, err error) {
	var rows [][]any
	scanner := bufio.NewScanner(log)
	for scanner.Scan() {
		if u, ok := dex.parseOldLine(scanner.Text()); ok {
			rows = append(rows, u.values())
		} else {
			skipped++
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, 0, err
	}

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx) // does nothing after a commit

	if _, err := tx.Exec(ctx, schema+"\nDELETE FROM uploads WHERE source = 'import';"); err != nil {
		return 0, 0, err
	}
	n, err := tx.CopyFrom(ctx, pgx.Identifier{"uploads"}, uploadColumns, pgx.CopyFromRows(rows))
	if err != nil {
		return 0, 0, err
	}
	return int(n), skipped, tx.Commit(ctx)
}
