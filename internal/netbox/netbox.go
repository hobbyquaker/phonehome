// Package netbox reads names, roles and network cards from NetBox. It only ever sends GET.
package netbox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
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

// Client is the connection and what it last read.
type Client struct {
	base, token, cache string
	http               *http.Client

	load sync.Mutex
	mu   sync.Mutex
	data state
	err  error
}

type state struct {
	Base    string    `json:"base"` // the server it comes from
	At      time.Time `json:"at"`
	Entries []Entry   `json:"entries"`
}

// New returns a client; cache is the file that keeps the last answer over a restart.
func New(base, token, caFile, cache string) (*Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if caFile != "" {
		pool, err := x509.SystemCertPool()
		if err != nil {
			return nil, err
		}
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s: no certificate in it", caFile)
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	c := &Client{base: base, token: token, cache: cache, http: &http.Client{Timeout: 20 * time.Second, Transport: tr,
		// A redirect could carry the token elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if raw, err := os.ReadFile(cache); err == nil {
		var d state
		if json.Unmarshal(raw, &d) == nil && d.Base == base {
			c.data = d
		}
	}
	return c, nil
}

// Entries returns what is known, when it was read, and the error if the last reading failed.
func (c *Client) Entries() ([]Entry, time.Time, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.data.Entries, c.data.At, c.err
}

// Refresh reads everything again. On failure the older answer stays.
func (c *Client) Refresh(ctx context.Context) error {
	c.load.Lock()
	defer c.load.Unlock()
	entries := []Entry{}
	err := func() error {
		for _, src := range []struct{ kind, path, cards string }{{"vm", "virtualization/virtual-machines", "virtualization/interfaces"}, {"device", "dcim/devices", "dcim/interfaces"}} {
			first := len(entries)
			if err := c.list(ctx, src.kind, src.path, &entries); err != nil {
				return err
			}
			index := map[int]*Entry{}
			for i := first; i < len(entries); i++ {
				index[entries[i].ID] = &entries[i]
			}
			if err := c.cards(ctx, src.path, src.cards, index); err != nil {
				return err
			}
		}
		return nil
	}()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err = err; err != nil {
		return err
	}
	c.data = state{c.base, time.Now().UTC(), entries}
	if raw, err := json.Marshal(c.data); err == nil {
		os.WriteFile(c.cache, raw, 0o600) //nolint:errcheck // only for the next start
	}
	return nil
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
func (c *Client) pages(ctx context.Context, path string, f func(json.RawMessage) (int, error)) error {
	const page = 200
	for offset := 0; offset < 50000; offset += page {
		var body struct {
			Count   int             `json:"count"`
			Results json.RawMessage `json:"results"`
		}
		if err := c.get(ctx, fmt.Sprintf("%s/api/%s/?limit=%d&offset=%d", c.base, path, page, offset), &body); err != nil {
			return err
		}
		n, err := f(body.Results)
		if err != nil {
			return fmt.Errorf("NetBox antwortet mit etwas Unlesbarem: %w", err)
		}
		if n == 0 || offset+n >= body.Count {
			return nil
		}
	}
	return errors.New("NetBox: zu viele Einträge")
}

func (c *Client) list(ctx context.Context, kind, path string, out *[]Entry) error {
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
func (c *Client) cards(ctx context.Context, owners, path string, index map[int]*Entry) error {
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

func (c *Client) get(ctx context.Context, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Token "+c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("NetBox antwortet nicht: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return errors.New("NetBox lehnt das Token ab")
	default:
		return fmt.Errorf("NetBox antwortet mit %s", resp.Status)
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 32<<20)).Decode(dst); err != nil {
		return fmt.Errorf("NetBox antwortet mit etwas Unlesbarem: %w", err)
	}
	return nil
}
