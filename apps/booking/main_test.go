package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func form(change map[string]string) (string, io.Reader) {
	f := map[string]string{"الاسم": "عميل", "رقم الهاتف": "0100 000 0000", "email": "visitor@example.test", "المنطقة": "القاهرة", "الخدمة": "مطابخ", "تفاصيل المشروع": "سطر أول\r\nسطر ثان"}
	for k, v := range change {
		f[k] = v
	}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range f {
		_ = w.WriteField(k, v)
	}
	w.Close()
	return w.FormDataContentType(), &b
}

func press(s *server, origin string, change map[string]string) int {
	kind, body := form(change)
	r := httptest.NewRequest(http.MethodPost, "/booking", body)
	r.Header.Set("Content-Type", kind)
	r.Header.Set("Origin", origin)
	r.Header.Set("X-Visitor", "203.0.113.9")
	w := httptest.NewRecorder()
	s.book(w, r)
	return w.Code
}

func fresh(send func(booking) error) *server {
	return &server{origin: "https://site.test", limit: newLimiter(5, time.Minute, 60, time.Hour), slots: make(chan struct{}, 4), send: send}
}

func TestWhatIsTaken(t *testing.T) {
	long := strings.Repeat("ا", 5001)
	for name, c := range map[string]struct {
		origin string
		change map[string]string
		code   int
		sent   int
	}{
		"a good request":         {"https://site.test", nil, 200, 1},
		"without an email":       {"https://site.test", map[string]string{"email": ""}, 200, 1},
		"arabic digits":          {"https://site.test", map[string]string{"رقم الهاتف": "٠١٠٠٠٠٠٠٠٠٠"}, 200, 1},
		"a robot":                {"https://site.test", map[string]string{"_honey": "x"}, 200, 0},
		"another page":           {"https://other.test", nil, 403, 0},
		"no page":                {"", nil, 403, 0},
		"no name":                {"https://site.test", map[string]string{"الاسم": "  "}, 422, 0},
		"no phone number":        {"https://site.test", map[string]string{"رقم الهاتف": "call me"}, 422, 0},
		"a header in the email":  {"https://site.test", map[string]string{"email": "a@b.test\r\nBcc: c@d.test"}, 422, 0},
		"a name with an address": {"https://site.test", map[string]string{"email": "X <a@b.test>"}, 422, 0},
		"too long":               {"https://site.test", map[string]string{"تفاصيل المشروع": long}, 422, 0},
		"much too long":          {"https://site.test", map[string]string{"تفاصيل المشروع": long + long + long + long}, 413, 0},
	} {
		sent := 0
		if code := press(fresh(func(booking) error { sent++; return nil }), c.origin, c.change); code != c.code || sent != c.sent {
			t.Errorf("%s: %d and %d sent, expected %d and %d", name, code, sent, c.code, c.sent)
		}
	}
}

func TestLimitsAndFailure(t *testing.T) {
	s := fresh(func(booking) error { return nil })
	for i := 1; i <= 6; i++ {
		if code, want := press(s, s.origin, nil), map[bool]int{true: 200, false: 429}[i <= 5]; code != want {
			t.Errorf("request %d: %d, expected %d", i, code, want)
		}
	}
	l, now := newLimiter(1, time.Minute, 3, time.Hour), time.Now()
	for _, v := range []string{"a", "b", "c"} {
		if !l.allow(v, now) {
			t.Errorf("%s should pass", v)
		}
	}
	if l.allow("d", now) || l.allow("a", now.Add(2*time.Minute)) || !l.allow("a", now.Add(2*time.Hour)) {
		t.Error("the limit for everybody does not hold")
	}
	if code := press(fresh(func(booking) error { return errors.New("x") }), "https://site.test", nil); code != 502 {
		t.Errorf("a failed email must be told to the visitor, got %d", code)
	}
}

// A mail server for one test: it signs in one user and keeps what it is given.
func mailServer(t *testing.T, refuse string) (config, *[]string) {
	h := httptest.NewUnstartedServer(nil)
	h.StartTLS()
	cert := h.TLS.Certificates[0]
	pool := x509.NewCertPool()
	pool.AddCert(h.Certificate())
	h.Close()
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got := &[]string{}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			serve(c, refuse, got)
		}
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return config{host: "127.0.0.1", port: port, user: "info@company.test", password: "p", to: "info@company.test", tls: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}}, got
}

func serve(c net.Conn, refuse string, got *[]string) {
	defer c.Close()
	in := bufio.NewReader(c)
	say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
	say("220 test")
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		word := strings.ToUpper(strings.Fields(line + " x")[0])
		if word == refuse {
			*got = append(*got, "refused "+word)
			say("535 no, info@company.test")
			continue
		}
		switch word {
		case "EHLO":
			say("250-test\r\n250 AUTH PLAIN")
		case "AUTH":
			say("235 ok")
		case "DATA":
			say("354 go")
			var m strings.Builder
			for {
				l, err := in.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				m.WriteString(l)
			}
			*got = append(*got, m.String())
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func TestTheEmail(t *testing.T) {
	c, got := mailServer(t, "")
	b := booking{name: "عميل", phone: "0100", email: "visitor@example.test", area: "القاهرة", service: "مطابخ", details: "سطر أول\nBcc: someone@example.test\n.\nآخر"}
	if err := c.send(b); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 {
		t.Fatalf("%d emails, expected one", len(*got))
	}
	m, err := mail.ReadMessage(strings.NewReader((*got)[0]))
	if err != nil {
		t.Fatal(err)
	}
	if m.Header.Get("Bcc") != "" || m.Header.Get("Reply-To") != "<visitor@example.test>" || m.Header.Get("To") != "<info@company.test>" {
		t.Errorf("headers: %v", m.Header)
	}
	raw, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, m.Body))
	for _, part := range []string{b.name, b.phone, b.area, b.service, b.details} {
		if !strings.Contains(string(raw), part) {
			t.Errorf("the email lacks %q", part)
		}
	}
}

func TestARefusal(t *testing.T) {
	c, got := mailServer(t, "AUTH")
	err := c.send(booking{details: "x"})
	if err == nil || err.Error() != "sign in: refused with 535" {
		t.Errorf("got %v", err)
	}
	if len(*got) != 2 {
		t.Errorf("tried %d times, expected two", len(*got))
	}
	c, got = mailServer(t, "DATA")
	if c.send(booking{details: "x"}) == nil {
		t.Error("a refused message is not a sent one")
	}
	_ = got
	c.tls = &tls.Config{ServerName: "127.0.0.1"}
	if c.send(booking{details: "x"}) == nil {
		t.Error("a mail server with an unknown certificate must not get the password")
	}
}
