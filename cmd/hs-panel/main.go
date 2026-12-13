// Command hs-panel is a lightweight web panel for Headscale.
package main

import (
	"bufio"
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
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/a1is3n/hs-panel/internal/auth"
	"github.com/a1is3n/hs-panel/internal/config"
	"github.com/a1is3n/hs-panel/internal/headscale"
	"github.com/a1is3n/hs-panel/internal/hsdb"
	"github.com/a1is3n/hs-panel/internal/insight"
	"github.com/a1is3n/hs-panel/internal/poller"
	"github.com/a1is3n/hs-panel/internal/server"
	"github.com/a1is3n/hs-panel/internal/store"
	"github.com/a1is3n/hs-panel/internal/tsversion"
	"github.com/a1is3n/hs-panel/internal/webui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `hs-panel — a lightweight web panel for Headscale

Usage:
  hs-panel [-config FILE] <command> [args]

Commands:
  serve                 run the web panel
  health                check Headscale (gRPC, /version, read-only DB)
  nodes                 list nodes (read-only)
  auth-check USERNAME   show which panel role a directory user would get
                        (service account lookup only; no password involved)
  hash-password         read a password from stdin, print a bcrypt hash for
                        the local users file
  version               print the hs-panel version

The config file may also be given as HS_PANEL_CONFIG. See config.example.yaml.
`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer) error {
	fl := flag.NewFlagSet("hs-panel", flag.ContinueOnError)
	fl.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	cfgPath := fl.String("config", os.Getenv(config.EnvPrefix+"CONFIG"), "config file")
	if err := fl.Parse(args); err != nil {
		return err
	}
	cmd := fl.Arg(0)
	switch cmd {
	case "version":
		fmt.Fprintln(out, version)
		return nil
	case "hash-password":
		return hashPassword(in, out)
	case "":
		fl.Usage()
		return errors.New("no command given")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cmd == "auth-check" {
		return authCheck(ctx, cfg, fl.Arg(1), out)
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

// newProvider builds the configured identity provider.
func newProvider(cfg *config.Config) (auth.Provider, error) {
	a := cfg.Auth
	switch a.Provider {
	case "ldap":
		tlsCfg, err := auth.LoadTLSConfig(a.LDAP.CAFile)
		if err != nil {
			return nil, err
		}
		roles := auth.RoleMap{Admin: a.Roles.Admin, Viewer: a.Roles.Viewer}
		return auth.NewLDAP(auth.LDAPConfig{
			URL: a.LDAP.URL, StartTLS: a.LDAP.StartTLS, TLS: tlsCfg,
			BindDN: a.LDAP.BindDN, BindPassword: a.LDAP.BindPassword, BaseDN: a.LDAP.BaseDN,
			UserFilter: a.LDAP.UserFilter, GroupMode: a.LDAP.GroupMode,
			DisplayAttr: a.LDAP.DisplayNameAttribute, EmailAttr: a.LDAP.EmailAttribute,
			Timeout: a.LDAP.Timeout.Std(),
		}, roles.Groups())
	case "local":
		return auth.LoadLocal(a.Local.UsersFile)
	}
	return nil, fmt.Errorf("unknown auth provider %q", a.Provider)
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
	if !cfg.Auth.Session.CookieSecure {
		log.Warn("auth.session.cookie_secure is false: only acceptable for local plain-HTTP development")
	}

	provider, err := newProvider(cfg)
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()

	a := cfg.Auth
	s := &server.Server{
		Version: version, Headscale: hs, Log: log, Store: st,
		Auth: server.AuthConfig{
			Provider:     provider,
			Roles:        auth.RoleMap{Admin: a.Roles.Admin, Viewer: a.Roles.Viewer},
			Limiter:      auth.NewLimiter(a.LoginLimit.MaxFailures, a.LoginLimit.Window.Std()),
			IdleTimeout:  a.Session.IdleTimeout.Std(),
			MaxLifetime:  a.Session.MaxLifetime.Std(),
			CookieName:   a.Session.CookieName,
			CookieSecure: a.Session.CookieSecure,
		},
		TrustedProxies:   cfg.TrustedProxyPrefixes(),
		HeadscaleTimeout: cfg.Headscale.Timeout.Std(),
		PublicURL:        cfg.Headscale.PublicURL,
		OwnAPIKeyPrefix:  server.APIKeyPrefix(cfg.Headscale.APIKey),
	}
	if cfg.Headscale.DebugURL != "" {
		pinger, err := headscale.NewPinger(cfg.Headscale.DebugURL)
		if err != nil {
			return err
		}
		s.Pinger = pinger
	}
	if s.OwnAPIKeyPrefix == "" {
		log.Warn("API key format not recognised; revoking API keys from the panel is disabled")
	}
	db, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	if db != nil {
		defer db.Close()
		s.DB = db
	}
	for _, l := range cfg.Locations {
		s.Locations = append(s.Locations, insight.Location{Name: l.Name, Kind: l.Kind,
			Prefixes: l.Prefixes(), OnlineUnexpected: l.OnlineUnexpected})
	}
	cl := cfg.Cleanup
	s.Cleanup = server.CleanupConfig{OfflineWarn: cl.OfflineWarn.Std(), OfflineRemove: cl.OfflineRemove.Std(),
		DuplicateStale: cl.DuplicateStale.Std(), BackupDir: cl.BackupDir, KeepBackups: cl.KeepBackups}
	if s.Cleanup.BackupDir == "" {
		s.Cleanup.BackupDir = filepath.Join(cfg.DataDir, "backups")
	}
	if db == nil {
		log.Warn("no read-only database: nodes are deleted without a backup of Headscale's database")
	}
	releases := &tsversion.Checker{URL: cfg.Versions.LatestURL, Pinned: cfg.Versions.Latest, Log: log,
		HTTP: &http.Client{Timeout: 30 * time.Second}}
	s.Releases = releases
	go releases.Run(ctx)
	if webui.Built() {
		s.UI = webui.FS()
	} else {
		log.Warn("web UI not embedded; serving API only")
	}

	go purgeSessions(ctx, st, a.Session.IdleTimeout.Std(), log)

	p := &poller.Poller{Source: hs, Store: st, Interval: cfg.Events.PollInterval.Std(),
		Retention: cfg.Events.Retention.Std(), Log: log}
	if db != nil {
		p.Extras = db
	}
	s.Feed = p
	go p.Run(ctx)

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("listening", "addr", cfg.Listen, "auth", provider.Name())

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

func purgeSessions(ctx context.Context, st *store.Store, idle time.Duration, log *slog.Logger) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if n, err := st.PurgeSessions(ctx, now, idle); err != nil {
				log.Error("purge sessions", "err", err)
			} else if n > 0 {
				log.Info("purged sessions", "count", n)
			}
		}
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

func authCheck(ctx context.Context, cfg *config.Config, username string, out io.Writer) error {
	if username == "" {
		return errors.New("usage: hs-panel auth-check USERNAME")
	}
	p, err := newProvider(cfg)
	if err != nil {
		return err
	}
	type lookuper interface {
		Lookup(ctx context.Context, username string) (*auth.Identity, error)
	}
	l, ok := p.(lookuper)
	if !ok {
		return fmt.Errorf("auth-check is not supported by the %s provider", p.Name())
	}
	id, err := l.Lookup(ctx, username)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return fmt.Errorf("user %q not found (or not unique) under %s", username, cfg.Auth.LDAP.BaseDN)
	}
	if err != nil {
		return err
	}
	role := auth.RoleMap{Admin: cfg.Auth.Roles.Admin, Viewer: cfg.Auth.Roles.Viewer}.Resolve(id.Groups)
	shown := string(role)
	if role == auth.RoleNone {
		shown = "none (login would be refused)"
	}
	fmt.Fprintf(out, "user:         %s\ndisplay name: %s\nrole groups:  %s\npanel role:   %s\n",
		id.Username, id.DisplayName, strings.Join(id.Groups, "; "), shown)
	return nil
}

func hashPassword(in io.Reader, out io.Writer) error {
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	h, err := auth.HashPassword(strings.TrimRight(line, "\r\n"))
	if err != nil {
		return err
	}
	fmt.Fprintln(out, h)
	return nil
}
