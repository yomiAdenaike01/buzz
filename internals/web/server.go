package web

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
)

type Srv struct {
	srvr *http.Server
}

func (s *Srv) Serve(ctx context.Context) <-chan struct{} {
	log.Printf("Starting server on port=%s", s.srvr.Addr)
	if err := s.srvr.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("Failed to start server at port %s err=%s", s.srvr.Addr, err.Error())
	}
	term, cancel := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT, os.Kill)
	defer cancel()
	return term.Done()
}

func New(ctx context.Context, handler http.Handler, port string) *Srv {
	srvr := &http.Server{
		Handler: handler,
		Addr:    port,
	}

	return &Srv{
		srvr: srvr,
	}
}

func (s *Srv) Stop(ctx context.Context) {
	s.srvr.Shutdown(ctx)
}
