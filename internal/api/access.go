package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/hobbyquaker/phonehome/internal/httpx"
	"github.com/hobbyquaker/phonehome/internal/store"
)

// reader is what somebody with a key for dashboards may see besides the sums of the house.
type reader struct {
	all    bool              // every device with traffic
	listed map[string]string // MAC → word, for the key from the configuration
}

// errNoReader: no key is set up at all.
var errNoReader = errors.New("no token for dashboards")

// reader finds out whose key it is; nil for a wrong one.
func (a *API) reader(ctx context.Context, r *http.Request) (*reader, error) {
	list, err := a.store.ReadTokens(ctx)
	if err != nil {
		return nil, err
	}
	if a.cfg.ReadToken == "" && len(list) == 0 {
		return nil, errNoReader
	}
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !bearer {
		return nil, nil
	}
	if a.cfg.ReadToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(a.cfg.ReadToken)) == 1 {
		a.fileUsed.Store(a.now().Unix())
		return &reader{a.cfg.ReadAll, a.cfg.ReadDevices}, nil
	}
	x := store.FindReadToken(list, token)
	if x == nil {
		return nil, nil
	}
	if err := a.store.ReadTokenUsed(ctx, x, a.now()); err != nil {
		a.log.Warn("last use of a token for dashboards not noted", "err", err) // a full database is no reason to refuse it
	}
	return &reader{all: x.Devices}, nil
}

type accessJSON struct {
	ID      int64      `json:"id"` // 0: from the configuration
	Name    string     `json:"name"`
	Scope   string     `json:"scope"` // dests, devices, or listed: those in PH_READ_DEVICES
	Fixed   bool       `json:"fixed"`
	Created *time.Time `json:"created"`
	Used    *time.Time `json:"used"`
}

func (a *API) access(ctx context.Context) ([]accessJSON, error) {
	some := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		t = t.UTC()
		return &t
	}
	out := []accessJSON{}
	if a.cfg.ReadToken != "" {
		x := accessJSON{Name: "PH_READ_TOKEN_FILE", Scope: "dests", Fixed: true}
		if len(a.cfg.ReadDevices) > 0 {
			x.Scope = "listed"
		}
		if a.cfg.ReadAll {
			x.Scope = "devices"
		}
		if n := a.fileUsed.Load(); n != 0 {
			x.Used = some(time.Unix(n, 0))
		}
		out = append(out, x)
	}
	list, err := a.store.ReadTokens(ctx)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		scope := "dests"
		if x.Devices {
			scope = "devices"
		}
		out = append(out, accessJSON{x.ID, x.Name, scope, false, some(x.Created), some(x.Used)})
	}
	return out, nil
}

func (a *API) handleAddAccess(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return httpx.Invalid("name", "Bitte einen Namen eingeben.")
	}
	if utf8.RuneCountInString(in.Name) > 60 || strings.ContainsFunc(in.Name, func(r rune) bool { return unicode.IsControl(r) }) {
		return httpx.Invalid("name", "Der Name darf höchstens 60 Zeichen haben.")
	}
	if in.Scope != "dests" && in.Scope != "devices" {
		return httpx.BadRequest("scope must be dests or devices")
	}
	token, err := a.store.AddReadToken(r.Context(), in.Name, in.Scope == "devices", a.now())
	switch {
	case errors.Is(err, store.ErrNameTaken):
		return httpx.Invalid("name", "Es gibt schon ein Token mit diesem Namen.")
	case errors.Is(err, store.ErrTooMany):
		return httpx.Conflict("Mehr als %d Token gehen nicht. Lösch zuerst eines, das niemand mehr braucht.", store.MaxReadTokens)
	case err != nil:
		return err
	}
	if err := a.audit.Write("read_token", user(r), map[string]any{"name": in.Name, "scope": in.Scope}); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"token": token})
	return nil
}

func (a *API) handleDeleteAccess(w http.ResponseWriter, r *http.Request) error {
	n, err := id(r)
	if err != nil {
		return err
	}
	name, err := a.store.DeleteReadToken(r.Context(), n)
	if err != nil {
		return err
	}
	if err := a.audit.Write("read_token_deleted", user(r), map[string]any{"name": name}); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}
