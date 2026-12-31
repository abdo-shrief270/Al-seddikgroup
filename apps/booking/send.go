package main

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// message builds the email. What the visitor wrote goes into the body only, and that is base64: it cannot add a header.
// The one exception is the address to answer to, which was checked and is written by net/mail.
func (c config) message(b booking, now time.Time) []byte {
	var m bytes.Buffer
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	head := func(k, v string) { fmt.Fprintf(&m, "%s: %s\r\n", k, v) }
	head("From", (&mail.Address{Name: "Al Seddik Group", Address: c.user}).String())
	head("To", (&mail.Address{Address: c.to}).String())
	if b.email != "" {
		head("Reply-To", (&mail.Address{Address: b.email}).String())
	}
	head("Subject", mime.BEncoding.Encode("utf-8", "طلب حجز معاينة جديد"))
	head("Date", now.Format(time.RFC1123Z))
	head("Message-ID", "<"+hex.EncodeToString(id)+"@"+c.user[strings.LastIndex(c.user, "@")+1:]+">")
	head("MIME-Version", "1.0")
	head("Content-Type", "text/plain; charset=utf-8")
	head("Content-Transfer-Encoding", "base64")
	m.WriteString("\r\n")
	var t strings.Builder
	for _, f := range [][2]string{{"الاسم", b.name}, {"رقم الهاتف", b.phone}, {"البريد الإلكتروني", b.email}, {"المنطقة", b.area}, {"الخدمة", b.service}} {
		if f[1] != "" {
			fmt.Fprintf(&t, "%s: %s\n", f[0], f[1])
		}
	}
	fmt.Fprintf(&t, "\nتفاصيل المشروع:\n%s\n", b.details)
	for s := base64.StdEncoding.EncodeToString([]byte(t.String())); s != ""; {
		n := min(76, len(s))
		m.WriteString(s[:n] + "\r\n")
		s = s[n:]
	}
	return m.Bytes()
}

// send tries a second time when the mail server could not be reached. After the message was handed over it never does:
// the same request must not arrive twice.
func (c config) send(b booking) error {
	msg := c.message(b, time.Now())
	handed, err := c.once(msg)
	if err != nil && !handed {
		time.Sleep(time.Second)
		_, err = c.once(msg)
	}
	return err
}

func (c config) once(msg []byte) (handed bool, err error) {
	step := func(name string, err error) error {
		if err == nil {
			return nil
		}
		// A refusal comes back with the server's own code. The rest of its text can repeat an address, so it stays out of the log.
		var t interface{ Timeout() bool }
		if errors.As(err, &t) && t.Timeout() {
			return fmt.Errorf("%s: no answer in time", name)
		}
		if s := err.Error(); len(s) > 3 && s[0] >= '4' && s[0] <= '5' {
			return fmt.Errorf("%s: refused with %s", name, s[:3])
		}
		return fmt.Errorf("%s: failed", name)
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 8 * time.Second}, "tcp", net.JoinHostPort(c.host, c.port), c.tls)
	if err != nil {
		return false, step("connect", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	s, err := smtp.NewClient(conn, c.host)
	if err != nil {
		return false, step("greeting", err)
	}
	if err = s.Auth(smtp.PlainAuth("", c.user, c.password, c.host)); err != nil {
		return false, step("sign in", err)
	}
	if err = s.Mail(c.user); err != nil {
		return false, step("sender", err)
	}
	if err = s.Rcpt(c.to); err != nil {
		return false, step("recipient", err)
	}
	w, err := s.Data()
	if err != nil {
		return false, step("message", err)
	}
	if _, err = w.Write(msg); err != nil {
		return true, step("message", err)
	}
	if err = w.Close(); err != nil {
		return true, step("message", err)
	}
	_ = s.Quit()
	return true, nil
}
