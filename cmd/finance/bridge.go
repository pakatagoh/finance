package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pakatagoh/finance/internal/mcpbridge"
)

func bridgeCommand(ctx context.Context, in io.Reader, out io.Writer) error {
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "finance-mcp")
	data, err := os.ReadFile(filepath.Join(dir, "bridge.json"))
	if err != nil {
		return err
	}
	var cfg struct {
		Endpoint string `json:"endpoint"`
		Age      string `json:"age"`
		Identity string `json:"identity"`
	}
	if json.Unmarshal(data, &cfg) != nil || !filepath.IsAbs(cfg.Age) || !filepath.IsAbs(cfg.Identity) {
		return errors.New("bridge.json requires absolute age and identity paths")
	}
	decryptCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	token, err := exec.CommandContext(decryptCtx, cfg.Age, "-d", "-i", cfg.Identity, filepath.Join(dir, "pi-token.age")).Output()
	if err != nil {
		return errors.New("cannot decrypt Finance MCP token")
	}
	return mcpbridge.Run(ctx, cfg.Endpoint, strings.TrimSpace(string(token)), in, out)
}
