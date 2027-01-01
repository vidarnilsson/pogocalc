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
	"regexp"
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
	noNameReply  = "Couldn’t find the Pokémon’s name or IV. Take the screenshot on the appraisal screen, with the IV bars visible."
	unknownReply = "This Pokémon is not supported yet. If that seems wrong, try a new screenshot."
	noBarsReply  = noNameReply
	serverReply  = "Something went wrong on our side. Please try again."
	busyReply    = "Busy right now, try again in a moment."
	tooFastReply = "You’re sending screenshots too fast. Wait a moment and try again."
	noIDReply    = "Your Shortcut is out of date. Update it to the latest version at " + siteURL
	noCPReply    = "No CP was sent. Type the Pokémon’s CP when the Shortcut asks for it."
	badCPReply   = "That doesn’t look like a CP. Type the Pokémon’s CP as a number, for example 1132."
	badIDReply   = "Your Shortcut’s ID isn’t valid. Delete unique_id.txt from the Shortcuts folder in the Files app, then run the Shortcut again."
)

// errorKind groups failures for statistics.
func errorKind(err error) string {
	switch failureReply(err) {
	case busyReply:
		return "busy"
	case noCPReply:
		return "no_cp"
	case badCPReply:
		return "bad_cp"
	case tooFastReply:
		return "rate_limited"
	case imageReply:
		return "bad_image"
	case unknownReply:
		return "unknown_pokemon"
	case serverReply:
		return "server"
	}
	var noStats noStatsError
	var mismatch cpMismatchError
	switch {
	case errors.As(err, &mismatch):
		return "cp_mismatch"
	case errors.Is(err, errNoName):
		return "no_name"
	case errors.Is(err, errNoID):
		return "no_id"
	case errors.Is(err, errBadID):
		return "bad_id"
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
	var mismatch cpMismatchError
	switch {
	case errors.Is(err, errBusy):
		return busyReply
	case errors.Is(err, errNoCP):
		return noCPReply
	case errors.Is(err, errBadCP):
		return badCPReply
	case errors.As(err, &mismatch):
		return fmt.Sprintf("That CP doesn’t match these IVs for %s. Check the CP you typed.", mismatch.name)
	case errors.Is(err, errRateLimited):
		return tooFastReply
	case errors.Is(err, errImage), errors.As(err, &tooLarge):
		return imageReply
	case errors.Is(err, errNoName):
		return noNameReply
	case errors.Is(err, errNoID):
		return noIDReply
	case errors.Is(err, errBadID):
		return badIDReply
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
	dex     *Dex
	limit   *limiter
	store   *Store       // nil without a database
	ids     *idRegistry  // nil without a database: every ID is accepted
	idLimit *rateLimiter // for GET /uuid; nil allows everything

	// Requests per minute, from one IP address and from one issued ID, for each
	// endpoint on its own. Nil allows everything.
	uploadIPLimit, uploadIDLimit *rateLimiter
	maxoutIPLimit, maxoutIDLimit *rateLimiter
	pageIPLimit                  *rateLimiter // for GET /pokemon, which has no ID
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /upload", s.upload)
	mux.HandleFunc("POST /purified", s.purified)
	mux.HandleFunc("POST /maxout", s.maxout)
	mux.HandleFunc("GET /pokemon", s.pokemon)
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("GET /uuid", s.newUUID)
	return mux
}

// answer is a successful reply: the page, a line for the log and what is saved.
type answer struct {
	html, summary string
	stored        []StoredResult
}

// upload replies with the IV ranks of the Pokémon in the screenshot.
func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	format := formatReply
	if clientVersion(r) == linkVersion {
		format = formatCard
	}
	s.serve(w, r, "upload", false, s.uploadIPLimit, s.uploadIDLimit, s.ranks(IVs{}, format))
}

// purified replies like upload, for the Pokémon after it is purified, which
// raises every IV by 2, up to 15. It shares the limits of upload, being the same
// kind of request.
func (s *server) purified(w http.ResponseWriter, r *http.Request) {
	s.serve(w, r, "purified", false, s.uploadIPLimit, s.uploadIDLimit, s.ranks(IVs{purifiedBonus, purifiedBonus, purifiedBonus}, formatPurifiedReply))
}

// purifiedBonus is what purifying adds to each IV.
const purifiedBonus = 2

// ranks ranks the IVs from the screenshot with a bonus added to each, up to 15.
func (s *server) ranks(bonus IVs, format func([]Result, IVs) string) func(name string, iv IVs, _ int) (answer, error) {
	return func(name string, iv IVs, _ int) (answer, error) {
		iv = IVs{min(iv.Atk+bonus.Atk, 15), min(iv.Def+bonus.Def, 15), min(iv.Sta+bonus.Sta, 15)}
		results, err := s.dex.Results(name, iv)
		if err != nil {
			return answer{}, err
		}
		a := answer{html: format(results, iv), summary: logSummary(results), stored: []StoredResult{}}
		for _, res := range results {
			a.stored = append(a.stored, StoredResult{
				Name: res.Name, Rank: res.Leagues[greatLeague].Rank,
				Ultra: res.Leagues[ultraLeague].Rank, Master: res.Leagues[masterLeague].Rank,
			})
		}
		return a, nil
	}
}

// maxout replies with what it costs to evolve and power up the Pokémon in the
// screenshot, given the CP the player typed.
func (s *server) maxout(w http.ResponseWriter, r *http.Request) {
	s.serve(w, r, "maxout", true, s.maxoutIPLimit, s.maxoutIDLimit, func(name string, iv IVs, cp int) (answer, error) {
		res, err := s.dex.MaxOut(name, iv, cp)
		if err != nil {
			return answer{}, err
		}
		return answer{html: maxOutReply(res, iv, cp), summary: levelSummary(res.Level)}, nil
	})
}

// serve runs one request through the shared steps, then logs and saves it.
func (s *server) serve(w http.ResponseWriter, r *http.Request, endpoint string, needCP bool,
	ipLimit, idLimit *rateLimiter, reply func(name string, iv IVs, cp int) (answer, error)) {
	start := time.Now()
	var cp int
	var check func() error
	if needCP {
		check = func() (err error) {
			cp, err = clientCP(strings.TrimSpace(r.Header.Get("CP")))
			return
		}
	}
	name, iv, err := s.process(w, r, ipLimit, idLimit, check)
	var a answer
	if err == nil {
		a, err = reply(name, *iv, cp)
	}
	u := Upload{
		At: start, Source: "live", Endpoint: endpoint, IP: clientIP(r), Country: clientCountry(r),
		IV: iv, CP: cp, Size: max(0, r.ContentLength), UserAgent: r.UserAgent(),
		UserID: clientID(r), Version: clientVersion(r),
	}
	if errors.Is(err, errBadID) {
		u.UserID = "" // never store an ID the server did not issue
	}
	if name != "" {
		u.Pokemon = s.dex.displayName(name)
	}
	var page string
	if err != nil {
		page = errorPage(failureReply(err)) // status stays 200 so the Shortcut shows the page
		u.ErrorKind, u.Error = errorKind(err), err.Error()
	} else {
		page, u.Results = a.html, a.stored
	}
	u.Duration = time.Since(start)

	// With a database, IP addresses are kept only there, where they expire.
	ip := u.IP
	if s.store != nil {
		ip = ""
	}
	logRequest(r, ip, name, iv, cp, a.summary, err)
	if !errors.Is(err, errRateLimited) { // a flood must not become a flood of writes
		s.store.Record(u)
	}
	if endpoint == "upload" && clientVersion(r) == linkVersion {
		writeCard(w, r, page, name, iv)
		return
	}
	writePage(w, page, pagePolicy)
}

// clientID reads the UUID the Shortcut made for itself. A missing or invalid
// one is ignored, and the upload is still answered.
func clientID(r *http.Request) string {
	id, err := uuid.Parse(strings.TrimSpace(r.Header.Get("UUID")))
	if err != nil || id == uuid.Nil() {
		return ""
	}
	return id.String()
}

var versionPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,16}$`)

// clientVersion reads the Shortcut version, for example "v1".
func clientVersion(r *http.Request) string {
	v := strings.TrimSpace(r.Header.Get("Version"))
	if !versionPattern.MatchString(v) {
		return ""
	}
	return v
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

// process checks who is asking and reads the name and the IVs. check, if set,
// validates the other headers once the sender is known, before the body is read.
func (s *server) process(w http.ResponseWriter, r *http.Request, ipLimit, idLimit *rateLimiter, check func() error) (name string, iv *IVs, err error) {
	// Every Shortcut sends the ID it was given by GET /uuid. Only IDs this
	// server issued are accepted, so edited or invented ones are turned away.
	// The cheapest checks come first, so a flood costs little: the address, then
	// the ID, then the ID's own limit. Only issued IDs reach the last one, so
	// invented IDs cannot fill its memory.
	if ok, _ := ipLimit.allow(clientIP(r)); !ok {
		err = errRateLimited
		return
	}
	if strings.TrimSpace(r.Header.Get("UUID")) == "" {
		err = errNoID
		return
	}
	id := clientID(r)
	if id == "" || !s.ids.valid(r.Context(), uuid.MustParse(id)) {
		err = errBadID
		return
	}
	if ok, _ := idLimit.allow(id); !ok {
		err = errRateLimited
		return
	}
	if check != nil {
		if err = check(); err != nil {
			return
		}
	}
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
	sent := strings.TrimSpace(r.Header.Get("Pokemon"))
	if sent != "" && len(sent) <= maxNameBytes {
		name = sent
	}
	img, err := decodeScreenshot(data)
	if err == nil {
		var read IVs
		if read, err = readIVs(img); err == nil {
			iv = &read
		}
	}
	// Without a name the IVs are still returned, for the link to the full page.
	if name == "" {
		err = errNoName
	}
	return
}

// logRequest writes one line in the same layout as the old upload_log.txt.
// Client-supplied values are quoted or cleaned so they cannot forge lines.
func logRequest(r *http.Request, ip, name string, iv *IVs, cp int, reply string, err error) {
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
	if cp > 0 {
		parts = append(parts, fmt.Sprintf("CP: %d", cp))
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

// logSummary is the short form of a reply, so the log keeps one line each.
// Ranks are listed Great, Ultra, Master, with - where a league is not listed.
func logSummary(results []Result) string {
	if len(results) == 0 {
		return "none"
	}
	parts := make([]string, len(results))
	for i, r := range results {
		ranks := make([]string, len(r.Leagues))
		for l, ranking := range r.Leagues {
			ranks[l] = "-"
			if ranking.Rank > 0 {
				ranks[l] = fmt.Sprint(ranking.Rank)
			}
		}
		parts[i] = fmt.Sprintf("%s: %s", r.Name, strings.Join(ranks, "/"))
	}
	return strings.Join(parts, " - ")
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status": "ok", "timestamp": time.Now().Format(time.RFC3339),
	})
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
	workers := envInt("OCR_WORKERS", runtime.GOMAXPROCS(0))
	queue := envInt("OCR_QUEUE", 10*workers)
	var store *Store
	if url := os.Getenv("DATABASE_URL"); url != "" {
		days := envInt("IP_RETENTION_DAYS", 30)
		if store, err = openStore(url, time.Duration(days)*24*time.Hour); err != nil {
			log.Fatalf("DATABASE_URL: %v", err)
		}
	}
	s := &server{
		dex: dex, limit: newLimiter(workers, queue), store: store,
		idLimit:       newRateLimiter(envInt("UUID_PER_HOUR", 30), time.Hour),
		uploadIPLimit: newRateLimiter(envInt("UPLOADS_PER_MINUTE_IP", 150), time.Minute),
		uploadIDLimit: newRateLimiter(envInt("UPLOADS_PER_MINUTE", 30), time.Minute),
		maxoutIPLimit: newRateLimiter(envInt("UPLOADS_PER_MINUTE_IP", 150), time.Minute),
		maxoutIDLimit: newRateLimiter(envInt("MAXOUT_PER_MINUTE", 30), time.Minute),
		pageIPLimit:   newRateLimiter(envInt("UPLOADS_PER_MINUTE_IP", 150), time.Minute),
	}
	if store != nil {
		s.ids = newIDRegistry(store)
	}
	addr := ":5001"
	if port := os.Getenv("PORT"); port != "" {
		addr = ":" + port
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.routes(),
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
