// Command pogocalc reads Pokemon GO appraisal screenshots and replies with
// IV ranks for Great, Ultra and Master League.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"uuid"
)

const (
	maxUploadBytes = 100_000 // cropped screenshots are about 20 000
	maxNameBytes   = 64      // longer than any Pokemon name
)

const (
	imageReply   = "Couldn't open the image. Send a JPEG or PNG screenshot."
	noNameReply  = "Couldn't find the Pokémon's name or IV. Take the screenshot on the appraisal screen, with the appraisal/IV window open."
	unknownReply = "This Pokémon is not supported yet. If that seems wrong, try a new screenshot."
	noBarsReply  = noNameReply
	serverReply  = "Something went wrong on our side. Please try again."
	busyReply    = "Busy right now, try again in a moment."
)

// errorKind groups failures for statistics.
func errorKind(err error) string {
	switch failureReply(err) {
	case busyReply:
		return "busy"
	case imageReply:
		return "bad_image"
	case unknownReply:
		return "unknown_pokemon"
	case serverReply:
		return "server"
	}
	var noStats noStatsError
	switch {
	case errors.Is(err, errNoName):
		return "no_name"
	case errors.Is(err, errNoBars):
		return "no_iv_bars"
	case errors.As(err, &noStats):
		return "no_stats"
	}
	return "server"
}

// failureReply tells the user what happened; the log keeps the technical error.
func failureReply(err error) string {
	var tooLarge *http.MaxBytesError
	var noStats noStatsError
	switch {
	case errors.Is(err, errBusy):
		return busyReply
	case errors.Is(err, errImage), errors.As(err, &tooLarge):
		return imageReply
	case errors.Is(err, errNoName):
		return noNameReply
	case errors.Is(err, errUnknownSpecies):
		return unknownReply
	case errors.Is(err, errNoBars):
		return noBarsReply
	case errors.As(err, &noStats):
		words := strings.Split(noStats.name, "-")
		for i, w := range words {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
		return fmt.Sprintf("I don't have stats for %s yet.", strings.Join(words, " "))
	}
	return serverReply
}

type server struct {
	dex   *Dex
	limit *limiter
	store *Store // nil without a database
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /upload", s.upload)
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("GET /uuid", newUUID)
	return mux
}

func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	name, iv, results, err := s.process(w, r)
	u := Upload{
		At: start, Source: "live", IP: clientIP(r), Country: clientCountry(r),
		IV: iv, Size: max(0, r.ContentLength), UserAgent: r.UserAgent(),
	}
	if name != "" {
		u.Pokemon = s.dex.displayName(name)
	}
	var reply, summary string
	if err != nil {
		reply = errorPage(failureReply(err)) // status stays 200 so the Shortcut shows the page
		u.ErrorKind, u.Error = errorKind(err), err.Error()
	} else {
		reply, summary = formatReply(results, *iv), logSummary(results)
		u.Results = []StoredResult{}
		for _, res := range results {
			u.Results = append(u.Results, StoredResult{
				Name: res.Name, Rank: res.Leagues[greatLeague].Rank,
				Ultra: res.Leagues[ultraLeague].Rank, Master: res.Leagues[masterLeague].Rank,
			})
		}
	}
	u.Duration = time.Since(start)

	// With a database, IP addresses are kept only there, where they expire.
	ip := u.IP
	if s.store != nil {
		ip = ""
	}
	logRequest(r, ip, name, iv, summary, err)
	s.store.Record(u)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	io.WriteString(w, reply)
}

// clientIP and clientCountry read proxy headers only when told to trust them:
// set the variables only if every request comes through a proxy that overwrites
// the header, otherwise clients can fake it.
func clientIP(r *http.Request) string {
	if header := os.Getenv("TRUSTED_IP_HEADER"); header != "" {
		if forwarded := net.ParseIP(r.Header.Get(header)); forwarded != nil {
			return forwarded.String()
		}
	}
	if ip, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return ip
	}
	return r.RemoteAddr
}

