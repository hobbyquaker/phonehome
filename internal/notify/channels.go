package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/hobbyquaker/phonehome/internal/lang"
)

// Pushover sends through pushover.net.
type Pushover struct{ URL, Token, User string }

func (p *Pushover) Name() string  { return "pushover" }
func (p *Pushover) Outside() bool { return true }
func (p *Pushover) To() string    { return "Pushover" }

func (p *Pushover) Send(ctx context.Context, title, text string) error {
	form := url.Values{"token": {p.Token}, "user": {p.User}, "title": {title}, "message": {text}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.URL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return lang.Errorf(err, "Pushover antwortet nicht")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var body struct {
		Status int      `json:"status"`
		Errors []string `json:"errors"`
	}
	json.Unmarshal(raw, &body) //nolint:errcheck // then the status is 0
	if resp.StatusCode == http.StatusOK && body.Status == 1 {
		return nil
	}
	why := strings.Join(body.Errors, "; ")
	for _, secret := range []string{p.Token, p.User} {
		why = strings.ReplaceAll(why, secret, "…")
	}
	return lang.Errorf(nil, "Pushover lehnt ab (%s) %s", resp.Status, why)
}

// Mail sends through an SMTP server.
type Mail struct {
	Addr           string // host:port
	TLS            string // starttls, tls, none
	User, Password string
	CAFile         string
	From, Receiver string // plain addresses
}

func (m *Mail) Name() string  { return "mail" }
func (m *Mail) Outside() bool { return false }
func (m *Mail) To() string    { return m.Receiver }

func (m *Mail) Send(ctx context.Context, title, text string) (err error) {
	defer func() {
		if err != nil {
			err = lang.Errorf(err, "Mail")
		}
	}()
	host, _, err := net.SplitHostPort(m.Addr)
	if err != nil {
		return err
	}
	conf := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if m.CAFile != "" {
		pem, err := os.ReadFile(m.CAFile)
		if err != nil {
			return err
		}
		if conf.RootCAs, err = x509.SystemCertPool(); err != nil {
			return err
		}
		if !conf.RootCAs.AppendCertsFromPEM(pem) {
			return lang.Errorf(nil, "kein Zertifikat in der CA-Datei")
		}
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", m.Addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(30 * time.Second)
	}
	conn.SetDeadline(deadline) //nolint:errcheck
	if m.TLS == "tls" {
		conn = tls.Client(conn, conf)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	if m.TLS == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return lang.Errorf(nil, "der Server bietet kein STARTTLS an, es wurde nichts gesendet")
		}
		if err := c.StartTLS(conf); err != nil {
			return err
		}
	}
	if m.User != "" {
		if err := c.Auth(smtp.PlainAuth("", m.User, m.Password, host)); err != nil {
			return errors.New(strings.ReplaceAll(err.Error(), m.Password, "…"))
		}
	}
	if err := c.Mail(m.From); err != nil {
		return err
	}
	if err := c.Rcpt(m.Receiver); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(m.compose(title, text)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	c.Quit() //nolint:errcheck // it is accepted already
	return nil
}

func (m *Mail) compose(title, text string) []byte {
	id := make([]byte, 12)
	rand.Read(id) //nolint:errcheck // never fails
	_, domain, _ := strings.Cut(m.From, "@")
	var b bytes.Buffer
	title = strings.Join(strings.Fields(title), " ") // no line break into the header
	fmt.Fprintf(&b, "From: phonehome <%s>\r\nTo: <%s>\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@%s>\r\n", m.From, m.Receiver,
		mime.QEncoding.Encode("utf-8", title), time.Now().Format(time.RFC1123Z), hex.EncodeToString(id), domain)
	b.WriteString("Auto-Submitted: auto-generated\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	enc := base64.StdEncoding.EncodeToString([]byte(text + "\n"))
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	return b.Bytes()
}
