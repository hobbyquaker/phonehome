package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hobbyquaker/phonehome/internal/wire"
)

const readToken = "another-token-only-for-the-tests-0123456789"

func (b *bench) read(auth string) (int, string) {
	b.t.Helper()
	r, _ := http.NewRequest(http.MethodGet, b.URL+"/read/v1/destinations", nil)
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

func TestReadIsClosed(t *testing.T) {
	b := setup(t)
	if code, _ := b.read("Bearer "); code != http.StatusNotFound {
		t.Fatalf("without a configured token: %d", code)
	}
	b.api.cfg.ReadToken = readToken
	for _, h := range []string{"", "Bearer ", "Bearer wrong", readToken, "Bearer " + token} {
		if code, _ := b.read(h); code != http.StatusUnauthorized {
			t.Errorf("%q: %d", h, code)
		}
	}
	if code, body := b.read("Bearer " + readToken); code != http.StatusServiceUnavailable || !strings.Contains(body, "never") {
		t.Errorf("no report yet: %d %s", code, body)
	}
	// and the key of the dashboard does not deliver reports
	r, _ := http.NewRequest(http.MethodPost, b.URL+"/feed/v1", strings.NewReader("{}"))
	r.Header.Set("Authorization", "Bearer "+readToken)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("feed with the read token: %d", res.StatusCode)
	}
}

func TestRead(t *testing.T) {
	b := setup(t)
	b.api.cfg.ReadToken = readToken
	if code := b.call("POST", "/feed/v1", report(1), nil); code != http.StatusOK {
		t.Fatal(code)
	}
	now := time.Now()
	b.api.now = func() time.Time { return now }
	slot := (now.Unix()-90)/300 - 1
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := b.st.DB().Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DELETE FROM sums5`)
	exec(`INSERT INTO dests (id, key, kind, name) VALUES (100, 'x', 'operator', 'Films'), (101, 'y', 'service', 'Clock')`)
	for _, x := range [][]int64{{slot, 1, 100, 10, 1000}, {slot, 2, 100, 5, 500}, {slot - 11, 1, 100, 1, 100}, {slot - 12, 1, 100, 7, 7000}, {slot + 1, 1, 100, 9, 9000},
		{slot - 3, 1, 101, 2, 20}, {slot, 2, 1, 30, 300}} {
		exec(`INSERT INTO sums5 (slot, device, dest, up, down, conns) VALUES (?, ?, ?, ?, ?, 1)`, x[0], x[1], x[2], x[3], x[4])
	}
	code, body := b.read("Bearer " + readToken)
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	var got struct {
		From    time.Time
		Seconds int
		Total   amount
		Dests   []readDest
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	want := []readDest{
		{"Films", "operator", amount{15, 1500}, amount{16, 1600}},
		{"Nicht aufgeschlüsselt", "total", amount{30, 300}, amount{30, 300}},
		{"Clock", "service", amount{}, amount{2, 20}},
	}
	if len(got.Dests) != 3 || got.Dests[0] != want[0] || got.Dests[1] != want[1] || got.Dests[2] != want[2] {
		t.Errorf("got %+v", got.Dests)
	}
	if got.Total != (amount{45, 1800}) || got.Seconds != 300 || got.From.Unix() != slot*300 {
		t.Errorf("got %+v", got)
	}
	for _, name := range []string{"tv", "phone", "00:00:5e"} {
		if strings.Contains(body, name) {
			t.Errorf("%q in the answer", name)
		}
	}
	// devices: only listed ones, only with details, only under the given word
	if !strings.Contains(body, `"devices":[]`) {
		t.Error("devices without a list", body)
	}
	b.api.cfg.ReadDevices = map[string]string{"00:00:5e:00:53:01": "screen", "02:00:5e:00:53:02": "pocket"}
	kinds := map[string]int64{}
	for _, x := range b.in.Devices() {
		kinds[x.MAC] = x.ID
	}
	tv := kinds["00:00:5e:00:53:01"]
	if err := b.in.SetDevice(t.Context(), tv, "", "tv"); err != nil {
		t.Fatal(err)
	}
	exec(`DELETE FROM sums5`)
	exec(`INSERT INTO sums5 (slot, device, dest, up, down, conns) VALUES (?, ?, 100, 10, 1000, 1), (?, ?, 1, 5, 500, 1)`, slot, tv, slot, kinds["02:00:5e:00:53:02"])
	_, body = b.read("Bearer " + readToken)
	if !strings.Contains(body, `"devices":[{"name":"screen","dests":[{"name":"Films","kind":"operator","up":10,"down":1000,"hour":{"up":10,"down":1000}}]}]`) {
		t.Error(body)
	}
	if strings.Contains(body, "pocket") || strings.Contains(body, "00:00:5e") {
		t.Error("a device without details, or an address, in", body)
	}
	// every device only when somebody asked for it, and never where a phone or computer went, whatever is recorded
	if strings.Contains(body, "busy") {
		t.Error("devices nobody asked for", body)
	}
	b.api.cfg.ReadAll = true
	pocket := kinds["02:00:5e:00:53:02"]
	if err := b.in.SetDevice(t.Context(), pocket, "Pocket", "phone"); err != nil {
		t.Fatal(err)
	}
	busy := func() map[string]readBusy {
		t.Helper()
		_, body := b.read("Bearer " + readToken)
		var got struct{ Busy []readBusy }
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err, body)
		}
		out := map[string]readBusy{}
		for _, x := range got.Busy {
			out[x.MAC] = x
		}
		return out
	}
	if err := b.in.SetLevels(t.Context(), map[string]wire.Level{"phone": wire.Services}); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO sums5 (slot, device, dest, up, down, conns) VALUES (?, ?, 100, 1, 1, 1)`, slot, pocket)
	all := busy()
	if len(all) != 2 {
		t.Fatalf("got %+v", all)
	}
	if x := all["02:00:5e:00:53:02"]; x.Name != "Pocket" || x.Kind != "phone" || x.amount != (amount{6, 501}) || len(x.Dests) != 0 {
		t.Errorf("phone: %+v", x)
	}
	if x := all["00:00:5e:00:53:01"]; x.Kind != "tv" || x.amount != (amount{10, 1000}) || len(x.Dests) != 1 || x.Dests[0].Name != "Films" {
		t.Errorf("tv: %+v", x)
	}
	b.api.now = func() time.Time { return now.Add(Late + time.Minute) }
	if code, body := b.read("Bearer " + readToken); code != http.StatusServiceUnavailable || !strings.Contains(body, "late") {
		t.Errorf("late: %d %s", code, body)
	}
}
