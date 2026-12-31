package main

import (
	"context"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/yomiAdenaike01/buzz-core/internals/aita"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
)

func main() {

	wd, cfg := config.New()
	ctx := context.Background()
	notify, cancel := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	aita.Run(notify, aita.Config{
		AppConfig: cfg,
		BASE_DIR:  filepath.Join(wd, "pipeline-artifacts"),
	}, store.NewDb(notify))

}
