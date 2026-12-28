package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hobbyquaker/phonehome/internal/httpx"
	"github.com/hobbyquaker/phonehome/internal/ingest"
	"github.com/hobbyquaker/phonehome/internal/lang"
	"github.com/hobbyquaker/phonehome/internal/rules"
	"github.com/hobbyquaker/phonehome/internal/store"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// span is a range of time on the page: some slots of one of the tables.
type span struct {
	key         string
	table       string
	first, last int64
	width       int64 // of the slots, in the table "covered"
	per         int64 // slots in one bar
}

func (a *API) span(r *http.Request) (span, error) {
	now := a.now()
	day, hour := a.store.Day(now), now.Unix()/3600
	switch k := r.URL.Query().Get("range"); k {
	case "24h":
		return span{k, "sums60", hour - 23, hour, 60, 1}, nil
	case "", "7d":
		return span{"7d", "sumsday", day - 6, day, 1440, 1}, nil
	case "30d":
		return span{k, "sumsday", day - 29, day, 1440, 1}, nil
	case "1y":
		return span{k, "sumsday", day - 7*52 + 1, day, 1440, 7}, nil
	default:
		return span{}, httpx.BadRequest("Diesen Zeitraum gibt es nicht.")
	}
}

func (a *API) slotStart(s span, slot int64) time.Time {
	if s.width == 60 {
		return time.Unix(slot*3600, 0)
	}
	return a.store.DayStart(slot)
}

// covered is the share of the time since the first report in which something was counted.
func (a *API) covered(ctx context.Context, s span) (float64, error) {
	var sec int64
	if err := a.store.DB().QueryRowContext(ctx, `SELECT coalesce(sum(seconds), 0) FROM covered WHERE width = ? AND slot BETWEEN ? AND ?`, s.width, s.first, s.last).Scan(&sec); err != nil {
		return 0, err
	}
	whole := a.now().Sub(a.slotStart(s, s.first)).Seconds()
	return min(1, float64(sec)/max(whole, 1)), nil
}

