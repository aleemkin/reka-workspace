package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/bootstrap"
	"github.com/aleemkin/reka-commerce/internal/billing"
	"github.com/aleemkin/reka-commerce/quota"
	"github.com/aleemkin/reka-commerce/rpcserver"
	"github.com/aleemkin/reka-commerce/speechquota"
	v1 "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-platform/telemetry"
	"github.com/aleemkin/reka-platform/transport"
)

func main() {
	var err error
	if len(os.Args) > 1 && os.Args[1] == "db" {
		err = runDBCommand(os.Args[2:])
	} else if len(os.Args) > 1 && os.Args[1] == "billing" {
		err = runBillingCommand(os.Args[2:])
	} else {
		err = run()
	}
	if err != nil {
		slog.Error("commerce stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	obs, err := telemetry.Init(ctx, telemetry.Config{ServiceName: "reka-commerce", Socket: os.Getenv("OTEL_SOCKET"), LogPath: os.Getenv("LOG_PATH")}, nil)
	if err != nil {
		return err
	}
	slog.SetDefault(obs.Logger)
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		obs.Shutdown(c)
	}()
	cfg, err := commerce.LoadConfig(os.Getenv)
	if err != nil {
		return err
	}
	project := os.Getenv("GEMINI_PROJECT")
	projects := map[string]bool{project: true}
	if raw := os.Getenv("GEMINI_PROJECTS_JSON"); raw != "" {
		var names []string
		if json.Unmarshal([]byte(raw), &names) != nil || len(names) == 0 {
			return errors.New("invalid GEMINI_PROJECTS_JSON")
		}
		projects = map[string]bool{}
		for _, name := range names {
			if strings.TrimSpace(name) == "" || projects[name] {
				return errors.New("invalid or duplicate Gemini project")
			}
			projects[name] = true
		}
	}
	dsn := os.Getenv("DATABASE_URL")
	if project == "" || (!strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://")) {
		return errors.New("commerce requires project and PostgreSQL")
	}
	var models []string
	allowed := map[string]bool{}
	for _, key := range []string{"STARTER_MODEL", "BALANCED_MODEL", "FLAGSHIP_MODEL", "LLM_ALLOWED_MODELS"} {
		for _, m := range strings.Split(os.Getenv(key), ",") {
			if m = strings.TrimSpace(m); m != "" && !allowed[m] {
				models = append(models, m)
				allowed[m] = true
			}
		}
	}
	if len(models) == 0 {
		return errors.New("models required")
	}
	cfg.Models = models
	limits := quota.Limits{RPM: 15, MaxConnections: 4}
	for key, p := range map[string]*int{"GEMINI_PROJECT_RPM": &limits.RPM, "GEMINI_TPM": &limits.TPM, "GEMINI_RPD": &limits.RPD, "GEMINI_TPD": &limits.TPD, "COMMERCE_DB_MAX_CONNECTIONS": &limits.MaxConnections} {
		if v := os.Getenv(key); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return errors.New("invalid quota configuration")
			}
			*p = n
		}
	}
	if raw := os.Getenv("GEMINI_PROJECT_MODEL_QUOTAS_JSON"); raw != "" {
		if json.Unmarshal([]byte(raw), &limits.ProjectModels) != nil {
			return errors.New("invalid project model quotas")
		}
	}
	if raw := os.Getenv("GEMINI_MODEL_QUOTAS_JSON"); raw != "" {
		if json.Unmarshal([]byte(raw), &limits.Models) != nil {
			return errors.New("invalid model quotas")
		}
	}
	check, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer check.Close()
	check.SetMaxOpenConns(1)
	var ledger *quota.Ledger
	var speech *speechquota.Budget
	speechMinutes := int64(60)
	if raw := os.Getenv("CLOUDFLARE_AI_DAILY_AUDIO_MINUTES"); raw != "" {
		speechMinutes, err = strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return errors.New("invalid speech allowance")
		}
	}
	err = bootstrap.WithReady(ctx, check, func(*sql.Conn) error {
		var err error
		ledger, err = quota.OpenLedger(ctx, dsn, limits)
		if err != nil {
			return err
		}
		if err = ledger.ConfigureCommerce(ctx, cfg); err != nil {
			ledger.Close()
			return err
		}
		speech, err = speechquota.New(ctx, ledger.DB(), os.Getenv("CLOUDFLARE_ACCOUNT_ID"), speechMinutes)
		if err != nil {
			ledger.Close()
			return err
		}
		for project := range projects {
			if err = ledger.ConfigureProjectLimits(ctx, project, models); err != nil {
				ledger.Close()
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	defer ledger.Close()
	server, health, err := transport.NewServerTimeout(10*time.Second, "core", "llm", "operator", "commerce", "whisper")
	if err != nil {
		return err
	}
	gateway, err := paymentGateway(ledger.Commerce().Config())
	if err != nil {
		return err
	}
	payments := &billing.Service{Engine: ledger.Commerce(), Gateway: gateway}
	v1.RegisterCommerceServer(server, &rpcserver.Server{Engine: ledger.Commerce(), Ledger: ledger, Speech: speech, Project: project, Projects: projects, Models: allowed, Payments: payments})
	maintenanceCtx, stopMaintenance := context.WithCancel(context.Background())
	maintenanceDone := make(chan struct{})
	go func() { defer close(maintenanceDone); payments.Run(maintenanceCtx) }()
	defer func() { stopMaintenance(); <-maintenanceDone }()
	address := os.Getenv("RPC_LISTEN")
	if address == "" {
		address = ":9093"
	}
	return transport.Serve(ctx, server, health, address)
}
