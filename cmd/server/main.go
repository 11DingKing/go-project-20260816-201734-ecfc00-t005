package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hualong/forest-patrol/internal/service"
	"github.com/hualong/forest-patrol/internal/store"
	"github.com/hualong/forest-patrol/internal/transport"
	"github.com/hualong/forest-patrol/internal/worker"
)

func main() {
	cfg := service.DefaultConfig()
	if port := os.Getenv("PORT"); port != "" {
		cfg.Port = port
	}
	if v := os.Getenv("HIGH_FIRE_RISK"); v == "false" || v == "0" {
		cfg.HighFireRisk = false
	}

	st := store.New()
	st.Seed()

	dispatchSvc := service.NewDispatchService(st, cfg)
	trajectorySvc := service.NewTrajectoryService(st, cfg)
	equipmentSvc := service.NewEquipmentService(st)
	assessmentSvc := service.NewAssessmentService(st, cfg)
	eventSvc := service.NewEventService(st)

	supervisor := worker.NewSupervisor(st, cfg.HighFireRisk, cfg.MinDailyPatrols)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go supervisor.Start(ctx)

	handler := transport.NewHandler(dispatchSvc, trajectorySvc, equipmentSvc, assessmentSvc, eventSvc, st)
	server := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler.Routes(),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Printf("华隆保护站巡护调度台账服务启动，监听端口 :%s", cfg.Port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Println("正在关闭服务...")
	supervisor.Stop()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown error: %v", err)
	}
	log.Println("服务已关闭")
}
