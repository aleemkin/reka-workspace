package app

import (
	"context"
	"os"
	"sync"
	"time"

	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	localbilling "github.com/aleemkin/reka/internal/core/billing"
	"github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/admission"
	"github.com/aleemkin/reka/internal/core/billing/payments"
	"github.com/aleemkin/reka/internal/core/billing/workersai"
	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/platform/transport"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
)

func openBilling(ctx context.Context, database db.Database) (*localbilling.Local, error) {
	billingConfig, err := accounting.LoadConfig(os.Getenv)
	if err != nil {
		return nil, err
	}
	engine, err := accounting.New(ctx, database.Writer(), billingConfig)
	if err != nil {
		return nil, err
	}
	gateway, err := localbilling.PaymentGateway(engine.Config())
	if err != nil {
		return nil, err
	}
	paymentService := &payments.Service{Engine: engine, Gateway: gateway}
	commerceEngine := &localbilling.Local{Engine: engine, Payments: paymentService}

	return commerceEngine, nil
}
func (application *App) configureAdmission(ctx context.Context, cfg Config, commerceEngine *localbilling.Local) error {
	database := application.db
	accounts, err := pool.LoadFile(os.Getenv("WORKERS_AI_ACCOUNTS_FILE"), false)
	if err != nil {
		return err
	}
	ledger, err := workersai.New(ctx, database.Writer(), commerceEngine.Engine, accounts)
	if err != nil {
		return err
	}
	server, health, err := transport.NewServerTimeout(10*time.Second, "inference", "operator")
	if err != nil {
		return err
	}
	pb.RegisterAdmissionServer(server, &admission.Server{Engine: commerceEngine.Engine, WorkersAI: ledger})
	application.admission = func(ctx context.Context) error { return transport.Serve(ctx, server, health, cfg.AdmissionListen) }
	application.maintenance = func(ctx context.Context) {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); commerceEngine.Payments.Run(ctx) }()
		go func() { defer wg.Done(); ledger.RunExpiry(ctx) }()
		wg.Wait()
	}
	return nil
}
