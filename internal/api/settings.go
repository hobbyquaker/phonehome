package api

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hobbyquaker/phonehome/internal/auth"
	"github.com/hobbyquaker/phonehome/internal/httpx"
	"github.com/hobbyquaker/phonehome/internal/ingest"
	"github.com/hobbyquaker/phonehome/internal/lang"
	"github.com/hobbyquaker/phonehome/internal/store"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

type feederJSON struct {
	State  string      `json:"state"`
	At     *time.Time  `json:"at"`
	Clock  bool        `json:"clock"`
	Status wire.Status `json:"status"`
}

func (a *API) feeder() feederJSON {
	f, _ := a.ingest.Status()
	out := feederJSON{State: a.feederWord(), Clock: f.Clock, Status: f.Status}
	if f.At != 0 {
		t := time.Unix(f.At, 0).UTC()
		out.At = &t
	}
	return out
}

func (a *API) handleState(w http.ResponseWriter, r *http.Request) error {
	var open int
	if err := a.store.DB().QueryRowContext(r.Context(), `SELECT count(*) FROM events WHERE state = 'open'`).Scan(&open); err != nil {
		return err
	}
	_, until := a.ingest.Status()
	var learning *time.Time
	if until != 0 {
		t := time.Unix(until, 0).UTC()
		learning = &t
	}
	who := *auth.User(r.Context())
	if a.cfg.Dev {
		who.Name = lang.Of(r).T(who.Name)
	}
	things := 0
	for _, x := range a.ingest.Devices() {
		if x.Level == wire.Services {
			things++
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": who, "dev": a.cfg.Dev, "version": a.cfg.Version, "feeder": a.feeder(),
		"open_events": open, "learning_until": learning, "learning": until == 0 || a.now().Unix() < until, "things": things})
	return nil
}

func (a *API) handlePutDevice(w http.ResponseWriter, r *http.Request) error {
	x, err := a.device(r)
	if err != nil {
		return err
	}
	var in struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(in.Name) > 60 || strings.ContainsFunc(in.Name, func(r rune) bool { return r < ' ' }) {
		return httpx.Invalid("name", "Der Name darf höchstens 60 Zeichen haben.")
	}
	if in.Kind != "" && !store.KnownKind(in.Kind) {
		return httpx.Invalid("kind", "Diese Kategorie gibt es nicht.")
	}
	if err := a.ingest.SetDevice(r.Context(), x.ID, in.Name, in.Kind); err != nil {
		return err
	}
	if err := a.audit.Write("device", user(r), map[string]any{"device": x.ID, "kind": in.Kind}); err != nil {
		return err
	}
	a.hub.Send("data")
	httpx.NoContent(w)
	return nil
}

func (a *API) handleDeleteDevice(w http.ResponseWriter, r *http.Request) error {
	x, err := a.device(r)
	if err != nil {
		return err
	}
	if err := a.audit.Write("device_forgotten", user(r), map[string]any{"device": x.ID}); err != nil {
		return err
	}
	if err := a.ingest.Forget(r.Context(), x.ID); err != nil {
		return err
	}
	a.hub.Send("data")
	httpx.NoContent(w)
	return nil
}