type deviceJSON struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	NameFrom  string    `json:"name_from"`
	OwnName   string    `json:"own_name"`
	Kind      string    `json:"kind"`
	Auto      bool      `json:"auto"`
	KindBy    string    `json:"kind_by"`
	Vendor    string    `json:"vendor"`
	Model     string    `json:"model"`
	Level     string    `json:"level"`
	MAC       string    `json:"mac"`
	Random    bool      `json:"random"`
	IP        string    `json:"ip"`
	Net       string    `json:"net"`
	Role      string    `json:"role"`
	Link      string    `json:"link"`
	Hardware  string    `json:"hardware"`
	Location  string    `json:"location"`
	DNS       string    `json:"dns"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	Up        int64     `json:"up"`
	Down      int64     `json:"down"`
	UsualUp   *int64    `json:"usual_up"`
}

func describe(l lang.Code, x *ingest.Info) *deviceJSON {
	return &deviceJSON{ID: x.ID, Name: x.TitleIn(l), NameFrom: x.From, OwnName: x.Name, Kind: x.Kind, Auto: x.Auto, KindBy: x.KindBy, Vendor: x.Vendor, Model: x.Model, Level: x.Level.String(), MAC: x.MAC, Random: x.Random,
		IP: x.IP, Net: x.Net, Role: x.Role, Link: x.Link, Hardware: x.Hardware, Location: x.Location, DNS: x.DNS, FirstSeen: time.Unix(x.FirstSeen, 0).UTC(), LastSeen: time.Unix(x.LastSeen, 0).UTC()}
}

type destJSON struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Resolver bool   `json:"resolver"`
}

func (a *API) dests(ctx context.Context, l lang.Code) (map[int64]*destJSON, error) {
	rows, err := a.store.DB().QueryContext(ctx, `SELECT id, kind, name, resolver FROM dests`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*destJSON{}
	for rows.Next() {
		var d destJSON
		if err := rows.Scan(&d.ID, &d.Kind, &d.Name, &d.Resolver); err != nil {
			return nil, err
		}
		d.Name = l.Dest(d.Name)
		out[d.ID] = &d
	}
	return out, rows.Err()
}

type flowJSON struct {
	Device int64 `json:"device"`
	Dest   int64 `json:"dest"`
	Up     int64 `json:"up"`
	Down   int64 `json:"down"`
	Conns  int64 `json:"conns"`
}

func (a *API) flows(ctx context.Context, s span, where string, args ...any) ([]flowJSON, error) {
	rows, err := a.store.DB().QueryContext(ctx, `SELECT device, dest, sum(up), sum(down), sum(conns) FROM `+s.table+` WHERE slot BETWEEN ? AND ? `+where+` GROUP BY device, dest`,
		append([]any{s.first, s.last}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []flowJSON{}
	for rows.Next() {
		var f flowJSON
		if err := rows.Scan(&f.Device, &f.Dest, &f.Up, &f.Down, &f.Conns); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// windows returns the sums of the up to eight ranges before the current one, per device. Only ranges that lie wholly
// after the first report count; fewer than three say nothing about what is usual.
func (a *API) windows(ctx context.Context, s span) (map[int64][][2]int64, int, error) {
	days := int64(1)
	if s.width == 1440 {
		days = s.last - s.first + 1
	}
	today := a.store.Day(a.now())
	var first *int64
	if err := a.store.DB().QueryRowContext(ctx, `SELECT min(slot) FROM sumsday`).Scan(&first); err != nil || first == nil {
		return nil, 0, err
	}
	// The first day is not a whole one. For a range up to today, today is not whole either: compare with whole ranges.
	n := min(8, (today-1-*first)/days)
	if n < 3 {
		return nil, 0, nil
	}
	rows, err := a.store.DB().QueryContext(ctx, `SELECT device, (?1 - slot) / ?2, sum(up), sum(down) FROM sumsday WHERE slot > ?1 - ?2 * ?3 AND slot <= ?1 GROUP BY 1, 2`, today-1, days, n)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := map[int64][][2]int64{}
	for rows.Next() {
		var dev, w, up, down int64
		if err := rows.Scan(&dev, &w, &up, &down); err != nil {
			return nil, 0, err
		}
		if out[dev] == nil {
			out[dev] = make([][2]int64, n)
		}
		out[dev][w] = [2]int64{up, down}
	}
	return out, int(n), rows.Err()
}

func quantile(v []int64, q float64) int64 { return v[int(q*float64(len(v)-1)+0.5)] }

type rangeJSON struct {
	Up   [2]int64 `json:"up"`
	Down [2]int64 `json:"down"`
}

// hidden reads the kinds of devices the overview is asked to leave out: hide=phone,computer.
func hidden(r *http.Request) (map[string]bool, error) {
	out := map[string]bool{}
	for _, k := range strings.Split(r.URL.Query().Get("hide"), ",") {
		if k == "" {
			continue
		}
		if !store.KnownKind(k) {
			return nil, httpx.BadRequest("unknown kind in hide")
		}
		out[k] = true
	}
	return out, nil
}

func (a *API) handleOverview(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	s, err := a.span(r)
	if err != nil {
		return err
	}
	hide, err := hidden(r)
	if err != nil {
		return err
	}
	dests, err := a.dests(ctx, lang.Of(r))
	if err != nil {
		return err
	}
	flows, err := a.flows(ctx, s, "")
	if err != nil {
		return err
	}
	windows, n, err := a.windows(ctx, s)
	if err != nil {
		return err
	}
	covered, err := a.covered(ctx, s)
	if err != nil {
		return err
	}
	out := struct {
		Range   string               `json:"range"`
		From    time.Time            `json:"from"`
		Covered float64              `json:"covered"`
		Devices []*deviceJSON        `json:"devices"`
		Dests   map[string]*destJSON `json:"dests"`
		Flows   []flowJSON           `json:"flows"` // of devices with details
		Usual   *rangeJSON           `json:"usual"`
		Totals  map[string][2]int64  `json:"totals"` // per kind, of devices without details
		Kinds   map[string]int       `json:"kinds"`  // devices per kind, the hidden ones too
	}{s.key, a.slotStart(s, s.first).UTC(), covered, []*deviceJSON{}, map[string]*destJSON{}, []flowJSON{}, nil, map[string][2]int64{}, map[string]int{}}
	index := map[int64]*deviceJSON{}
	details := map[int64]bool{}
	list := a.ingest.Devices()
	for i := range list {
		x := &list[i]
		d := describe(lang.Of(r), x)
		out.Kinds[d.Kind]++
		if hide[d.Kind] {
			continue // from everything: tables, sums and what is usual
		}
		index[x.ID], details[x.ID] = d, x.Level == wire.Services
		if past := windows[x.ID]; len(past) > 0 {
			ups := make([]int64, 0, n)
			for _, p := range past {
				ups = append(ups, p[0])
			}
			slices.Sort(ups)
			m := quantile(ups, .5)
			d.UsualUp = &m
		}
		if details[x.ID] {
			out.Devices = append(out.Devices, d)
		}
	}
	for _, f := range flows {
		d := index[f.Device]
		if d == nil {
			continue
		}
		d.Up, d.Down = d.Up+f.Up, d.Down+f.Down
		if !details[f.Device] {
			t := out.Totals[d.Kind]
			out.Totals[d.Kind] = [2]int64{t[0] + f.Up, t[1] + f.Down}
			continue
		}
		out.Flows = append(out.Flows, f)
		out.Dests[strconv.FormatInt(f.Dest, 10)] = dests[f.Dest]
	}
	if n >= 3 {
		sums := [2][]int64{make([]int64, n), make([]int64, n)}
		for dev, past := range windows {
			if details[dev] {
				for i, p := range past {
					sums[0][i], sums[1][i] = sums[0][i]+p[0], sums[1][i]+p[1]
				}
			}
		}
		slices.Sort(sums[0])
		slices.Sort(sums[1])
		out.Usual = &rangeJSON{[2]int64{quantile(sums[0], .25), quantile(sums[0], .75)}, [2]int64{quantile(sums[1], .25), quantile(sums[1], .75)}}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (a *API) handleDevices(w http.ResponseWriter, r *http.Request) error {
	s, err := a.span(r)
	if err != nil {
		return err
	}
	flows, err := a.flows(r.Context(), s, "")
	if err != nil {
		return err
	}
	out, index := []*deviceJSON{}, map[int64]*deviceJSON{}
	list := a.ingest.Devices()
	for i := range list {
		d := describe(lang.Of(r), &list[i])
		index[d.ID] = d
		out = append(out, d)
	}
	for _, f := range flows {
		if d := index[f.Device]; d != nil {
			d.Up, d.Down = d.Up+f.Up, d.Down+f.Down
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"range": s.key, "devices": out})
	return nil
}

func id(r *http.Request) (int64, error) {
	n, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, store.ErrNotFound
	}
	return n, nil
}

func (a *API) device(r *http.Request) (*ingest.Info, error) {
	n, err := id(r)
	if err != nil {
		return nil, err
	}
	list := a.ingest.Devices()
	i := slices.IndexFunc(list, func(x ingest.Info) bool { return x.ID == n })
	if i < 0 {
		return nil, store.ErrNotFound
	}
	return &list[i], nil
}

type contactJSON struct {
	destJSON
	By        string    `json:"by"`
	Operators []string  `json:"operators"`
	Countries []string  `json:"countries"`
	FirstSeen time.Time `json:"first_seen"`
	Up        int64     `json:"up"`
	Down      int64     `json:"down"`
	Conns     int64     `json:"conns"`
	Hosts     int       `json:"hosts"`
}

type seriesJSON struct {
	Dest int64   `json:"dest"`
	Up   []int64 `json:"up"`
	Down []int64 `json:"down"`
}

func (a *API) handleDevice(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	x, err := a.device(r)
	if err != nil {
		return err
	}
	s, err := a.span(r)
	if err != nil {
		return err
	}
	dests, err := a.dests(ctx, lang.Of(r))
	if err != nil {
		return err
	}
	d := describe(lang.Of(r), x)
	n := int((s.last-s.first)/s.per) + 1
	starts, share := make([]time.Time, n), make([]float64, n)
	for i := range starts {
		starts[i] = a.slotStart(s, s.first+int64(i)*s.per).UTC()
	}
	rows, err := a.store.DB().QueryContext(ctx, `SELECT (slot - ?) / ?, sum(seconds) FROM covered WHERE width = ? AND slot BETWEEN ? AND ? GROUP BY 1`, s.first, s.per, s.width, s.first, s.last)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var i, sec int64
		if err := rows.Scan(&i, &sec); err != nil {
			return err
		}
		end := a.now()
		if int(i)+1 < n {
			end = starts[i+1]
		}
		share[i] = min(1, float64(sec)/max(1, end.Sub(starts[i]).Seconds()))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	series, list := map[int64]*seriesJSON{}, map[int64]*contactJSON{}
	rows, err = a.store.DB().QueryContext(ctx, `SELECT (slot - ?1) / ?2, dest, sum(up), sum(down), sum(conns) FROM `+s.table+` WHERE slot BETWEEN ?1 AND ?3 AND device = ?4 GROUP BY 1, 2`, s.first, s.per, s.last, x.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var i, dest, up, down, conns int64
		if err := rows.Scan(&i, &dest, &up, &down, &conns); err != nil {
			return err
		}
		if series[dest] == nil {
			series[dest] = &seriesJSON{dest, make([]int64, n), make([]int64, n)}
			list[dest] = &contactJSON{destJSON: *dests[dest], Operators: []string{}, Countries: []string{}}
		}
		series[dest].Up[i], series[dest].Down[i] = up, down
		c := list[dest]
		c.Up, c.Down, c.Conns = c.Up+up, c.Down+down, c.Conns+conns
		d.Up, d.Down = d.Up+up, d.Down+down
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = a.store.DB().QueryContext(ctx, `SELECT dest, country, by, operator, first_seen FROM contacts WHERE device = ? ORDER BY first_seen`, x.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var dest, first int64
		var country, by, operator string
		if err := rows.Scan(&dest, &country, &by, &operator, &first); err != nil {
			return err
		}
		c := list[dest]
		if c == nil {
			continue
		}
		if c.By = by; c.FirstSeen.IsZero() {
			c.FirstSeen = time.Unix(first, 0).UTC()
		}
		if country != "" && !slices.Contains(c.Countries, country) {
			c.Countries = append(c.Countries, country)
		}
		operator = lang.Of(r).Dest(operator)
		if operator != "" && operator != c.Name && !slices.Contains(c.Operators, operator) {
			c.Operators = append(c.Operators, operator)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	from := a.hostsFrom(s)
	rows, err = a.store.DB().QueryContext(ctx, `SELECT dest, count(DISTINCT host) FROM hosts WHERE slot >= ? AND device = ? GROUP BY dest`, from, x.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var dest int64
		var k int
		if err := rows.Scan(&dest, &k); err != nil {
			return err
		}
		if list[dest] != nil {
			list[dest].Hosts = k
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	unnamed, err := a.unnamed(ctx, x.ID)
	if err != nil {
		return err
	}
	out := struct {
		Range   string         `json:"range"`
		Device  *deviceJSON    `json:"device"`
		Starts  []time.Time    `json:"starts"`
		Covered []float64      `json:"covered"`
		Series  []*seriesJSON  `json:"series"`
		Dests   []*contactJSON `json:"dests"`
		Unnamed []unnamedJSON  `json:"unnamed"`
	}{s.key, d, starts, share, []*seriesJSON{}, []*contactJSON{}, unnamed}
	for k, c := range list {
		out.Dests = append(out.Dests, c)
		out.Series = append(out.Series, series[k])
	}
	slices.SortFunc(out.Dests, func(a, b *contactJSON) int {
		return cmp.Or(cmp.Compare(b.Up+b.Down, a.Up+a.Down), cmp.Compare(a.ID, b.ID))
	})
	slices.SortFunc(out.Series, func(a, b *seriesJSON) int { return cmp.Compare(a.Dest, b.Dest) })
	httpx.WriteJSON(w, http.StatusOK, out)
	return nil
}

type unnamedJSON struct {
	Net   string    `json:"net"`
	Class string    `json:"class"`
	Host  string    `json:"host"`
	Up    int64     `json:"up"`
	Down  int64     `json:"down"`
	Last  time.Time `json:"last_seen"`
}

func (a *API) unnamed(ctx context.Context, device int64) ([]unnamedJSON, error) {
	rows, err := a.store.DB().QueryContext(ctx, `SELECT net, class, host, up, down, last_seen FROM unnamed WHERE device = ? ORDER BY up + down DESC LIMIT 50`, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []unnamedJSON{}
	for rows.Next() {
		var u unnamedJSON
		var last int64
		if err := rows.Scan(&u.Net, &u.Class, &u.Host, &u.Up, &u.Down, &last); err != nil {
			return nil, err
		}
		u.Last = time.Unix(last, 0).UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

// hostsFrom: host names are per day and are kept for a shorter time than the sums.
func (a *API) hostsFrom(s span) int64 {
	today := a.store.Day(a.now())
	first := today - int64(a.cfg.HostDays) + 1
	if s.width == 60 {
		return max(first, today-1)
	}
	return max(first, s.first)
}

// handleHosts lists the host names behind a destination, of one device or of all.
func (a *API) handleHosts(w http.ResponseWriter, r *http.Request) error {
	s, err := a.span(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	dest, err1 := strconv.ParseInt(q.Get("dest"), 10, 64)
	device, err2 := strconv.ParseInt(cmp.Or(q.Get("device"), "0"), 10, 64)
	if err1 != nil || err2 != nil {
		return httpx.BadRequest("Es fehlt das Ziel.")
	}
	from := a.hostsFrom(s)
	rows, err := a.store.DB().QueryContext(r.Context(), `SELECT n.name, sum(h.up), sum(h.down), max(h.slot), count(DISTINCT h.device) FROM hosts h JOIN hostnames n ON n.id = h.host
		WHERE h.slot >= ?1 AND h.dest = ?2 AND (?3 = 0 OR h.device = ?3) GROUP BY n.id ORDER BY sum(h.up) + sum(h.down) DESC LIMIT 300`, from, dest, device)
	if err != nil {
		return err
	}
	defer rows.Close()
	type hostJSON struct {
		Names   []string  `json:"names"` // empty: further ones; several: one of these
		Up      int64     `json:"up"`
		Down    int64     `json:"down"`
		Last    time.Time `json:"last"`
		Devices int       `json:"devices"`
	}
	out := []hostJSON{}
	for rows.Next() {
		var h hostJSON
		var name string
		var slot int64
		if err := rows.Scan(&name, &h.Up, &h.Down, &slot, &h.Devices); err != nil {
			return err
		}
		h.Names, h.Last = []string{}, a.store.DayStart(slot).UTC()
		if name != "" {
			h.Names = strings.Split(name, "|")
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// What the names do not explain: traffic without a DNS answer that was seen.
	var up, down int64
	if err := a.store.DB().QueryRowContext(r.Context(), `SELECT coalesce(sum(up), 0), coalesce(sum(down), 0) FROM sumsday WHERE slot >= ?1 AND dest = ?2 AND (?3 = 0 OR device = ?3)`, from, dest, device).Scan(&up, &down); err != nil {
		return err
	}
	for _, h := range out {
		up, down = up-h.Up, down-h.Down
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"hosts": out, "from": a.store.DayStart(from).UTC(), "rest": map[string]int64{"up": max(0, up), "down": max(0, down)}, "days": a.cfg.HostDays})
	return nil
}

func (a *API) handleDest(w http.ResponseWriter, r *http.Request) error {
	n, err := id(r)
	if err != nil {
		return err
	}
	s, err := a.span(r)
	if err != nil {
		return err
	}
	dests, err := a.dests(r.Context(), lang.Of(r))
	if err != nil {
		return err
	}
	if dests[n] == nil || dests[n].Kind == rules.Total {
		return store.ErrNotFound
	}
	flows, err := a.flows(r.Context(), s, "AND dest = ?", n)
	if err != nil {
		return err
	}
	list, out := a.ingest.Devices(), []*deviceJSON{}
	for i := range list {
		for _, f := range flows {
			if f.Device == list[i].ID {
				d := describe(lang.Of(r), &list[i])
				d.Up, d.Down = f.Up, f.Down
				out = append(out, d)
			}
		}
	}
	slices.SortFunc(out, func(a, b *deviceJSON) int { return cmp.Compare(b.Up+b.Down, a.Up+a.Down) })
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"range": s.key, "dest": dests[n], "devices": out})
	return nil
}
