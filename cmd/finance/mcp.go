package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pakatagoh/finance/internal/config"
	"github.com/pakatagoh/finance/internal/financemcp"
	"github.com/pakatagoh/finance/internal/storage"
)

func mcpCommand(ctx context.Context) error {
	cfg, err := config.LoadDatabase()
	if err != nil {
		return err
	}
	pc, err := storage.NewPoolConfig(cfg)
	if err != nil {
		return err
	}
	pc.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pc.ConnConfig.RuntimeParams["statement_timeout"] = "5000"
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return errors.New("MCP pool initialization failed")
	}
	defer pool.Close()
	issuer := os.Getenv("FINANCE_MCP_OAUTH_ISSUER")
	handler, err := financemcp.NewWithOAuth(pool, os.Getenv("FINANCE_MCP_TOKEN_HASHES"), financemcp.OAuthConfig{
		Issuer:   issuer,
		JWKSURL:  issuer + "/protocol/openid-connect/certs",
		Resource: os.Getenv("FINANCE_MCP_OAUTH_RESOURCE"),
	})
	if err != nil {
		return err
	}
	if storage.Ping(ctx, pool) != nil {
		return errors.New("MCP database unavailable")
	}
	addr := os.Getenv("FINANCE_MCP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	srv := http.Server{
		Addr: addr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	return srv.ListenAndServe()
}
