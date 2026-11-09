// Command reka-commerce runs billing, payments and the Workers AI account balancer.
//
//	reka-commerce serve      serve the Commerce gRPC API
//	reka-commerce migrate    apply the Commerce database schema
//	reka-commerce activate   mark a migrated database ready for service
//	reka-commerce billing    operator billing commands
package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	commerce "github.com/aleemkin/reka/internal/commerce/accounting"
	"github.com/aleemkin/reka/internal/commerce/billing"
	"github.com/aleemkin/reka/internal/commerce/bootstrap"
	"github.com/aleemkin/reka/internal/commerce/rpcserver"
	"github.com/aleemkin/reka/internal/commerce/workersai"
	v1 "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/platform/probes"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/aleemkin/reka/internal/platform/transport"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
)

const usage = "usage: reka-commerce <serve|migrate|activate|billing> [flags]"

func main() {
	var err error
	switch command := append(os.Args[1:], "")[0]; command {
	case "serve":
		err = run()
	case "migrate", "activate":
		err = runDBCommand(command)
	case "billing":
		err = runBillingCommand(os.Args[2:])
	default:
		err = errors.New(usage)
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
	accounts, err := pool.LoadFile(os.Getenv("WORKERS_AI_ACCOUNTS_FILE"), false)
	if err != nil {
		return err
	}
	dsn := os.Getenv("DATABASE_URL")
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") {
		return errors.New("PostgreSQL DATABASE_URL is required")
	}
	connections := 4
	if raw := os.Getenv("COMMERCE_DB_MAX_CONNECTIONS"); raw != "" {
		if connections, err = strconv.Atoi(raw); err != nil || connections < 1 || connections > 100 {
			return errors.New("COMMERCE_DB_MAX_CONNECTIONS must be 1..100")
		}
	}
	database, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer database.Close()
	database.SetMaxOpenConns(connections)
	database.SetMaxIdleConns(2)
	database.SetConnMaxIdleTime(5 * time.Minute)
	var engine *commerce.Engine
	var ledger *workersai.Ledger
	err = bootstrap.WithReady(ctx, database, func(*sql.Conn) error {
		if engine, err = commerce.New(ctx, database, cfg); err != nil {
			return err
		}
		ledger, err = workersai.New(ctx, database, engine, accounts)
		return err
	})
	if err != nil {
		return err
	}
	server, health, err := transport.NewServerTimeout(10*time.Second, "core", "inference", "operator", "commerce")
	if err != nil {
		return err
	}
	gateway, err := paymentGateway(engine.Config())
	if err != nil {
		return err
	}
	payments := &billing.Service{Engine: engine, Gateway: gateway}
	v1.RegisterCommerceServer(server, &rpcserver.Server{Engine: engine, WorkersAI: ledger, Payments: payments})
	probeErrs := probes.Go(ctx, database.PingContext)
	maintenanceCtx, stopMaintenance := context.WithCancel(context.Background())
	maintenanceDone := make(chan struct{})
	expiryDone := make(chan struct{})
	go func() { defer close(maintenanceDone); payments.Run(maintenanceCtx) }()
	go func() { defer close(expiryDone); ledger.RunExpiry(maintenanceCtx) }()
	defer func() { stopMaintenance(); <-maintenanceDone; <-expiryDone }()
	address := os.Getenv("RPC_LISTEN")
	if address == "" {
		address = ":9093"
	}
	if err := transport.Serve(ctx, server, health, address); err != nil {
		return err
	}
	cancel()
	return <-probeErrs
}
