package notify

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hobbyquaker/phonehome/internal/db"
	"github.com/hobbyquaker/phonehome/internal/store"
)

type fake struct {
	err   error
	panic bool
	got   []string
	out   bool
}

func (f *fake) Name() string  { return map[bool]string{true: "out", false: "in"}[f.out] }
func (f *fake) Outside() bool { return f.out }
func (f *fake) To() string    { return "x" }
func (f *fake) Send(_ context.Context, title, text string) error {
	if f.panic {
		panic("boom")
	}
	f.got = append(f.got, title+"|"+text)
	return f.err
}

func newStore(t *testing.T) *store.Store {
	t.Helper()
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "x.db"), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return store.New(d)
}

func TestQueue(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	out, in := &fake{out: true, err: errors.New("no route")}, &fake{panic: true}
	s := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), func() {}, out, in)
	s.Waits = []time.Duration{0, time.Hour}
	s.Add(Message{Reason: "upload", Title: "T", Text: "with hostname", Short: "short"})
	s.Flush(ctx)
	list, _ := st.Messages(ctx, false, 10)
	if len(list) != 2 || list[1].State != store.MessageWaiting || list[1].Error != "no route" || !strings.Contains(list[0].Error, "boom") {
		t.Fatalf("%+v %+v", list[0], list[1])
	}
	if len(out.got) != 1 || out.got[0] != "T|short" {
		t.Error("the text for outside:", out.got)
	}
	s.Flush(ctx) // the second try, then an hour of waiting
	s.Flush(ctx)
	if len(out.got) != 2 {
		t.Error(len(out.got), "tries")
	}
	// Given up after the last try, and a restart goes on with what waits.
	s = New(st, s.log, func() {}, out, in)
	s.Waits = []time.Duration{0}
	list, _ = st.Messages(ctx, true, 10)
	for _, m := range list {
		m.NextAt = time.Now().Add(-time.Second)
		st.UpdateMessage(ctx, m) //nolint:errcheck
	}
	in.panic = false
	s.Flush(ctx)
	list, _ = st.Messages(ctx, false, 10)
	if list[1].State != store.MessageFailed || list[1].Tries != 3 || list[0].State != store.MessageSent || in.got[0] != "T|with hostname" {
		t.Errorf("%+v %+v", list[0], list[1])
	}
	s.Flush(ctx)
	if len(out.got) != 3 || len(in.got) != 1 {
		t.Error("sent again")
	}
	// A channel that was removed from the configuration.
	s.Add(Message{Reason: "upload", Title: "T"})
	s.Channels = nil
	s.Flush(ctx)
	if list, _ = st.Messages(ctx, false, 1); list[0].State != store.MessageFailed {
		t.Errorf("%+v", list[0])
	}
}

func TestPushover(t *testing.T) {
	answer, status := `{"status":1}`, 200
	var form url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm() //nolint:errcheck
		form = r.PostForm
		w.WriteHeader(status)
		fmt.Fprint(w, answer)
	}))
	defer srv.Close()
	p := &Pushover{URL: srv.URL, Token: "tok3n", User: "us3r"}
	if err := p.Send(context.Background(), "Ä", "text"); err != nil || form.Get("title") != "Ä" || form.Get("token") != "tok3n" || form.Get("user") != "us3r" {
		t.Error(err, form)
	}
	answer, status = `{"status":0,"errors":["application token tok3n is invalid"]}`, 400
	if err := p.Send(context.Background(), "x", "x"); err == nil || strings.Contains(err.Error(), "tok3n") || !strings.Contains(err.Error(), "invalid") {
		t.Error(err)
	}
	answer, status = `<html>`, 200
	if err := p.Send(context.Background(), "x", "x"); err == nil {
		t.Error("a strange answer is no success")
	}
	srv.Close()
	if err := p.Send(context.Background(), "x", "x"); err == nil || strings.Contains(err.Error(), "tok3n") {
		t.Error(err)
	}
}

// smtpServer speaks just enough SMTP and returns what it got.
func smtpServer(t *testing.T, starttls bool, rcpt string) (addr string, got chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got = make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprint(c, "220 fake\r\n")
		var all strings.Builder
		sc := bufio.NewScanner(c)
		data := false
		for sc.Scan() {
			l := sc.Text()
			all.WriteString(l + "\n")
			switch {
			case data && l == ".":
				data = false
				fmt.Fprint(c, "250 ok\r\n")
			case data:
			case strings.HasPrefix(l, "EHLO"):
				if starttls {
					fmt.Fprint(c, "250-fake\r\n250-STARTTLS\r\n250 AUTH PLAIN\r\n")
				} else {
					fmt.Fprint(c, "250-fake\r\n250 AUTH PLAIN\r\n")
				}
			case strings.HasPrefix(l, "AUTH"):
				fmt.Fprint(c, "235 ok\r\n")
			case strings.HasPrefix(l, "RCPT"):
				fmt.Fprint(c, rcpt+"\r\n")
			case l == "DATA":
				data = true
				fmt.Fprint(c, "354 go\r\n")
			case l == "QUIT":
				fmt.Fprint(c, "221 bye\r\n")
				got <- all.String()
				return
			default:
				fmt.Fprint(c, "250 ok\r\n")
			}
		}
		got <- all.String()
	}()
	return ln.Addr().String(), got
}

func TestMail(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addr, got := smtpServer(t, false, "250 ok")
	m := &Mail{Addr: addr, TLS: "none", User: "u", Password: "passw0rd", From: "a@example.org", Receiver: "b@example.org"}
	if err := m.Send(ctx, "Ärger\r\nBcc: evil@example.org", strings.Repeat("Zeile mit ß\n", 20)); err != nil {
		t.Fatal(err)
	}
	s := <-got
	head, body, _ := strings.Cut(s[strings.Index(s, "DATA"):], "\n\n")
	if strings.Contains(head, "\nBcc:") || !strings.Contains(head, "Subject: =?utf-8?q?") {
		t.Error(head)
	}
	body, _, _ = strings.Cut(body, "\n.\n")
	if raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(body, "\n", "")); err != nil || !strings.HasPrefix(string(raw), "Zeile mit ß\n") {
		t.Error(err, string(raw))
	}
	// Without STARTTLS nothing goes out, above all not the password.
	addr, got = smtpServer(t, false, "250 ok")
	m.Addr, m.TLS = addr, "starttls"
	if err := m.Send(ctx, "x", "x"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Error(err)
	}
	if s := <-got; strings.Contains(s, "AUTH") || strings.Contains(s, "MAIL") {
		t.Error(s)
	}
	addr, _ = smtpServer(t, false, "550 no such user")
	m.Addr, m.TLS = addr, "none"
	if err := m.Send(ctx, "x", "x"); err == nil || !strings.Contains(err.Error(), "no such user") || strings.Contains(err.Error(), "passw0rd") {
		t.Error(err)
	}
	// A server that accepts and says nothing.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	m.Addr = ln.Addr().String()
	short, cancel2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel2()
	at := time.Now()
	if err := m.Send(short, "x", "x"); err == nil || time.Since(at) > 3*time.Second {
		t.Error(err, time.Since(at))
	}
}
