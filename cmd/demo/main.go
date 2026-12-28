// Command demo fills a data directory with some weeks of an invented household and then plays the feeder.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/hobbyquaker/phonehome/internal/db"
	"github.com/hobbyquaker/phonehome/internal/ingest"
	"github.com/hobbyquaker/phonehome/internal/lang"
	"github.com/hobbyquaker/phonehome/internal/notify"
	"github.com/hobbyquaker/phonehome/internal/operators"
	"github.com/hobbyquaker/phonehome/internal/rules"
	"github.com/hobbyquaker/phonehome/internal/sim"
	"github.com/hobbyquaker/phonehome/internal/store"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

func main() {
	if len(os.Args) != 3 || os.Args[1] != "fill" && os.Args[1] != "feed" {
		fmt.Fprintln(os.Stderr, "demo fill <directory>\ndemo feed <address>    (PHF_TOKEN_FILE)\nDEMO_LANG=de: German names for the devices")
		os.Exit(2)
	}
	sim.English = os.Getenv("DEMO_LANG") != "de"
	err := map[string]func(string) error{"fill": fill, "feed": feed}[os.Args[1]](os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func fill(dir string) error {
	ctx, log := context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil))
	file := filepath.Join(dir, "operators.tsv")
	if err := os.WriteFile(file, []byte(sim.Operators), 0o600); err != nil {
		return err
	}
	d, err := db.Open(ctx, filepath.Join(dir, "phonehome.db"), 200<<20)
	if err != nil {
		return err
	}
	defer d.Close()
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return err
	}
	st := store.New(d)
	st.Configure(zone, 200<<20)
	rs, err := rules.Load("")
	if err != nil {
		return err
	}
	end := time.Now().In(zone)
	h := sim.NewHouse(end.AddDate(0, 0, -70), end, 1)
	msgs := notify.New(st, log, func() {})
	if err := msgs.SetLang(ctx, map[bool]lang.Code{false: lang.DE, true: lang.EN}[sim.English]); err != nil {
		return err
	}
	in, err := ingest.New(ctx, st, rs, operators.Open(file), nil, msgs, log, ingest.Options{Keep: store.DefaultKeep, LearningDays: 28, Zone: zone, Now: h.Now})
	if err != nil {
		return err
	}
	chosen := map[int64]bool{} // some appear days later, or at night
	return sim.NewPlayer(h).Play(ctx, 15*time.Minute, in.Apply, func(*wire.Report) {
		for _, x := range in.Devices() {
			if chosen[x.ID] {
				continue
			}
			chosen[x.ID] = true
			if name, kind := sim.Choice(x.MAC); name+kind != "" {
				in.SetDevice(ctx, x.ID, name, kind) //nolint:errcheck // a demo
			}
		}
	})
}

func feed(address string) error {
	raw, err := os.ReadFile(os.Getenv("PHF_TOKEN_FILE"))
	if err != nil {
		return err
	}
	const every = 10 * time.Second
	now := time.Now()
	p := sim.NewPlayer(sim.NewHouse(now, now, uint64(now.Unix())))
	for {
		time.Sleep(time.Until(p.House.Now().Add(every)))
		r, err := p.Step(every)
		if err != nil {
			return err
		}
		body, err := json.Marshal(r)
		if err != nil {
			return err
		}
		req, err := http.NewRequest(http.MethodPost, address+"/feed/v1", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(raw)))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		var reply wire.Reply
		if err := json.NewDecoder(io.LimitReader(res.Body, wire.MaxReply)).Decode(&reply); err == nil {
			p.Reply(reply.Levels)
		}
		res.Body.Close()
	}
}
