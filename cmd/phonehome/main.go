// Command phonehome takes the sums of the feeder on the router, stores them and shows who sends how much to whom. It is
// configured through the environment, see examples/phonehome.env.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/hobbyquaker/phonehome/internal/api"
	"github.com/hobbyquaker/phonehome/internal/audit"
	"github.com/hobbyquaker/phonehome/internal/auth"
	"github.com/hobbyquaker/phonehome/internal/config"
	"github.com/hobbyquaker/phonehome/internal/db"
	"github.com/hobbyquaker/phonehome/internal/detect"
	"github.com/hobbyquaker/phonehome/internal/ingest"
	"github.com/hobbyquaker/phonehome/internal/licenses"
	"github.com/hobbyquaker/phonehome/internal/localdns"
	"github.com/hobbyquaker/phonehome/internal/mdns"
	"github.com/hobbyquaker/phonehome/internal/netbox"
	"github.com/hobbyquaker/phonehome/internal/notify"
	"github.com/hobbyquaker/phonehome/internal/operators"
	"github.com/hobbyquaker/phonehome/internal/rules"
	"github.com/hobbyquaker/phonehome/internal/store"
	"github.com/hobbyquaker/phonehome/web"
)

var version = "dev" // set by the build

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "phonehome                     the server\nphonehome update-operators    fetch the list of network operators (whole, nothing about us goes out)\nphonehome licenses            print the licence and the third-party notices\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("phonehome", version)
		return
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(log)
	var err error
	switch flag.Arg(0) {
	case "":
		err = run(log)
	case "licenses":
		_, err = os.Stdout.WriteString(licenses.Text)
	case "update-operators":
		err = updateOperators(log)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		log.Error("phonehome stopped", "err", err)
		os.Exit(1)
	}
}

// updateOperators has its own unit, so that the server itself needs no way to the internet for it.
func updateOperators(log *slog.Logger) error {
	path := os.Getenv("PH_OPERATORS_FILE")
	if path == "" {
		return errors.New("PH_OPERATORS_FILE is not set")
	}
	source := os.Getenv("PH_OPERATORS_URL")
	if source == "" {
		source = operators.Source
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	n, err := operators.Update(ctx, source, path, 100000)
	if err == nil {
		log.Info("the list of operators is new", "networks", n)
	}
	return err
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.Version = version
	syscall.Umask(0o077)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("data directory: %w", err)
	}
	lock, err := os.OpenFile(filepath.Join(cfg.DataDir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("%s is in use by another phonehome", cfg.DataDir)
	}
	database, err := db.Open(ctx, filepath.Join(cfg.DataDir, "phonehome.db"), cfg.MaxBytes)
	if err != nil {
		return err
	}
	defer database.Close()
	st := store.New(database)
	st.Configure(cfg.Zone, cfg.MaxBytes)
	al, err := audit.Open(filepath.Join(cfg.DataDir, "audit.log"))
	if err != nil {
		return fmt.Errorf("audit log: %w", err)
	}
	defer al.Close()
	signIn, err := auth.New(cfg, st, al, log)
	if err != nil {
		return err
	}
	rs, err := rules.Load(cfg.ServicesFile)
	if err != nil {
		return fmt.Errorf("services: %w", err)
	}
	ops := operators.Open(cfg.OperatorsFile)
	if n, _, err := ops.Status(); err != nil || n == 0 {
		log.Warn("without a list of operators most destinations are unknown: phonehome update-operators", "err", err)
	}
	found, err := detect.New(cfg.VendorsDir, store.KnownKind)
	if found == nil {
		return err
	}
	if err != nil || found.Size() == 0 {
		log.Warn("without the lists of manufacturers devices are recognised by their name only: PH_VENDORS_DIR", "err", err)
	}
	var nb *netbox.Client
	if cfg.NetboxURL != "" {
		if nb, err = netbox.New(cfg.NetboxURL, cfg.NetboxToken, cfg.NetboxCAFile, filepath.Join(cfg.DataDir, "netbox.json")); err != nil {
			return err
		}
	}
	hub := api.NewHub()
	var channels []notify.Channel
	if cfg.PushoverToken != "" {
		channels = append(channels, &notify.Pushover{URL: cfg.PushoverURL, Token: cfg.PushoverToken, User: cfg.PushoverUser})
	}
	if cfg.SMTPAddr != "" {
		channels = append(channels, &notify.Mail{Addr: cfg.SMTPAddr, TLS: cfg.SMTPTLS, User: cfg.SMTPUser, Password: cfg.SMTPPassword, CAFile: cfg.SMTPCAFile, From: cfg.MailFrom, Receiver: cfg.MailTo})
	}
	msgs := notify.New(st, log, func() { hub.Send("messages") }, channels...)
	keep := store.DefaultKeep
	keep.Hosts = cfg.HostDays
	in, err := ingest.New(ctx, st, rs, ops, nb, msgs, log, ingest.Options{Keep: keep, LearningDays: cfg.LearningDays, NetKinds: cfg.NetKinds, RoleKinds: cfg.RoleKinds, Detect: found, BaseURL: cfg.BaseURL, Zone: cfg.Zone})
	if err != nil {
		return err
	}
	var files fs.FS
	if f, ok := web.FS(); ok {
		files = f
	} else {
		log.Warn("built without the web page, use `make build`")
	}
	app := api.New(cfg, st, in, signIn, al, nb, ops, msgs, hub, log, files)

	srv := &http.Server{Handler: app.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	srv.RegisterOnShutdown(hub.Close)
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	background, stopBackground := context.WithCancel(context.Background())
	defer stopBackground()
	go app.Background(background)
	if cfg.MDNS {
		go said(background, in, log)
	}
	if cfg.LocalDNS {
		go names(background, in, log)
	}
	log.Info("phonehome is running", "version", version, "address", cfg.BaseURL, "listen", ln.Addr().String(), "data", cfg.DataDir, "dev", cfg.Dev)

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	stop()
	log.Info("shutting down")
	end, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(end); err != nil {
		srv.Close()
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// names asks the DNS of the house what its devices are called, now and every five minutes. Only devices that were there lately: an address may
// belong to another one by now.
func names(ctx context.Context, in *ingest.Service, log *slog.Logger) {
	bad := false
	for {
		addrs, day := map[string]string{}, time.Now().Add(-24*time.Hour).Unix()
		for _, d := range in.Devices() {
			if d.LastSeen >= day {
				addrs[d.MAC] = d.IP
			}
		}
		found, err := localdns.Names(ctx, net.DefaultResolver.LookupAddr, addrs)
		if ctx.Err() != nil {
			return
		}
		in.SetNames(found)
		if err != nil && !bad {
			log.Warn("asking the DNS for the names of the devices failed", "err", err)
		}
		bad = err != nil
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Minute):
		}
	}
}

// said asks the devices in the house what they say about themselves, now and every ten minutes: many answer only when they are awake.
func said(ctx context.Context, in *ingest.Service, log *slog.Logger) {
	bad := false
	for {
		seen, err := mdns.Look(ctx)
		if ctx.Err() != nil {
			return
		}
		if err = errors.Join(err, in.SetSaid(ctx, seen)); err != nil && !bad {
			log.Warn("asking the devices about themselves failed", "err", err)
		}
		bad = err != nil
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Minute):
		}
	}
}
