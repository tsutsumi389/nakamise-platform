// Package local は、手元の環境に呼び出し元を決めてつなぐ。seed と e2e で使う。
package local

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"

	"connectrpc.com/connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1/catalogv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/inventory/v1/inventoryv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1/orderv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/payment/v1/paymentv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1/sellerv1connect"
)

func port(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return "http://127.0.0.1:" + v
	}
	return "http://127.0.0.1:" + fallback
}

// 手元の環境の入口。
var (
	Gateway    = port("GATEWAY_PORT", "18080")
	DevAuth    = port("DEVAUTH_PORT", "18081")
	Storefront = port("STOREFRONT_PORT", "13000")
)

// Clients は、1人の呼び出し元としてつないだAPI。
type Clients struct {
	Seller    sellerv1connect.SellerServiceClient
	Catalog   catalogv1connect.CatalogServiceClient
	Inventory inventoryv1connect.InventoryServiceClient
	Order     orderv1connect.OrderServiceClient
	Payment   paymentv1connect.PaymentServiceClient
}

// Seller は、shops に所属する出店者としてつなぐ。
func Seller(ctx context.Context, subject string, shops ...string) (Clients, error) {
	return login(ctx, url.Values{"sub": {subject}, "kind": {"seller"}, "shop": shops})
}

// Member は、お客さまとしてつなぐ。
func Member(ctx context.Context, subject string) (Clients, error) {
	return login(ctx, url.Values{"sub": {subject}, "kind": {"member"}})
}

// Admin は、運営の管理者としてつなぐ。
func Admin(ctx context.Context) (Clients, error) {
	return login(ctx, url.Values{"sub": {"admin"}, "kind": {"staff"}, "role": {"admin"}})
}

func login(ctx context.Context, q url.Values) (Clients, error) {
	auth, err := Auth(ctx, q)
	if err != nil {
		return Clients{}, err
	}
	return Clients{
		Seller:    sellerv1connect.NewSellerServiceClient(http.DefaultClient, Gateway, auth),
		Catalog:   catalogv1connect.NewCatalogServiceClient(http.DefaultClient, Gateway, auth),
		Inventory: inventoryv1connect.NewInventoryServiceClient(http.DefaultClient, Gateway, auth),
		Order:     orderv1connect.NewOrderServiceClient(http.DefaultClient, Gateway, auth),
		Payment:   paymentv1connect.NewPaymentServiceClient(http.DefaultClient, Gateway, auth),
	}, nil
}

// Auth は、手元用のトークンを取り、それを付けて要求を送る設定を返す。
func Auth(ctx context.Context, q url.Values) (connect.ClientOption, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, DevAuth+"/token?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	token, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("トークンを取得できませんでした: %s", res.Status)
	}
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("Authorization", "Bearer "+string(token))
			return next(ctx, req)
		}
	})), nil
}
