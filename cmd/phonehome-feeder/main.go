// Command phonehome-feeder runs on the router. Once a minute it reads the kernel's table of connections, adds up in
// memory who has sent how much where, and sends the sums to phonehome. It opens no port, writes to no disk and changes
// nothing on the system. Its settings are in examples/phonehome-feeder.env.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/hobbyquaker/phonehome/internal/ctnl"
	"github.com/hobbyquaker/phonehome/internal/feeder"
)

var version = "dev" // set by the build

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	check := flag.Bool("check", false, "read once, print numbers without names or addresses, send nothing")
	flag.Parse()
	if *showVersion {
		fmt.Println("phonehome-feeder", version)
		return
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(log)
	runtime.GOMAXPROCS(1)                            // never more than one core, whatever the unit says
	syscall.Setpriority(syscall.PRIO_PROCESS, 0, 19) //nolint:errcheck // only politeness
	cfg, err := feeder.LoadConfig(os.Getenv)
	if err != nil {
		log.Error("configuration", "err", err)
		os.Exit(2) // the unit does not start it again
	}
	cfg.Version, cfg.Usage = version, usage
	src := ctnl.NewKernel()
	if *check {
		if err := once(cfg, src); err != nil {
			log.Error("check", "err", err)
			os.Exit(1)
		}
		return
	}
	client, err := feeder.NewClient(cfg.Server, cfg.Token, cfg.CAFile)
	if err != nil {
		log.Error("configuration", "err", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("phonehome-feeder is running", "version", version, "networks", len(cfg.Networks), "end_messages", cfg.Events, "names", len(cfg.DNS) > 0)
	feeder.New(src, client, cfg.Options, log).Run(ctx)
}

// usage returns the largest memory use so far and the processor time.
func usage() (memKB, cpuMS int64) {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0, 0
	}
	return int64(u.Maxrss), (u.Utime.Nano() + u.Stime.Nano()) / 1e6
}

func once(cfg *feeder.Config, src ctnl.Source) error {
	c := feeder.NewCollector(src, cfg.Networks, cfg.Limits)
	began := time.Now()
	if err := c.Round(); err != nil {
		return err
	}
	took := time.Since(began)
	r := c.Take(nil)
	fmt.Printf("bytes are counted:           %t\n", r.Status.Acct)
	fmt.Printf("connections in the table:    %d\n", r.Status.Entries)
	fmt.Printf("  of these without counter:  %d (devices looked at, going outside)\n", r.Status.Uncounted)
	fmt.Printf("table too large to be read:  %t\n", r.Status.Skipped > 0)
	fmt.Printf("devices with connections:    %d\n", len(r.Devices))
	fmt.Printf("time for the round:          %s\n", took.Round(time.Millisecond))
	mem, cpu := usage()
	fmt.Printf("processor time, memory:      %d ms, %d kB\n", cpu, mem)
	return nil
}
