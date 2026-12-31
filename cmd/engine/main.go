package main

import (
	"context"

	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"inshopa.ir/engine/internal/database"
	"inshopa.ir/engine/internal/host"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: engine release | migrate | shops [list | info ID | create --name NAME] | dashboard pair|status|revoke --shop ID | serve | worker")
	}
	if len(args) == 1 && args[0] == "release" {
		return json.NewEncoder(os.Stdout).Encode(host.Runtime())
	}
	dsn := os.Getenv("ENGINE_DATABASE_URL")
	if dsn == "" {
		pass, err := os.ReadFile("/run/secrets/pg_password")
		if err != nil {
			return errors.New("set ENGINE_DATABASE_URL or supply the database password file")
		}
		databaseName := os.Getenv("PGDATABASE")
		if databaseName == "" {
			databaseName = "engine"
		}
		if !host.ValidShopID(databaseName) {
			return errors.New("invalid database name")
		}
		dsn = (&url.URL{Scheme: "postgres", Host: "postgres", Path: "/" + databaseName, User: url.UserPassword("engine", strings.TrimSpace(string(pass))), RawQuery: "sslmode=disable"}).String()
	}
	db, err := database.Open(dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	switch args[0] {
	case "dashboard":
		return host.DashboardCLI(ctx, db, args[1:])
	case "migrate":
		if len(args) == 2 {
			return database.Run(ctx, db, args[1])
		}
		if len(args) != 1 {
			return errors.New("invalid migration arguments")
		}
		return database.Migrate(ctx, db)
	case "shops":
		if len(args) == 4 && args[1] == "create" {
			if args[2] != "--name" || strings.TrimSpace(args[3]) == "" {
				return errors.New("invalid shop ID or name")
			}
			var shopID string
			err = db.QueryRowContext(ctx, "INSERT INTO engine.shops(id,name) VALUES(gen_random_uuid()::text,$1) RETURNING id", args[3]).Scan(&shopID)
			if err == nil {
				fmt.Println(shopID, args[3])
			}
			return err
		}
		if len(args) == 3 && args[1] == "info" {
			var name string
			if err = db.QueryRowContext(ctx, "SELECT name FROM engine.shops WHERE id=$1", args[2]).Scan(&name); err != nil {
				return err
			}
			fmt.Println(args[2], name)
			return nil
		}
		if len(args) != 1 && (len(args) != 2 || args[1] != "list") {
			return errors.New("usage: engine shops [list | info ID | create --name NAME]")
		}
		rows, e := db.QueryContext(ctx, "SELECT id,name FROM engine.shops ORDER BY id")
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var id, name string
			if e = rows.Scan(&id, &name); e != nil {
				return e
			}
			fmt.Println(id, name)
		}
		return rows.Err()
	case "serve", "worker":
		if err = database.Run(ctx, db, "status"); err != nil {
			return err
		}
	default:
		return errors.New("unknown command")
	}
	file := os.Getenv("ENGINE_CONFIG")
	if file == "" {
		file = "engine.json"
	}
	f, e := os.Open(file)
	if e != nil {
		return e
	}
	defer f.Close()
	var cfg host.Config
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err = dec.Decode(&cfg); err != nil {
		return err
	}
	if initial, ok := cfg.Shops["default"]; ok {
		var first string
		if err = db.QueryRowContext(ctx, "SELECT id FROM engine.shops WHERE settings->>'initial'='true'").Scan(&first); err != nil {
			return errors.New("initial shop unavailable, check your Engine database and migration")
		}
		if _, found := cfg.Shops[first]; found {
			return errors.New("configure the initial shop only once")
		}
		delete(cfg.Shops, "default")
		cfg.Shops[first] = initial
	}
	s, e := host.New(db, cfg)
	if e != nil {
		return e
	}
	for key := range cfg.Shops {
		var exists bool
		if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM engine.shops WHERE id=$1)", key).Scan(&exists); err != nil || !exists {
			return fmt.Errorf("run migrate and create configured shop %s first", key)
		}
	}
	if args[0] == "worker" {
		s.Work(ctx)
		return nil
	}
	if cfg.Storage.Bucket != "" {
		for n := 0; n < 12; n++ {
			if err = host.InitBucket(ctx, cfg.Storage); err == nil {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		if err != nil {
			return errors.New("storage bucket unavailable")
		}
	}
	addr := os.Getenv("ENGINE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	return s.Run(ctx, addr)
}