func (a *API) handleFindings(w http.ResponseWriter, r *http.Request) error {
	list, err := a.ingest.Events(r.Context(), a.now().AddDate(0, 0, -90).Unix(), 300)
	if err != nil {
		return err
	}
	devices := map[int64]*deviceJSON{}
	all := a.ingest.Devices()
	for i := range all {
		devices[all[i].ID] = describe(lang.Of(r), &all[i])
	}
	type eventJSON struct {
		ID       int64          `json:"id"`
		Rule     string         `json:"rule"`
		Device   *deviceJSON    `json:"device"`
		At       time.Time      `json:"at"`
		Last     time.Time      `json:"last"`
		OK       bool           `json:"ok"`
		Learning bool           `json:"learning"`
		Message  string         `json:"message"`
		Data     ingest.Finding `json:"data"`
	}
	out := []eventJSON{}
	for _, e := range list {
		if devices[e.Device] == nil {
			continue
		}
		out = append(out, eventJSON{e.ID, e.Rule, devices[e.Device], time.Unix(e.At, 0).UTC(), time.Unix(e.Last, 0).UTC(), e.State == "ok", e.Learning, e.Message, e.Data.In(lang.Of(r))})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (a *API) settle(w http.ResponseWriter, r *http.Request, ok bool) error {
	n, err := id(r)
	if err != nil {
		return err
	}
	if err := a.ingest.Settle(r.Context(), n, ok); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (a *API) handleSettings(w http.ResponseWriter, r *http.Request) error {
	levels, ruleSet := a.ingest.Settings()
	type kindJSON struct {
		Kind    string `json:"kind"`
		Level   string `json:"level"`
		Default string `json:"default"`
		Devices int    `json:"devices"`
	}
	count := map[string]int{}
	for _, x := range a.ingest.Devices() {
		count[x.Kind]++
	}
	kinds := []kindJSON{}
	for _, k := range store.Kinds {
		kinds = append(kinds, kindJSON{k.Key, levels[k.Key].String(), k.Level.String(), count[k.Key]})
	}
	size, err := a.store.Size(r.Context())
	if err != nil {
		return err
	}
	networks, at, opErr := a.ops.Status()
	ops := map[string]any{"networks": networks, "at": nil, "configured": a.cfg.OperatorsFile != "", "error": ""}
	if networks > 0 {
		ops["at"] = at.UTC()
	}
	if opErr != nil {
		ops["error"] = opErr.Error()
	}
	channels := []map[string]string{}
	for _, c := range a.msgs.Channels {
		channels = append(channels, map[string]string{"name": c.Name(), "to": c.To()})
	}
	messages, err := a.store.Messages(r.Context(), false, 20)
	if err != nil {
		return err
	}
	access, err := a.access(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"kinds": kinds, "rules": ruleSet, "rule_order": ingest.Rules, "size": size, "max_size": a.cfg.MaxBytes, "host_days": a.cfg.HostDays,
		"operators": ops, "netbox": a.netboxJSON(lang.Of(r)), "access": access, "language": a.msgs.Lang(), "channels": channels, "messages": messages})
	return nil
}

func (a *API) handlePutSettings(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Levels   map[string]string `json:"levels"`
		Rules    *ingest.RuleSet   `json:"rules"`
		Language lang.Code         `json:"language"` // of messages and dashboards
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	levels := map[string]wire.Level{}
	for k, v := range in.Levels {
		l, err := wire.ParseLevel(v)
		if err != nil || !store.KnownKind(k) {
			return httpx.Invalid("levels", "Diese Einstellung gibt es nicht.")
		}
		levels[k] = l
	}
	if in.Language != "" && !lang.Known(in.Language) {
		return httpx.Invalid("language", "Diese Sprache gibt es nicht.")
	}
	if x := in.Rules; x != nil {
		if x.UploadFactor < 2 || x.UploadFactor > 1000 || x.UploadMinMB < 1 || x.UploadMinMB > 1000000 {
			return httpx.Invalid("rules", "Der Faktor muss zwischen 2 und 1000 liegen, die Menge zwischen 1 und 1.000.000 MB.")
		}
		_, old := a.ingest.Settings()
		for k, v := range x.Notify {
			if _, known := old.Notify[k]; !known {
				return httpx.Invalid("rules", "Diese Regel gibt es nicht.")
			}
			old.Notify[k] = v
		}
		x.Notify = old.Notify
	}
	if err := a.audit.Write("settings", user(r), map[string]any{"levels": in.Levels, "rules": in.Rules, "language": in.Language}); err != nil {
		return err
	}
	if in.Language != "" {
		if err := a.msgs.SetLang(r.Context(), in.Language); err != nil {
			return err
		}
	}
	if len(levels) > 0 {
		if err := a.ingest.SetLevels(r.Context(), levels); err != nil {
			return err
		}
	}
	if in.Rules != nil {
		if err := a.ingest.SetRules(r.Context(), *in.Rules); err != nil {
			return err
		}
	}
	a.hub.Send("data")
	httpx.NoContent(w)
	return nil
}

func (a *API) handleEndLearning(w http.ResponseWriter, r *http.Request) error {
	if err := a.audit.Write("learning_ended", user(r), nil); err != nil {
		return err
	}
	if err := a.ingest.EndLearning(r.Context()); err != nil {
		return err
	}
	a.hub.Send("events")
	httpx.NoContent(w)
	return nil
}

func (a *API) handleTestMessage(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Channel string `json:"channel"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if err := a.msgs.Test(r.Context(), in.Channel); err != nil {
		return &httpx.Error{Status: http.StatusBadGateway, Code: "message", Message: "Die Testnachricht wurde nicht angenommen.", Detail: lang.Of(r).Err(err)}
	}
	httpx.NoContent(w)
	return nil
}
