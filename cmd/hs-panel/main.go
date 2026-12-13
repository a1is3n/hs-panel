// Command hs-panel is a lightweight web panel for Headscale.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/a1is3n/hs-panel/internal/config"
	"github.com/a1is3n/hs-panel/internal/headscale"
	"github.com/a1is3n/hs-panel/internal/hsdb"
	"github.com/a1is3n/hs-panel/internal/server"
	"github.com/a1is3n/hs-panel/internal/webui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `hs-panel — a lightweight web panel for Headscale

Usage:
  hs-panel [-config FILE] <command>

Commands:
  serve     run the web panel
  health    check Headscale (gRPC, /version, read-only DB)
  nodes     list nodes (read-only)
  version   print the hs-panel version

The config file may also be given as HS_PANEL_CONFIG. See config.example.yaml.
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	fl := flag.NewFlagSet("hs-panel", flag.ContinueOnError)
	fl.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	cfgPath := fl.String("config", os.Getenv(config.EnvPrefix+"CONFIG"), "config file")
	if err := fl.Parse(args); err != nil {
		return err
	}
	cmd := fl.Arg(0)
	if cmd == "version" {
		fmt.Fprintln(out, version)
		return nil
	}
	if cmd == "" {
		fl.Usage()
		return errors.New("no command given")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	hs, err := headscale.New(headscale.Options{
		GRPCAddr: cfg.Headscale.GRPCAddr,
		Insecure: cfg.Headscale.GRPCInsecure,
		APIKey:   cfg.Headscale.APIKey,
		HTTPURL:  cfg.Headscale.URL,
		Timeout:  cfg.Headscale.Timeout.Std(),
	})
	if err != nil {
		return err
	}
	defer hs.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "serve":
		return serve(ctx, cfg, hs)
	case "health":
		return health(ctx, cfg, hs, out)
	case "nodes":
		return nodes(ctx, hs, out)
	default:
		fl.Usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func openDB(ctx context.Context, cfg *config.Config) (*hsdb.DB, error) {
	if cfg.Headscale.DBPath == "" {
		return nil, nil
	}
	return hsdb.Open(ctx, cfg.Headscale.DBPath)
}

func serve(ctx context.Context, cfg *config.Config, hs *headscale.Client) error {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	log.Info("starting hs-panel", "version", version, "config", cfg.String())

	s := &server.Server{Version: version, Headscale: hs, Log: log}
	db, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	if db != nil {
		defer db.Close()
		s.DB = db
	}
	if webui.Built() {
		s.UI = webui.FS()
	} else {
		log.Warn("web UI not embedded; serving API only")
	}

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("listening", "addr", cfg.Listen)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		log.Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(sctx)
	}
}

func health(ctx context.Context, cfg *config.Config, hs *headscale.Client, out io.Writer) error {
	rep := server.HealthReport{Panel: version, Headscale: hs.Health(ctx), Time: time.Now().UTC()}
	rep.OK = rep.Headscale.GRPCOK && rep.Headscale.DatabaseOK
	if db, err := openDB(ctx, cfg); err != nil {
		rep.DB = &server.DBHealth{Error: err.Error()}
		rep.OK = false
	} else if db != nil {
		n, err := db.NodeCount(ctx)
		_ = db.Close()
		rep.DB = &server.DBHealth{OK: err == nil, Nodes: n}
		if err != nil {
			rep.DB.Error = err.Error()
			rep.OK = false
		}
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rep); err != nil {
		return err
	}
	if !rep.OK {
		return errors.New("unhealthy")
	}
	return nil
}

func nodes(ctx context.Context, hs *headscale.Client, out io.Writer) error {
	list, err := hs.ListNodes(ctx)
	if err != nil {
		return err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].GetId() < list[j].GetId() })
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tUSER\tIP\tONLINE\tLAST SEEN\tTAGS")
	for _, n := range list {
		ip := ""
		if a := n.GetIpAddresses(); len(a) > 0 {
			ip = a[0]
		}
		seen := "-"
		if ts := n.GetLastSeen(); ts != nil && ts.GetSeconds() > 0 {
			seen = ts.AsTime().Local().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%t\t%s\t%v\n",
			n.GetId(), n.GetGivenName(), n.GetUser().GetName(), ip, n.GetOnline(), seen, n.GetTags())
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "%d nodes\n", len(list))
	return nil
}
