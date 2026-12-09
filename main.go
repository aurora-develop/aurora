package main

import (
	"context"
	"github.com/ostaddehdari/chatgptclone/internal/bootstrap"
	"github.com/ostaddehdari/chatgptclone/internal/platform"
	"github.com/ostaddehdari/chatgptclone/internal/webapp"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/g-utils/endless"
)

func main() {
	app, err := bootstrap.Init()
	if err != nil {
		panic(err)
	}
	defer app.Cleanup()
	userPlatform, err := platform.New()
	if err != nil {
		log.Fatal("platform initialization: ", err)
	}
	defer userPlatform.Close()
	if err := userPlatform.Initialize(context.Background()); err != nil {
		log.Fatal("platform migration: ", err)
	}
	userPlatform.SetEngine(app.Router)
	platformRouter := userPlatform.Handler()
	frontend := webapp.Handler()
	combined := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		// Product routes are persisted and authenticated in PostgreSQL.
		if p == "/session" || p == "/healthz" || strings.HasPrefix(p, "/panel/") || strings.HasPrefix(p, "/auth/phone") || strings.HasPrefix(p, "/auth/verify") || strings.HasPrefix(p, "/auth/reset") || strings.HasPrefix(p, "/auth/logout") || strings.HasPrefix(p, "/api/") {
			platformRouter.ServeHTTP(w, r)
			return
		}
		// Website-generated cgc_ API keys must never be treated as engine service keys.
		if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer cgc_") && (p == "/v1/models" || p == "/v1/chat/completions") {
			platformRouter.ServeHTTP(w, r)
			return
		}
		if p == "/ping" || strings.HasPrefix(p, "/v1/") || strings.HasPrefix(p, "/backend-api/") || p == "/auth/session" || p == "/auth/refresh" {
			app.Router.ServeHTTP(w, r)
			return
		}
		frontend.ServeHTTP(w, r)
	})

	host := app.Config.ServerHost
	port := app.Config.ServerPort
	if host == "" {
		host = "0.0.0.0"
	}
	if port == "" {
		port = os.Getenv("PORT")
		if port == "" {
			port = "8080"
		}
	}

	if app.Config.TLSCert != "" && app.Config.TLSKey != "" {
		_ = endless.ListenAndServeTLS(host+":"+port, app.Config.TLSCert, app.Config.TLSKey, combined)
	} else {
		_ = endless.ListenAndServe(host+":"+port, combined)
	}
}
