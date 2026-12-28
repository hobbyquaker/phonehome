package api

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hobbyquaker/phonehome/internal/httpx"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// maxRead is how many destinations one answer names; the rest is only in the total.
const maxRead = 30

type amount struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

type readDest struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // service, operator, unknown, or total: everything of devices without details
	amount
	Hour amount `json:"hour"`
}

type readDevice struct {
	Name  string     `json:"name"` // the word from PH_READ_DEVICES, never the name or address of the device
	Dests []readDest `json:"dests"`
}

// readBusy is a device with traffic in the slot, for PH_READ_ALL.
type readBusy struct {
	MAC  string `json:"mac"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	amount
	Dests []readDest `json:"dests"` // empty for what is recorded without details, and for phones and computers in any case
}

// handleRead is for dashboards: what flowed to and from each destination in the last complete five minutes, for the
// whole house. Of single devices it tells only those somebody has listed in PH_READ_DEVICES, or with PH_READ_ALL how much each one moved. It has a key of its own that opens nothing else.
func (a *API) handleRead(w http.ResponseWriter, r *http.Request) {
	if a.cfg.ReadToken == "" {
		http.NotFound(w, r)
		return
	}
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !bearer || subtle.ConstantTimeCompare([]byte(token), []byte(a.cfg.ReadToken)) != 1 {
		a.refused("a reader with a wrong token was refused", r)
		httpx.WriteError(w, r, httpx.Unauthorized())
		return
	}
	if base, _ := url.Parse(a.cfg.BaseURL); !a.cfg.Dev && !strings.EqualFold(r.Host, base.Host) {
		http.Error(w, "wrong name", http.StatusMisdirectedRequest)
		return
	}
	// nothing counted must not look like nothing sent
	if word := a.feederWord(); word != "ok" {
		http.Error(w, "feeder: "+word, http.StatusServiceUnavailable)
		return
	}
	// a report belongs to the slot of its middle and arrives a little after its end
	slot := (a.now().Unix()-90)/300 - 1
	out := struct {
		From    time.Time    `json:"from"`
		Seconds int          `json:"seconds"`
		Total   amount       `json:"total"`
		Dests   []readDest   `json:"dests"` // the largest of the last hour first
		Devices []readDevice `json:"devices"`
		Busy    []readBusy   `json:"busy,omitempty"`
	}{From: time.Unix(slot*300, 0).UTC(), Seconds: 300, Devices: []readDevice{}}
	var err error
	if out.Dests, out.Total, err = a.readDests(r.Context(), slot, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	moved := map[int64]amount{}
	if a.cfg.ReadAll {
		if moved, err = a.readMoved(r.Context(), slot); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	for _, x := range a.ingest.Devices() {
		if sum, ok := moved[x.ID]; ok {
			b := readBusy{x.MAC, x.TitleIn(a.msgs.Lang()), x.Kind, sum, []readDest{}}
			// a phone or computer may be recorded with details for the page of its owner; that is not for everyone who sees a dashboard
			if x.Level == wire.Services && x.Kind != "phone" && x.Kind != "computer" {
				if b.Dests, _, err = a.readDests(r.Context(), slot, x.ID); err != nil {
					httpx.WriteError(w, r, err)
					return
				}
			}
			out.Busy = append(out.Busy, b)
		}
		name := a.cfg.ReadDevices[x.MAC]
		if name == "" || x.Level != wire.Services {
			continue // one without details has none to tell, listed or not
		}
		dests, _, err := a.readDests(r.Context(), slot, x.ID)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		out.Devices = append(out.Devices, readDevice{name, dests})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// readMoved is what each device sent and received in a slot.
func (a *API) readMoved(ctx context.Context, slot int64) (map[int64]amount, error) {
	rows, err := a.store.DB().QueryContext(ctx, `SELECT device, sum(up), sum(down) FROM sums5 WHERE slot = ? GROUP BY device HAVING sum(up) + sum(down) > 0`, slot)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]amount{}
	for rows.Next() {
		var id int64
		var sum amount
		if err := rows.Scan(&id, &sum.Up, &sum.Down); err != nil {
			return nil, err
		}
		out[id] = sum
	}
	return out, rows.Err()
}

// readDests adds up a slot and the hour that ends with it, for one device or (0) for all.
func (a *API) readDests(ctx context.Context, slot, device int64) ([]readDest, amount, error) {
	list, total := []readDest{}, amount{}
	rows, err := a.store.DB().QueryContext(ctx, `SELECT d.name, d.kind,
			sum(CASE WHEN s.slot = ?1 THEN s.up ELSE 0 END), sum(CASE WHEN s.slot = ?1 THEN s.down ELSE 0 END), sum(s.up), sum(s.down)
		FROM sums5 s JOIN dests d ON d.id = s.dest WHERE s.slot BETWEEN ?1 - 11 AND ?1 AND (?2 = 0 OR s.device = ?2)
		GROUP BY d.id ORDER BY sum(s.up) + sum(s.down) DESC, d.id`, slot, device)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()
	for rows.Next() {
		var d readDest
		if err := rows.Scan(&d.Name, &d.Kind, &d.Up, &d.Down, &d.Hour.Up, &d.Hour.Down); err != nil {
			return nil, total, err
		}
		d.Name = a.msgs.Lang().Dest(d.Name)
		total.Up, total.Down = total.Up+d.Up, total.Down+d.Down
		if len(list) < maxRead {
			list = append(list, d)
		}
	}
	return list, total, rows.Err()
}

// refused notes a wrong token, at most once a minute.
func (a *API) refused(what string, r *http.Request) {
	a.refusedMu.Lock()
	defer a.refusedMu.Unlock()
	if now := time.Now(); now.Sub(a.refusedAt) > time.Minute {
		a.refusedAt = now
		a.log.Warn(what, "from", r.Header.Get("X-Forwarded-For"))
	}
}
