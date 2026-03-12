package main

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/spf13/cobra"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
)

func main() {
	ctx := context.Background()
	o11y := observability.NewNoopProvider()

	module, err := transaction.NewModule(ctx, transaction.Config{
		DatabasePath:           "pomelo-simulator.db",
		ProviderURL:            envOrDefault("POMELO_PROVIDER_URL", "http://localhost:8081"),
		EligibleDatabaseDSN:    os.Getenv("POMELO_ELIGIBLE_DATABASE_DSN"),
		EligibleDatabaseDriver: envOrDefault("POMELO_ELIGIBLE_DATABASE_DRIVER", "pgx"),
	}, o11y)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() {
		if closeErr := module.Close(); closeErr != nil {
			fmt.Fprintln(os.Stderr, closeErr)
		}
	}()

	root := module.NewCLI(os.Stdout)
	root.AddCommand(&cobra.Command{
		Use:   "serve-http",
		Short: "Start the local management API",
		RunE: func(_ *cobra.Command, _ []string) error {
			return http.ListenAndServe(":8080", module.Command)
		},
	})

	if err = root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func envOrDefault(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}

	return fallback
}
