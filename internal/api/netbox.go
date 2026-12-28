package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/hobbyquaker/phonehome/internal/httpx"
	"github.com/hobbyquaker/phonehome/internal/lang"
	"github.com/hobbyquaker/phonehome/internal/netbox"
	"github.com/hobbyquaker/phonehome/internal/store"
)

type roleJSON struct {
	Role    string `json:"role"`
	Kind    string `json:"kind"` // empty: the role says nothing
	Entries int    `json:"entries"`
}

type netboxJSON struct {
	netbox.Public
	Fixed      bool       `json:"fixed"` // set on the server, not here
	FixedRoles bool       `json:"fixed_roles"`
	Roles      []roleJSON `json:"roles"`
	Entries    int        `json:"entries"`
	At         *time.Time `json:"at"`
	Error      string     `json:"error"`
}

func (a *API) netboxJSON(l lang.Code) netboxJSON {
	entries, at, err := a.netbox.Entries()
	out := netboxJSON{Public: a.netbox.Connection(), Fixed: a.netbox.FixedConnection, FixedRoles: a.netbox.FixedRoles, Roles: []roleJSON{}, Entries: len(entries)}
	if !at.IsZero() {
		out.At = &at
	}
	if err != nil {
		out.Error = l.Err(err)
	}
	index, kinds := map[string]int{}, a.netbox.Roles()
	for _, e := range entries {
		k := strings.ToLower(e.Role)
		if k == "" {
			continue
		}
		if _, ok := index[k]; !ok {
			index[k] = len(out.Roles)
			out.Roles = append(out.Roles, roleJSON{Role: e.Role, Kind: kinds[k]})
		}
		out.Roles[index[k]].Entries++
	}
	for k, kind := range kinds { // roles NetBox no longer has, or has not told yet
		if _, ok := index[k]; !ok {
			out.Roles = append(out.Roles, roleJSON{Role: k, Kind: kind})
		}
	}
	slices.SortFunc(out.Roles, func(a, b roleJSON) int { return cmp.Compare(strings.ToLower(a.Role), strings.ToLower(b.Role)) })
	return out
}

type netboxInput struct {
	netbox.Connection
	// Confirm: details of devices may be deleted by this.
	Confirm bool `json:"confirm"`
}

var errFixed = &httpx.Error{Status: http.StatusConflict, Code: httpx.CodeConflict, Message: "NetBox ist auf dem Server eingestellt (PH_NETBOX_URL) und lässt sich hier nicht ändern."}

// tryNetbox reads the whole NetBox over the connection somebody typed in. Only one that works can be stored.
func (a *API) tryNetbox(w http.ResponseWriter, r *http.Request) (netboxInput, []netbox.Entry, error) {
	var in netboxInput
	if a.netbox.FixedConnection {
		return in, nil, errFixed
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return in, nil, err
	}
	var err error
	if in.Connection, err = a.netbox.Check(in.Connection); err != nil {
		var f *netbox.Field
		if errors.As(err, &f) {
			return in, nil, httpx.Invalid(f.Name, f.Text)
		}
		return in, nil, err
	}
	entries, err := netbox.Try(r.Context(), in.Connection)
	if err != nil {
		var e *lang.Error
		if !errors.As(err, &e) {
			return in, nil, err
		}
		out := &httpx.Error{Status: http.StatusBadGateway, Code: "netbox", Message: e.Sentence(lang.Of(r)) + "."}
		if e.Cause != nil {
			out.Detail = e.Cause.Error()
		}
		return in, nil, out
	}
	return in, entries, nil
}

// deletes asks before details of devices are deleted because NetBox no longer says what they are.
func (a *API) deletes(confirmed bool, entries []netbox.Entry, roles map[string]string) error {
	if n := a.ingest.Loses(entries, roles); n > 0 && !confirmed {
		return httpx.Loses("Danach werden weniger Einzelheiten gespeichert, betroffene Geräte: %d. Ihre bisherigen Ziele und Namen werden dann endgültig gelöscht.", n)
	}
	return nil
}

func (a *API) renewed(ctx context.Context, w http.ResponseWriter) error {
	if err := a.ingest.Renew(ctx); err != nil {
		return err
	}
	a.hub.Send("data")
	httpx.NoContent(w)
	return nil
}

func (a *API) handleTestNetbox(w http.ResponseWriter, r *http.Request) error {
	_, entries, err := a.tryNetbox(w, r)
	if err != nil {
		return err
	}
	vms := 0
	for _, e := range entries {
		if e.Kind == "vm" {
			vms++
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"devices": len(entries) - vms, "vms": vms})
	return nil
}

func (a *API) handlePutNetbox(w http.ResponseWriter, r *http.Request) error {
	in, entries, err := a.tryNetbox(w, r)
	if err != nil {
		return err
	}
	if err := a.deletes(in.Confirm, entries, a.netbox.Roles()); err != nil {
		return err
	}
	old := a.netbox.Stored()
	if err := a.audit.Write("netbox", user(r), map[string]any{"url": in.URL, "new_token": in.Token != old.Token, "ca": in.CA != ""}); err != nil {
		return err
	}
	in.On = true
	if err := a.netbox.Use(r.Context(), in.Connection, entries); err != nil {
		return err
	}
	return a.renewed(r.Context(), w)
}

func (a *API) handleNetboxOff(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Forget  bool `json:"forget"` // address and token too
		Confirm bool `json:"confirm"`
	}
	if a.netbox.FixedConnection {
		return errFixed
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if err := a.deletes(in.Confirm, nil, a.netbox.Roles()); err != nil {
		return err
	}
	if err := a.audit.Write("netbox_off", user(r), map[string]any{"forget": in.Forget}); err != nil {
		return err
	}
	if err := a.netbox.Off(r.Context(), in.Forget); err != nil {
		return err
	}
	return a.renewed(r.Context(), w)
}

func (a *API) handlePutRoles(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Roles   map[string]string `json:"roles"` // name → kind; an empty kind takes it out
		Confirm bool              `json:"confirm"`
	}
	if a.netbox.FixedRoles {
		return &httpx.Error{Status: http.StatusConflict, Code: httpx.CodeConflict, Message: "Die Rollen sind auf dem Server eingestellt (PH_ROLE_KINDS) und lassen sich hier nicht ändern."}
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	roles := a.netbox.Roles()
	for role, kind := range in.Roles {
		if role = strings.ToLower(strings.TrimSpace(role)); role == "" || len(role) > 200 || len(roles) > 500 {
			return httpx.BadRequest("a role without a name, or too many")
		}
		if kind == "" {
			delete(roles, role)
		} else if !store.KnownKind(kind) {
			return httpx.Invalid("roles", "Diese Kategorie gibt es nicht.")
		} else {
			roles[role] = kind
		}
	}
	entries, _, _ := a.netbox.Entries()
	if err := a.deletes(in.Confirm, entries, roles); err != nil {
		return err
	}
	if err := a.audit.Write("netbox_roles", user(r), map[string]any{"roles": in.Roles}); err != nil {
		return err
	}
	if err := a.netbox.SetRoles(r.Context(), roles); err != nil {
		return err
	}
	return a.renewed(r.Context(), w)
}
