// The booking form's sender: takes one request from the page, checks it, and sends it as one email through the company's own
// mailbox. It keeps nothing, and its log holds no visitor's data. Only the site's Caddy reaches it.
package main

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/mail"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type config struct {
	origin                         string // the only page that may send, like https://example.com
	host, port, user, password, to string
	tls                            *tls.Config
}

type booking struct{ name, phone, email, area, service, details string }

type server struct {
	origin string
	limit  *limiter
	slots  chan struct{} // how many are sent at the same moment
	send   func(booking) error
}

const (
	maxBody    = 32 << 10
	perVisitor = 5  // in ten minutes
	forAll     = 60 // in an hour: a flood must not reach the mailbox
)

var phone = regexp.MustCompile(`^\+?[0-9٠-٩][0-9٠-٩ ()-]{5,24}$`)

func answer(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": status == http.StatusOK, "message": message})
}

func (s *server) book(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != s.origin {
		answer(w, http.StatusForbidden, "This form is sent from the site only.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := r.ParseMultipartForm(maxBody); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			answer(w, http.StatusRequestEntityTooLarge, "The request is too long.")
			return
		}
		answer(w, http.StatusBadRequest, "The request cannot be read.")
		return
	}
	// A field that people don't see. A robot that fills it is told that all went well.
	if r.PostFormValue("_honey") != "" {
		log.Print("booking: dropped, the hidden field was filled")
		answer(w, http.StatusOK, "")
		return
	}
	b, ok := read(r)
	if !ok {
		answer(w, http.StatusUnprocessableEntity, "A field is missing or not right.")
		return
	}
	if !s.limit.allow(r.Header.Get("X-Visitor"), time.Now()) {
		log.Print("booking: refused, too many")
		answer(w, http.StatusTooManyRequests, "Too many requests. Try again later.")
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-time.After(10 * time.Second):
		answer(w, http.StatusServiceUnavailable, "Try again in a minute.")
		return
	}
	if err := s.send(b); err != nil {
		// The server's own words only: they name the step, not the visitor.
		log.Printf("booking: NOT SENT: %v", err)
		answer(w, http.StatusBadGateway, "The request could not be sent.")
		return
	}
	log.Print("booking: sent")
	answer(w, http.StatusOK, "")
}

func read(r *http.Request) (booking, bool) {
	ok := true
	line := func(field string, max int, must bool) string {
		v := strings.Join(strings.Fields(r.PostFormValue(field)), " ")
		if !utf8.ValidString(v) || utf8.RuneCountInString(v) > max || (must && v == "") {
			ok = false
		}
		return v
	}
	b := booking{
		name:    line("الاسم", 100, true),
		phone:   line("رقم الهاتف", 30, true),
		email:   line("email", 200, false),
		area:    line("المنطقة", 150, true),
		service: line("الخدمة", 100, true),
		details: strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("تفاصيل المشروع"), "\r\n", "\n")),
	}
	if !utf8.ValidString(b.details) || b.details == "" || utf8.RuneCountInString(b.details) > 5000 || !phone.MatchString(b.phone) {
		ok = false
	}
	if b.email != "" {
		if a, err := mail.ParseAddress(b.email); err != nil || a.Address != b.email {
			ok = false
		}
	}
	return b, ok
}

func setting(name string) string {
	v := os.Getenv(name)
	if v == "" {
		log.Fatalf("booking: the setting %s is missing", name)
	}
	return v
}

func main() {
	log.SetFlags(0)
	if len(os.Args) > 1 && os.Args[1] == "check" { // the container's health check: the image has no other program
		c := http.Client{Timeout: 2 * time.Second}
		r, err := c.Get("http://127.0.0.1:8080/healthz")
		if err != nil || r.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		return
	}
	c := config{origin: "https://" + setting("SITE_HOST"), host: setting("MAIL_HOST"), port: setting("MAIL_PORT"),
		user: setting("MAIL_USER"), password: setting("MAIL_PASSWORD"), to: setting("MAIL_TO")}
	c.tls = &tls.Config{ServerName: c.host, MinVersion: tls.VersionTLS12}
	s := &server{origin: c.origin, limit: newLimiter(perVisitor, 10*time.Minute, forAll, time.Hour), slots: make(chan struct{}, 4), send: c.send}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /booking", s.book)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { answer(w, http.StatusOK, "") })
	h := &http.Server{Addr: net.JoinHostPort("", "8080"), Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	log.Print("booking: ready")
	log.Fatal(h.ListenAndServe())
}
