package test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/viethung213/gym-companion/internal/gamification"
	"github.com/viethung213/gym-companion/internal/gamification/application/query"
	"github.com/viethung213/gym-companion/internal/gamification/infrastructure/persistence"
	gamgrpc "github.com/viethung213/gym-companion/internal/gamification/transport/grpc"
	"github.com/viethung213/gym-companion/internal/shared/database"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
)

func TestShopBrowserFixture(t *testing.T) {
	port := os.Getenv("FITAI_SHOP_BROWSER_PORT")
	if port == "" {
		t.Skip("manual browser fixture requires FITAI_SHOP_BROWSER_PORT")
	}
	f := newShopFixture(t)
	a := f.seed(t, 5, time.Now().UTC().Format(time.DateOnly), 100)
	b := f.seed(t, 1, time.Now().UTC().Format(time.DateOnly), 15)
	gormDB, err := database.OpenGorm(f.db, nil)
	mustShop(t, err)

	server := connect.NewServer()
	gamification.RegisterConnectHandler(server, gamgrpc.NewHandler(nil, nil,
		query.NewGetStreakHandler(f.streaks).WithDayClosing(), nil, nil, nil,
	).WithShop(f.shop).WithWalletHandlers(
		query.NewGetWalletHandler(persistence.NewGormUserWalletRepository(gormDB)), nil, nil, nil,
	))
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	fixture := http.Server{
		ReadHeaderTimeout: time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			var id string
			switch req.Header.Get("Authorization") {
			case "Bearer shop-check-a":
				id = a
			case "Bearer shop-check-b":
				id = b
			default:
				http.Error(w, "test session is missing", http.StatusUnauthorized)
				return
			}
			ctx := context.WithValue(req.Context(), middleware.UserIDKey, id)
			mux.ServeHTTP(w, req.WithContext(ctx))
		}),
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	mustShop(t, err)
	defer listener.Close()
	t.Logf("Shop browser fixture at %s. Author %s, viewer %s", listener.Addr(), a, b)
	if err := fixture.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		mustShop(t, err)
	}
}
