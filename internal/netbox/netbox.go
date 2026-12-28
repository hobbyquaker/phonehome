// Package netbox reads names, roles and network cards from NetBox. It only ever sends GET.
package netbox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/hobbyquaker/phonehome/internal/lang"
)

// Entry is a virtual machine or a device.
type Entry struct {
	ID   int      `json:"id"`
	Name string   `json:"name"`
	Kind string   `json:"kind"` // vm or device
	Role string   `json:"role,omitempty"`
	IP   string   `json:"ip,omitempty"`
	MACs []string `json:"macs,omitempty"`
	Link string   `json:"link"`
	// Only devices have these: manufacturer and model, and the room.
	Hardware string `json:"hardware,omitempty"`
	Location string `json:"location,omitempty"`
}

// client is one connection. It keeps nothing.
type client struct {
	base, token string
	http        *http.Client
}

// newClient returns a client that trusts the certificates in ca (PEM) in addition to those of the system.
func newClient(base, token string, ca []byte) (*client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if len(ca) > 0 {
		pool, err := x509.SystemCertPool()
		if err != nil {
			return nil, err
		}
		if !pool.AppendCertsFromPEM(ca) {
			return nil, errors.New("no certificate in the CA of NetBox")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &client{base: base, token: token, http: &http.Client{Timeout: 20 * time.Second, Transport: tr,
		// A redirect could carry the token elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// read asks for everything.
func (c *client) read(ctx context.Context) ([]Entry, error) {
	defer c.http.CloseIdleConnections()
	entries := []Entry{}
	for _, src := range []struct{ kind, path, cards string }{{"vm", "virtualization/virtual-machines", "virtualization/interfaces"}, {"device", "dcim/devices", "dcim/interfaces"}} {
		first := len(entries)
		if err := c.list(ctx, src.kind, src.path, &entries); err != nil {
			return nil, err
		}
		index := map[int]*Entry{}
		for i := first; i < len(entries); i++ {
			index[entries[i].ID] = &entries[i]
		}
		if err := c.cards(ctx, src.path, src.cards, index); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

type named struct {
	Name string `json:"name"`
}

func (n *named) text() string {
	if n == nil {
		return ""
	}
	return n.Name
}

// pages reads a list page by page. f gets the raw results of one.
func (c *client) pages(ctx context.Context, path string, f func(json.RawMessage) (int, error)) error {
	const page = 200
	for offset := 0; offset < 50000; offset += page {
		var body struct {
			Count   int             `json:"count"`
			Results json.RawMessage `json:"results"`
		}
		if err := c.get(ctx, path, fmt.Sprintf("%s/api/%s/?limit=%d&offset=%d", c.base, path, page, offset), &body); err != nil {
			return err
		}
		n, err := f(body.Results)
		if err != nil {
			return lang.Errorf(err, "NetBox antwortet mit etwas Unlesbarem")
		}
		if n == 0 || offset+n >= body.Count {
			return nil
		}
	}
	return lang.Errorf(nil, "NetBox hat zu viele Einträge")
}

func (c *client) list(ctx context.Context, kind, path string, out *[]Entry) error {
	return c.pages(ctx, path, func(raw json.RawMessage) (int, error) {
		var list []struct {
			ID         int     `json:"id"`
			Name       *string `json:"name"`
			Role       *named  `json:"role"`
			DeviceRole *named  `json:"device_role"` // devices before NetBox 4
			Location   *named  `json:"location"`
			Type       *struct {
				Model        string `json:"model"`
				Manufacturer *named `json:"manufacturer"`
			} `json:"device_type"`
			PrimaryIP *struct {
				Address string `json:"address"`
			} `json:"primary_ip4"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return 0, err
		}
		for _, r := range list {
			if r.Name == nil || *r.Name == "" {
				continue
			}
			e := Entry{ID: r.ID, Name: *r.Name, Kind: kind, Role: r.Role.text(), Link: fmt.Sprintf("%s/%s/%d/", c.base, path, r.ID), Location: r.Location.text()}
			if r.Type != nil {
				e.Hardware = strings.TrimSpace(r.Type.Manufacturer.text() + " " + r.Type.Model)
			}
			if e.Role == "" {
				e.Role = r.DeviceRole.text()
			}
			if r.PrimaryIP != nil {
				e.IP, _, _ = strings.Cut(r.PrimaryIP.Address, "/")
			}
			*out = append(*out, e)
		}
		return len(list), nil
	})
}

// cards reads the MAC addresses: one per interface before NetBox 4.2, a list since then.
func (c *client) cards(ctx context.Context, owners, path string, index map[int]*Entry) error {
	return c.pages(ctx, path, func(raw json.RawMessage) (int, error) {
		type owner struct {
			ID int `json:"id"`
		}
		var list []struct {
			Device *owner  `json:"device"`
			VM     *owner  `json:"virtual_machine"`
			MAC    *string `json:"mac_address"`
			MACs   []struct {
				MAC string `json:"mac_address"`
			} `json:"mac_addresses"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return 0, err
		}
		for _, r := range list {
			o := r.Device
			if owners == "virtualization/virtual-machines" {
				o = r.VM
			}
			if o == nil || index[o.ID] == nil {
				continue
			}
			e := index[o.ID]
			add := func(mac string) {
				if mac = strings.ToLower(mac); mac != "" && !slices.Contains(e.MACs, mac) {
					e.MACs = append(e.MACs, mac)
				}
			}
			if r.MAC != nil {
				add(*r.MAC)
			}
			for _, m := range r.MACs {
				add(m.MAC)
			}
		}
		return len(list), nil
	})
}

func (c *client) get(ctx context.Context, what, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	// The tokens of NetBox 4.5 and later begin with nbt_ and are sent under another word.
	word := "Token "
	if strings.HasPrefix(c.token, "nbt_") {
		word = "Bearer "
	}
	req.Header.Set("Authorization", word+c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return unreachable(err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusUnauthorized:
		return lang.Errorf(nil, "NetBox lehnt das Token ab")
	case resp.StatusCode == http.StatusForbidden:
		// The same status for a wrong token and for one that may not read this.
		var body struct {
			Detail string `json:"detail"`
		}
		json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body) //nolint:errcheck // then it is empty
		if strings.Contains(strings.ToLower(body.Detail), "permission") {
			return lang.Errorf(nil, "Das Token darf „%s“ nicht lesen. Es braucht in NetBox das Recht „view“ dafür", what)
		}
		return lang.Errorf(nil, "NetBox lehnt das Token ab")
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return lang.Errorf(nil, "Diese Adresse leitet woandershin weiter. Trag die endgültige Adresse ein")
	case resp.StatusCode == http.StatusNotFound:
		return lang.Errorf(nil, "Unter dieser Adresse ist kein NetBox")
	default:
		return lang.Errorf(nil, "NetBox antwortet mit %s", resp.Status)
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 32<<20)).Decode(dst); err != nil {
		return lang.Errorf(err, "NetBox antwortet mit etwas Unlesbarem")
	}
	return nil
}

// unreachable says in a sentence what kept the request from arriving.
func unreachable(err error) error {
	var (
		dns     *net.DNSError
		unknown x509.UnknownAuthorityError
		name    x509.HostnameError
		invalid x509.CertificateInvalidError
		plain   tls.RecordHeaderError
		timeout net.Error
	)
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		return lang.Errorf(err, "Der Name dieser Adresse ist nicht bekannt")
	case errors.As(err, &unknown):
		return lang.Errorf(err, "Das Zertifikat stammt von einer CA, der dieser Server nicht vertraut. Trag sie unter „Eigene CA“ ein")
	case errors.As(err, &name):
		return lang.Errorf(err, "Das Zertifikat ist für einen anderen Namen ausgestellt")
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return lang.Errorf(err, "Das Zertifikat ist abgelaufen oder noch nicht gültig")
	case errors.As(err, &plain) || strings.Contains(err.Error(), "server gave HTTP response to HTTPS client"):
		return lang.Errorf(err, "Dort wird kein HTTPS gesprochen. Vielleicht beginnt die Adresse mit http://")
	case errors.Is(err, syscall.ECONNREFUSED):
		return lang.Errorf(err, "Unter dieser Adresse nimmt niemand Verbindungen an")
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout():
		return lang.Errorf(err, "NetBox hat nicht rechtzeitig geantwortet")
	}
	return lang.Errorf(err, "NetBox antwortet nicht")
}