func clientCountry(r *http.Request) string {
	header := os.Getenv("TRUSTED_COUNTRY_HEADER")
	if header == "" {
		return ""
	}
	// Cloudflare uses XX for unknown and T1 for Tor.
	code := r.Header.Get(header)
	if len(code) != 2 || code == "XX" || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return ""
	}
	return code
}

func (s *server) process(w http.ResponseWriter, r *http.Request) (name string, iv *IVs, results []Result, err error) {
	// Reserve a place before reading the upload, which keeps memory use bounded.
	leave, err := s.limit.admit()
	if err != nil {
		return
	}
	defer leave()
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUploadBytes))
	if err != nil {
		return
	}
	done, err := s.limit.start(r.Context())
	if err != nil {
		return
	}
	defer done()
	// The phone reads the name from the screenshot and sends it along.
	sent := strings.TrimSpace(r.Header.Get("Name"))
	if sent == "" || len(sent) > maxNameBytes {
		err = errNoName
		return
	}
	name = sent
	img, err := decodeScreenshot(data)
	if err != nil {
		return
	}
	read, err := readIVs(img)
	if err != nil {
		return
	}
	iv = &read
	results, err = s.dex.Results(name, read)
	return
}

// logRequest writes one line in the same layout as the old upload_log.txt.
// Client-supplied values are quoted or cleaned so they cannot forge lines.
func logRequest(r *http.Request, ip, name string, iv *IVs, reply string, err error) {
	clean := strings.NewReplacer("\n", " ", "\r", " ", "|", "/").Replace

	parts := []string{
		"[" + time.Now().Format("2006-01-02 15:04:05") + "]",
		fmt.Sprintf("Size: %d bytes", max(0, r.ContentLength)),
		"Content-Type: " + clean(r.Header.Get("Content-Type")),
	}
	if ip != "" {
		parts = append(parts, "IP: "+ip)
	}
	if name != "" {
		parts = append(parts, "Pokemon: "+clean(name))
	}
	if iv != nil {
		parts = append(parts, fmt.Sprintf("IVs: %d/%d/%d", iv.Atk, iv.Def, iv.Sta))
	}
	if reply != "" {
		parts = append(parts, "Response: "+reply)
	}
	if err != nil {
		parts = append(parts, "Error: "+clean(err.Error()))
	}
	parts = append(parts, "User-Agent: "+clean(r.UserAgent()))
	fmt.Println(strings.Join(parts, " | "))
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status": "ok", "timestamp": time.Now().Format(time.RFC3339),
	})
}

func newUUID(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // a cached reply would repeat the UUID
	io.WriteString(w, uuid.New().String())
}

// envInt reads a positive number from the environment.
func envInt(name string, fallback int) int {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		log.Fatalf("%s must be a positive number, got %q", name, value)
	}
	return n
}

func main() {
	dex, err := loadDex()
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) == 3 && os.Args[1] == "import" {
		runImport(dex, os.Args[2])
		return
	}
	workers := envInt("OCR_WORKERS", runtime.GOMAXPROCS(0))
	queue := envInt("OCR_QUEUE", 10*workers)
	var store *Store
	if url := os.Getenv("DATABASE_URL"); url != "" {
		days := envInt("IP_RETENTION_DAYS", 30)
		if store, err = openStore(url, time.Duration(days)*24*time.Hour); err != nil {
			log.Fatalf("DATABASE_URL: %v", err)
		}
	}
	addr := ":5001"
	if port := os.Getenv("PORT"); port != "" {
		addr = ":" + port
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           (&server{dex, newLimiter(workers, queue), store}).routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
	}
	log.Printf("listening on %s, %d workers, queue of %d, database: %t", addr, workers, queue, store != nil)

	// On shutdown, finish requests and save what is still queued.
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	select {
	case err := <-failed:
		log.Fatal(err)
	case <-stop.Done():
	}
	ctx, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("shutdown: %v", err)
	}
	store.Close()
}

func runImport(dex *Dex, path string) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	file, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()
	imported, skipped, err := importLog(context.Background(), url, dex, file)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("imported %d uploads, skipped %d lines", imported, skipped)
}
