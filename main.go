// Command pogocalc reads Pokemon GO appraisal screenshots and replies with
// Great League IV ranks.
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
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	maxUploadBytes = 10 << 20
	ocrTimeout     = 20 * time.Second
)

const (
	imageReply   = "Couldn't open the image. Send a JPEG or PNG screenshot."
	noNameReply  = "Couldn't find the Pokémon's name or IV. Take the screenshot on the appraisal screen, with the appraisal/IV window open."
	unknownReply = "This Pokémon is not supported yet. If that seems wrong, try a new screenshot."
	noBarsReply  = noNameReply
	serverReply  = "Something went wrong on our side. Please try again."
	busyReply    = "Busy right now, try again in a moment."
)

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
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /upload", s.upload)
	mux.HandleFunc("GET /health", health)
	return mux
}

func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	name, iv, results, err := s.process(w, r)
	var reply, summary string
	if err != nil {
		reply = failureReply(err) // status stays 200 so the Shortcut shows the text
	} else {
		reply, summary = formatReply(results, *iv), logSummary(results)
	}
	logRequest(r, name, iv, summary, err)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, reply)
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
	img, err := decodeScreenshot(data)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), ocrTimeout)
	defer cancel()
	text, err := readText(ctx, img)
	if err != nil {
		return
	}
	name, err = s.dex.parseName(text)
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
func logRequest(r *http.Request, name string, iv *IVs, reply string, err error) {
	ip, _, splitErr := net.SplitHostPort(r.RemoteAddr)
	if splitErr != nil {
		ip = r.RemoteAddr
	}
	// Set TRUSTED_IP_HEADER only when every request comes through a proxy that
	// overwrites that header, otherwise clients can fake their address.
	if header := os.Getenv("TRUSTED_IP_HEADER"); header != "" {
		if forwarded := net.ParseIP(r.Header.Get(header)); forwarded != nil {
			ip = forwarded.String()
		}
	}
	clean := strings.NewReplacer("\n", " ", "\r", " ", "|", "/").Replace

	parts := []string{
		"[" + time.Now().Format("2006-01-02 15:04:05") + "]",
		"IP: " + ip,
		fmt.Sprintf("Size: %d bytes", max(0, r.ContentLength)),
		"Content-Type: " + clean(r.Header.Get("Content-Type")),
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
	addr := ":5001"
	if port := os.Getenv("PORT"); port != "" {
		addr = ":" + port
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           (&server{dex, newLimiter(workers, queue)}).routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
	}
	log.Printf("listening on %s, %d OCR workers, queue of %d", addr, workers, queue)
	log.Fatal(srv.ListenAndServe())
}
