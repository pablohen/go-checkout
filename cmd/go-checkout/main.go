// Package main runs the go-checkout API server or the queue worker.
//
// @title go-checkout API
// @version 1.0
// @description REST API for purchase transactions: synchronous validation, Redis-backed Idempotency-Key, asynchronous persistence via RabbitMQ, listing with pagination, and Treasury Reporting Rates of Exchange for currency conversion on read.
// @host localhost:8080
// @BasePath /
// @schemes http
package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	_ "go-checkout/docs" // swagger generated docs
	"go-checkout/internal/config"
	"go-checkout/internal/db"
	"go-checkout/internal/httpapi"
	appmigrate "go-checkout/internal/migrate"
	"go-checkout/internal/queue"
	"go-checkout/internal/treasury"
)

type amqpPublisher struct {
	ch *amqp.Channel
}

func (a amqpPublisher) PublishCreate(ctx context.Context, msg queue.CreateMessage) error {
	return queue.PublishCreate(ctx, a.ch, msg)
}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: go-checkout api|worker")
	}
	switch os.Args[1] {
	case "api":
		runAPI()
	case "worker":
		runWorker()
	default:
		log.Fatal("unknown command; use api or worker")
	}
}

func runAPI() {
	cfg := config.FromEnv()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := appmigrate.Up(cfg.DatabaseURL, cfg.MigrationsPath); err != nil {
		log.Error("migrate", "err", err)
		os.Exit(1)
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("db", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	opt, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		log.Error("redis url", "err", err)
		os.Exit(1)
	}
	rdb := redis.NewClient(opt)
	defer func() { _ = rdb.Close() }()

	conn, ch, err := queue.DialAndChannel(cfg.AMQPURL)
	if err != nil {
		log.Error("rabbitmq", "err", err)
		os.Exit(1)
	}
	defer func() { _ = ch.Close(); _ = conn.Close() }()

	switch os.Getenv("GIN_MODE") {
	case "release":
		gin.SetMode(gin.ReleaseMode)
	case "test":
		gin.SetMode(gin.TestMode)
	}

	srv := &httpapi.Server{
		Queries:   db.New(pool),
		Redis:     rdb,
		Publisher: amqpPublisher{ch: ch},
		Treasury: &treasury.Client{
			BaseURL: cfg.TreasuryBaseURL,
			HTTPClient: &http.Client{
				Timeout: 30 * time.Second,
			},
		},
	}

	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	srv.Register(r)

	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
	}

	go func() {
		log.Info("http listening", "addr", cfg.HTTPAddr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("listen", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown", "err", err)
	}
}

func runWorker() {
	cfg := config.FromEnv()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := appmigrate.Up(cfg.DatabaseURL, cfg.MigrationsPath); err != nil {
		log.Error("migrate", "err", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
		<-stop
		cancel()
	}()

	if err := queue.RunConsumer(ctx, cfg.AMQPURL, cfg.DatabaseURL, log); err != nil && err != context.Canceled {
		log.Error("worker", "err", err)
		os.Exit(1)
	}
}
