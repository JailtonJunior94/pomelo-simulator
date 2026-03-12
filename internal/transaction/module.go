package transaction

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/spf13/cobra"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/application"
	transactioncli "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/cli"
	transactionhttp "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/http"
	transactionpostgres "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/postgres"
	transactionsqlite "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/sqlite"
	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/webhook"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
)

var ErrEligibleDatabaseConfigMissing = errors.New("eligible database dsn is required")

type Config struct {
	DatabasePath           string
	ProviderURL            string
	EligibleDatabaseDSN    string
	EligibleDatabaseDriver string
}

type Module struct {
	Service    application.Service
	Router     *transactionhttp.Router
	Command    http.Handler
	DB         *sql.DB
	EligibleDB *sql.DB
}

func NewModule(ctx context.Context, config Config, o11y observability.Provider) (*Module, error) {
	if config.EligibleDatabaseDSN == "" {
		return nil, ErrEligibleDatabaseConfigMissing
	}

	db, err := sql.Open("sqlite", config.DatabasePath)
	if err != nil {
		return nil, err
	}

	if err = transactionsqlite.Bootstrap(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}

	driver := config.EligibleDatabaseDriver
	if driver == "" {
		driver = "pgx"
	}

	eligibleDB, err := sql.Open(driver, config.EligibleDatabaseDSN)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if err = eligibleDB.PingContext(ctx); err != nil {
		_ = eligibleDB.Close()
		_ = db.Close()
		return nil, err
	}

	repository := transactionsqlite.NewRepository(db, o11y)
	filePopulationRepository := transactionpostgres.NewFilePopulationRepository(eligibleDB, o11y)
	selector := transactionpostgres.NewCustomerSelector(eligibleDB, o11y)
	webhookClient := webhook.NewClient(webhook.Config{BaseURL: config.ProviderURL}, o11y)
	service := application.NewService(repository, filePopulationRepository, webhookClient, selector, o11y, nil, nil, nil)

	router := chi.NewRouter()
	httpRouter := transactionhttp.NewRouter(service)
	httpRouter.Register(router)

	commandRouter := chi.NewRouter()
	commandRouter.Mount("/", router)

	return &Module{
		Service:    service,
		Router:     httpRouter,
		Command:    commandRouter,
		DB:         db,
		EligibleDB: eligibleDB,
	}, nil
}

func (m *Module) NewCLI(out io.Writer) *cobra.Command {
	return transactioncli.NewRootCommand(m.Service, out)
}

func (m *Module) Close() error {
	var closeErr error
	if m.EligibleDB != nil {
		closeErr = errors.Join(closeErr, m.EligibleDB.Close())
	}
	if m.DB != nil {
		closeErr = errors.Join(closeErr, m.DB.Close())
	}

	return closeErr
}
