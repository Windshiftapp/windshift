// Command worker hosts Windshift's HTTP server in the Workers runtime.
package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"syscall/js"
	"time"

	// Workers have no system zoneinfo files for worklogs or SLA calendars.
	_ "time/tzdata"

	"windshift/deploy/cloudflare/internal/outbound"
	"windshift/internal/blobstore"
	"windshift/internal/config"
	"windshift/internal/database"
	"windshift/internal/operatorcontrols"
	"windshift/internal/server"
	"windshift/internal/utils"
	"windshift/internal/webhook"

	"github.com/syumai/workers-go"
	"github.com/syumai/workers-go/cloudflare"
	"github.com/syumai/workers-go/cloudflare/d1"
)

// The server injects the CSP nonce and bootstrap data. Workers Static Assets
// serves the remaining files without linking them into the Go module.
//
//go:embed frontend/dist/index.html
var shell embed.FS

// The launcher owns the loopback listener. Only the ordinary authenticated
// Windshift shutdown handler can send on the application's shutdown channel.
func attachLifecycle(app *server.Server, shutdown <-chan os.Signal) {
	go func() {
		<-shutdown
		cloudflare.GetBinding("STOP_LOCAL").Invoke()
	}()
	binding := js.Global().Get("context").Get("binding")
	binding.Set("shutdown", js.FuncOf(func(_ js.Value, args []js.Value) any {
		done := args[0]
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			done.Invoke(app.Shutdown(ctx) == nil)
		}()
		return nil
	}))
}

func main() {
	// The Go memory limit counts runtime-managed allocations. Leave room
	// for the module's initial data, JS, RPC messages and response buffers.
	budget := config.MemoryBudget{
		ProcessLimitMB: 128, GoLimitBytes: 40 << 20, CacheLimitMB: 12,
		ItemCacheMB: 2, PermissionCacheMB: 2, NotificationCacheMB: 3, ActivityCacheMB: 2,
		APITokenCacheMB: 1, SessionCacheMB: 1, SCIMTokenCacheMB: 1,
	}
	debug.SetMemoryLimit(budget.GoLimitBytes)
	outbound.Configure()
	shutdown := make(chan os.Signal, 1)
	cfg := config.Load(shell, shutdown)
	if policy := cloudflare.Getenv("OPERATOR_POLICY"); policy != "" {
		if err := json.Unmarshal([]byte(policy), &cfg.OperatorPolicy); err != nil {
			log.Fatal("Invalid operator policy binding")
		}
	}
	if !slices.Contains(cfg.OperatorPolicy.Deny, operatorcontrols.LDAP) {
		cfg.OperatorPolicy.Deny = append(cfg.OperatorPolicy.Deny, operatorcontrols.LDAP)
	}
	utils.SetAllowLocalConnections(cfg.AllowLocalConnections)
	resolved, err := server.ResolveSecurityConfig(cfg)
	if err != nil {
		log.Fatal(err)
	}
	cfg.AllowedHosts, cfg.AllowedPort = resolved.AllowedHosts, resolved.AllowedPort
	cfg.UseProxy, cfg.ProxyTrustMode = resolved.UseProxy, resolved.ProxyTrustMode
	attachments, err := blobstore.NewR2("ATTACHMENTS")
	if err != nil {
		log.Fatal(err)
	}
	archives, err := blobstore.NewR2("PLUGINS")
	if err != nil {
		log.Fatal(err)
	}
	cfg.Storage.LocalPath = "/tmp"
	reader, err := d1.OpenConnector("DB")
	if err != nil {
		log.Fatal(err)
	}
	writer, err := d1.OpenConnector("WRITER")
	if err != nil {
		log.Fatal(err)
	}
	db := database.NewD1DB(sql.OpenDB(connector{reader, false}), sql.OpenDB(connector{writer, true}))
	app, err := server.NewWithBindings(cfg, server.Bindings{
		Database: db, Attachments: attachments, Plugins: archives, Mail: localMail{},
		ScheduleOutbox: attachOutbox,
		MemoryBudget:   &budget,
		WebhookQueue:   webhook.PersistentQueue{Store: storeWebhook, Pending: cloudflare.GetBinding("PENDING_WEBHOOKS").Int()},
	})
	if err != nil {
		log.Fatal(err)
	}
	handler, err := app.StartEmbedded()
	if err != nil {
		log.Fatal(err)
	}
	if cloudflare.Getenv("MAIL_DOMAIN") != "" {
		attachMail(app)
	}
	attachLifecycle(app, shutdown)
	attachWebhooks(app)
	requests := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Match net/http's incoming request conventions.
		if r.Body == nil {
			r.Body = http.NoBody
		}
		r.RequestURI = r.URL.RequestURI()
		r.RemoteAddr = "127.0.0.1:0"
		r.Host = r.URL.Host
		// workerd terminates TLS. The entry point verifies the URL against
		// the configured origin. Ignore client-supplied forwarding headers.
		if r.URL.Scheme == "https" {
			r.TLS = &tls.ConnectionState{HandshakeComplete: true, ServerName: r.URL.Hostname()}
		}
		r.URL.Scheme, r.URL.Host = "", ""
		handler.ServeHTTP(w, r)
	})
	workers.ServeNonBlock(limitItemPages(requests))
	workers.Ready()
	select {}
}

// A page of hydrated items remains live until the response is handed off.
// Run at most two such reads at a time in this single-threaded isolate.
// Writes, health checks and event streams use the existing Windshift limits.
func limitItemPages(next http.Handler) http.Handler {
	pages := make(chan struct{}, 2)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && (strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/items") ||
			strings.HasPrefix(r.URL.Path, "/api/public/board/")) {
			select {
			case pages <- struct{}{}:
				defer func() { <-pages }()
			case <-r.Context().Done():
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
