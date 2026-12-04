package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"spacesweeper/internal/server"
	"spacesweeper/internal/sysops"
)

func main() {
	port := flag.Int("port", 0, "TCP port on 127.0.0.1 (0 = pick free port automatically)")
	demoMode := flag.Bool("demo", false, "Run with realistic demo data instead of scanning local disks")
	noOpen := flag.Bool("no-open", false, "Do not automatically open the app window / browser")
	noAutoExit := flag.Bool("no-auto-exit", false, "Keep server running after UI window closes")
	flag.Parse()

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("Portin avaaminen epäonnistui (%s): %v", addr, err)
	}

	actualAddr := ln.Addr().String()
	url := "http://" + actualAddr

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := server.New(*demoMode, !*noAutoExit, actualAddr, func() {
		stop()
	})

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP-palvelin pysähtyi: %v", err)
			stop()
		}
	}()

	log.Printf("Levysiivooja käynnissä osoitteessa %s", url)

	if !*noOpen {
		// Small delay to ensure listener is accepting requests immediately
		time.Sleep(100 * time.Millisecond)
		if err := sysops.OpenAppWindow(url); err != nil {
			log.Printf("Ikkunan automaattinen avaus epäonnistui (%v). Avaa selaimessa: %s", err, url)
		}
	}

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
}
