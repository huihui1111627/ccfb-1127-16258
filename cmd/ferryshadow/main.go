package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ferryshadow/internal/model"
	"ferryshadow/internal/shadow"
	"ferryshadow/internal/store"
	"ferryshadow/internal/ticket"
	"ferryshadow/internal/traffic"
	"ferryshadow/internal/web"
)

func main() {
	addr := flag.String("addr", ":8080", "web listen address")
	n := flag.Int("n", 300000, "deterministic historical requests to replay")
	seed := flag.Int64("seed", 20261127, "fixed random seed")
	flag.Parse()

	start := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

	st := store.New()
	caller := func(_ context.Context, req model.Request) (*model.Response, string, error) {
		day := int(req.At.Sub(start).Hours() / 24)
		version := ticket.VersionForDayOffset(day)
		svc := ticket.NewService{Profile: ticket.ProfileForVersion(version)}
		return svc.Handle(req), version, nil
	}
	hub := shadow.NewHub(st, caller, shadow.Config{Workers: 12, QueueSize: 65536, Timeout: 800 * time.Millisecond})
	oldSvc := ticket.OldService{}
	online := &shadow.OnlineHandler{Old: oldSvc, Hub: hub}

	log.Printf("generating %d deterministic requests (seed=%d)", *n, *seed)
	requests := traffic.Generate(traffic.Config{N: *n, Seed: *seed, Start: start, End: end})
	started := time.Now()
	for _, req := range requests {
		// The synchronous answer always comes from the old system.
		resp := oldSvc.Handle(req)
		if resp == nil {
			log.Fatalf("online response nil for %s", req.ID)
		}
		// Offline replay blocks only when the bounded shadow queue is full;
		// the real request path uses OnlineHandler.Handle -> Hub.Submit, which
		// is non-blocking and sheds shadow work instead.
		hub.SubmitBlocking(req, resp)
	}
	hub.WaitDrain()
	log.Printf("initial shadow pass finished in %s; health=%+v", time.Since(started), hub.Health())

	srv := &http.Server{
		Addr:              *addr,
		Handler:           web.Server{Store: st, Hub: hub, Online: online}.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	listenURL := *addr
	if len(listenURL) > 0 && listenURL[0] == ':' {
		listenURL = "localhost" + listenURL
	}
	go func() {
		log.Printf("shadow diff console listening on http://%s", listenURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	hub.CloseAndWait()
}
