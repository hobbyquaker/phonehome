// Package api is the HTTP side: the reports of the feeder, JSON for the page, the event stream, and the page itself.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hobbyquaker/phonehome/internal/audit"
	"github.com/hobbyquaker/phonehome/internal/auth"
	"github.com/hobbyquaker/phonehome/internal/config"
	"github.com/hobbyquaker/phonehome/internal/httpx"
	"github.com/hobbyquaker/phonehome/internal/ingest"
	"github.com/hobbyquaker/phonehome/internal/netbox"
	"github.com/hobbyquaker/phonehome/internal/notify"
	"github.com/hobbyquaker/phonehome/internal/operators"
	"github.com/hobbyquaker/phonehome/internal/store"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// API holds what the handlers need.
type API struct {
	cfg    *config.Config
	store  *store.Store
	ingest *ingest.Service
	auth   *auth.Service
	audit  *audit.Log
	netbox *netbox.Service
	ops    *operators.DB
	msgs   *notify.Service
	hub    *Hub
	log    *slog.Logger
	page   http.Handler
	now    func() time.Time

	fileUsed atomic.Int64 // when the key from PH_READ_TOKEN_FILE was used last, since the start

	refusedMu sync.Mutex
	refusedAt time.Time
}

// New wires the parts.
func New(cfg *config.Config, st *store.Store, in *ingest.Service, au *auth.Service, al *audit.Log, nb *netbox.Service, ops *operators.DB, msgs *notify.Service, hub *Hub, log *slog.Logger, files fs.FS) *API {
	in.Changed = hub.Send
	return &API{cfg: cfg, store: st, ingest: in, auth: au, audit: al, netbox: nb, ops: ops, msgs: msgs, hub: hub, log: log, page: newPage(files), now: time.Now}
}

type handler func(w http.ResponseWriter, r *http.Request) error

// Handler returns the complete server.
func (a *API) Handler() http.Handler {
	api := http.NewServeMux()
	route := func(pattern string, h handler) {
		api.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			err := h(w, r)
			if errors.Is(err, store.ErrNotFound) {
				err = httpx.NotFound("Nicht gefunden.")
			}
			if err != nil {
				httpx.WriteError(w, r, err)
			}
		})
	}
	route("GET /api/state", a.handleState)
	route("GET /api/overview", a.handleOverview)
	route("GET /api/devices", a.handleDevices)
	route("GET /api/devices/{id}", a.handleDevice)
	route("PUT /api/devices/{id}", a.handlePutDevice)
	route("DELETE /api/devices/{id}", a.handleDeleteDevice)
	route("GET /api/dests/{id}", a.handleDest)
	route("GET /api/hosts", a.handleHosts)
	route("GET /api/events", a.handleFindings)
	route("POST /api/events/{id}/ok", func(w http.ResponseWriter, r *http.Request) error { return a.settle(w, r, true) })
	route("POST /api/events/{id}/open", func(w http.ResponseWriter, r *http.Request) error { return a.settle(w, r, false) })
	route("GET /api/settings", a.handleSettings)
	route("PUT /api/settings", a.handlePutSettings)
	route("PUT /api/netbox", a.handlePutNetbox)
	route("POST /api/netbox/test", a.handleTestNetbox)
	route("POST /api/netbox/off", a.handleNetboxOff)
	route("PUT /api/netbox/roles", a.handlePutRoles)
	route("POST /api/read-tokens", a.handleAddAccess)
	route("DELETE /api/read-tokens/{id}", a.handleDeleteAccess)
	route("POST /api/learning/end", a.handleEndLearning)
	route("POST /api/messages/test", a.handleTestMessage)
	api.HandleFunc("GET /api/stream", func(w http.ResponseWriter, r *http.Request) {
		a.hub.ServeSSE(w, r, func() bool { return a.auth.Alive(r) })
	})
	api.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, httpx.NotFound("Diese Adresse gibt es nicht."))
	})

	mux := http.NewServeMux()
	mux.Handle("/api/", a.auth.RequireUser(api))
	a.auth.Register(mux)
	mux.Handle("/", a.page)

	outer := http.NewServeMux()
	outer.HandleFunc("GET /healthz", a.handleHealth)
	outer.HandleFunc("POST /feed/v1", a.handleFeed)             // no browser and no cookie: it has its own key
	outer.HandleFunc("GET /read/v1/destinations", a.handleRead) // for dashboards, with keys of their own
	outer.Handle("/", a.auth.Protect(mux))
	return a.recoverer(securityHeaders(outer))
}

// handleFeed takes a report. The status codes are part of the contract with the feeder: 400, 413 and 422 mean "do not
// send this again", everything else "try later".
func (a *API) handleFeed(w http.ResponseWriter, r *http.Request) {
	base, _ := url.Parse(a.cfg.BaseURL)
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !bearer || subtle.ConstantTimeCompare([]byte(token), []byte(a.cfg.FeedToken)) != 1 {
		a.refused("a report with a wrong token was refused", r)
		httpx.WriteError(w, r, httpx.Unauthorized())
		return
	}
	if !a.cfg.Dev && !strings.EqualFold(r.Host, base.Host) {
		http.Error(w, "wrong name", http.StatusMisdirectedRequest)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, wire.MaxBody))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
		}
		return // otherwise the connection broke
	}
	var report wire.Report
	if err := json.Unmarshal(raw, &report); err != nil {
		http.Error(w, "not a report", http.StatusBadRequest)
		return
	}
	if err := report.Check(); err != nil {
		a.log.Warn("report refused", "err", err)
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	levels, err := a.ingest.Apply(r.Context(), &report)
	if store.Full(err) {
		a.log.Error("the database is full and nothing more can be deleted", "err", err)
		http.Error(w, "full", http.StatusInsufficientStorage)
		return
	}
	if err != nil {
		a.log.Error("report not stored", "err", err)
		http.Error(w, "not stored", http.StatusInternalServerError)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, wire.Reply{Levels: levels})
}

// Late is how old the last report may be.
const Late = 10 * time.Minute

func (a *API) feederWord() string {
	f, _ := a.ingest.Status()
	switch {
	case f.At == 0:
		return "never"
	case a.now().Sub(time.Unix(f.At, 0)) > Late:
		return "late"
	case !f.Status.Acct:
		return "not_counting"
	case f.Status.Error != "":
		return "error"
	}
	return "ok"
}

// handleHealth is for monitoring: without a sign-in, so it tells nothing but whether the parts work.
func (a *API) handleHealth(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "feeder": a.feederWord()})
}

func (a *API) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				a.log.Error("panic in handler", "method", r.Method, "path", r.URL.Path, "panic", fmt.Sprint(rec), "stack", string(debug.Stack()))
				httpx.WriteError(w, r, errors.New("panic"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Content-Security-Policy", policy)
		next.ServeHTTP(w, r)
	})
}

// Background sends messages, reads NetBox and looks for a new list of operators, until ctx ends.
func (a *API) Background(ctx context.Context) {
	loop := func(every time.Duration, f func()) {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			f()
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}
	var wg sync.WaitGroup
	wg.Go(func() { a.msgs.Run(ctx) })
	wg.Go(func() {
		loop(10*time.Minute, func() {
			if err := a.ops.Reload(); err != nil {
				a.log.Warn("list of operators", "err", err)
			}
		})
	})
	wg.Go(func() { a.netbox.Run(ctx) })
	wg.Wait()
}

func user(r *http.Request) string { return auth.User(r.Context()).Username }
