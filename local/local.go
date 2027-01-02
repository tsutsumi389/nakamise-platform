// Package local は、手元の環境に呼び出し元を決めてつなぐ。seed と e2e で使う。
package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/accounting/v1/accountingv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/analytics/v1/analyticsv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1/catalogv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/customer/v1/customerv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1/fulfillmentv1connect"
	identityv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/identity/v1"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/identity/v1/identityv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/inventory/v1/inventoryv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/notification/v1/notificationv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1/orderv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/payment/v1/paymentv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/promotion/v1/promotionv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/search/v1/searchv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1/sellerv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/settlement/v1/settlementv1connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/support/v1/supportv1connect"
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
	Identity   = port("IDENTITY_PORT", "18081")
	DevAuth    = port("DEVAUTH_PORT", "18084")
	Storefront = port("STOREFRONT_PORT", "13000")
	Portal     = port("SELLER_PORTAL_PORT", "13001")
	AdminURL   = port("ADMIN_PORT", "13002")
	SellerMCP  = port("SELLER_MCP_PORT", "13011")
	AdminMCP   = port("ADMIN_MCP_PORT", "13012")
	Mail       = port("MAIL_PORT", "18025")
	// ZITADEL は、この名前で開いたときだけ応える。
	LoginURL = strings.Replace(port("LOGIN_PORT", "18083"), "127.0.0.1", "localhost", 1)
	// LoginAdminURL は、ZITADEL の管理のAPI。ブラウザーから見える入口では通さない。
	LoginAdminURL = port("LOGIN_ADMIN_PORT", "18086")
)

// Clients は、ログインした1人としてつないだAPI。
type Clients struct {
	Seller       sellerv1connect.SellerServiceClient
	Catalog      catalogv1connect.CatalogServiceClient
	Feature      catalogv1connect.FeatureServiceClient
	ImageTests   catalogv1connect.ImageTestServiceClient
	Inventory    inventoryv1connect.InventoryServiceClient
	Order        orderv1connect.OrderServiceClient
	Payment      paymentv1connect.PaymentServiceClient
	Staff        identityv1connect.StaffServiceClient
	Fulfillment  fulfillmentv1connect.FulfillmentServiceClient
	Customer     customerv1connect.CustomerServiceClient
	Notification notificationv1connect.NotificationServiceClient
	Settlement   settlementv1connect.SettlementServiceClient
	Accounting   accountingv1connect.AccountingServiceClient
	Analytics    analyticsv1connect.AnalyticsServiceClient
	Experiments  analyticsv1connect.ExperimentServiceClient
	Promotion    promotionv1connect.PromotionServiceClient
	Search       searchv1connect.SearchServiceClient
	Words        searchv1connect.WordServiceClient
	Support      supportv1connect.SupportServiceClient

	session *session
}

// Seller は、出店者の画面にログインした人としてつなぐ。
func Seller(ctx context.Context, email string) (Clients, error) {
	return login(ctx, "seller-portal", email)
}

// Member は、購入画面にログインした人としてつなぐ。
func Member(ctx context.Context, email string) (Clients, error) {
	return login(ctx, "storefront", email)
}

// Admin は、運営の画面にログインした管理者としてつなぐ。
func Admin(ctx context.Context) (Clients, error) {
	if err := EnsureAccount(ctx, AdminEmail, "運営", "太郎"); err != nil {
		return Clients{}, err
	}
	return login(ctx, "admin", AdminEmail)
}

// AdminEmail は、compose.yaml の FIRST_ADMIN_EMAIL と同じにする。
const AdminEmail = "admin@example.com"

// login は、画面のサーバーと同じ手順で identity にログインする。
func login(ctx context.Context, screen, email string) (Clients, error) {
	id := identityv1connect.NewLoginServiceClient(http.DefaultClient, Identity, authorize(func(context.Context) (string, error) {
		r := http.Request{Header: http.Header{}}
		r.SetBasicAuth(screen, "local-only")
		return r.Header.Get("Authorization"), nil
	}))
	started, err := id.StartLogin(ctx, connect.NewRequest(&identityv1.StartLoginRequest{}))
	if err != nil {
		return Clients{}, err
	}
	back, err := PassLogin(ctx, started.Msg.GetAuthorizationUrl(), email)
	if err != nil {
		return Clients{}, err
	}
	done, err := id.CompleteLogin(ctx, connect.NewRequest(&identityv1.CompleteLoginRequest{
		LoginToken: started.Msg.GetLoginToken(), Code: back.Query().Get("code"), State: back.Query().Get("state"),
	}))
	if err != nil {
		return Clients{}, err
	}
	if done.Msg.GetSecondFactor() != nil {
		return Clients{}, errors.New("二段階認証が要ります。seed と e2e は、REQUIRE_STAFF_MFA を付けずに make up した環境で動かしてください")
	}
	s := &session{login: id, token: done.Msg.GetSessionToken(), access: done.Msg.GetAccessToken(), viewer: done.Msg.GetViewer()}
	auth := authorize(s.authorization)
	return Clients{
		Seller:       sellerv1connect.NewSellerServiceClient(http.DefaultClient, Gateway, auth),
		Catalog:      catalogv1connect.NewCatalogServiceClient(http.DefaultClient, Gateway, auth),
		Feature:      catalogv1connect.NewFeatureServiceClient(http.DefaultClient, Gateway, auth),
		ImageTests:   catalogv1connect.NewImageTestServiceClient(http.DefaultClient, Gateway, auth),
		Inventory:    inventoryv1connect.NewInventoryServiceClient(http.DefaultClient, Gateway, auth),
		Order:        orderv1connect.NewOrderServiceClient(http.DefaultClient, Gateway, auth),
		Payment:      paymentv1connect.NewPaymentServiceClient(http.DefaultClient, Gateway, auth),
		Staff:        identityv1connect.NewStaffServiceClient(http.DefaultClient, Gateway, auth),
		Fulfillment:  fulfillmentv1connect.NewFulfillmentServiceClient(http.DefaultClient, Gateway, auth),
		Customer:     customerv1connect.NewCustomerServiceClient(http.DefaultClient, Gateway, auth),
		Notification: notificationv1connect.NewNotificationServiceClient(http.DefaultClient, Gateway, auth),
		Settlement:   settlementv1connect.NewSettlementServiceClient(http.DefaultClient, Gateway, auth),
		Accounting:   accountingv1connect.NewAccountingServiceClient(http.DefaultClient, Gateway, auth),
		Analytics:    analyticsv1connect.NewAnalyticsServiceClient(http.DefaultClient, Gateway, auth),
		Experiments:  analyticsv1connect.NewExperimentServiceClient(http.DefaultClient, Gateway, auth),
		Promotion:    promotionv1connect.NewPromotionServiceClient(http.DefaultClient, Gateway, auth),
		Search:       searchv1connect.NewSearchServiceClient(http.DefaultClient, Gateway, auth),
		Words:        searchv1connect.NewWordServiceClient(http.DefaultClient, Gateway, auth),
		Support:      supportv1connect.NewSupportServiceClient(http.DefaultClient, Gateway, auth),
		session:      s,
	}, nil
}

// Renew は、期限を待たずにトークンを取り直す。ログインが終わっていれば失敗する。
func (c Clients) Renew(ctx context.Context) error {
	c.session.mu.Lock()
	defer c.session.mu.Unlock()
	return c.session.renew(ctx)
}

// session は、ログインを続け、期限の近いトークンを取り直す。
type session struct {
	login identityv1connect.LoginServiceClient
	token string

	mu     sync.Mutex
	access *identityv1.AccessToken
	viewer *identityv1.Viewer
}

func (s *session) authorization(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Until(s.access.GetExpiresAt().AsTime()) < time.Minute {
		if err := s.renew(ctx); err != nil {
			return "", err
		}
	}
	return "Bearer " + s.access.GetValue(), nil
}

func (s *session) renew(ctx context.Context) error {
	res, err := s.login.IssueToken(ctx, connect.NewRequest(&identityv1.IssueTokenRequest{SessionToken: s.token}))
	if err != nil {
		return err
	}
	s.access, s.viewer = res.Msg.GetAccessToken(), res.Msg.GetViewer()
	return nil
}

// Owns は、shop を扱えるかを返す。承認が identity に届くまでは false になる。
func (c Clients) Owns(ctx context.Context, shop string) (bool, error) {
	c.session.mu.Lock()
	defer c.session.mu.Unlock()
	if slices.Contains(c.session.viewer.GetShopIds(), shop) {
		return true, nil
	}
	err := c.session.renew(ctx)
	return slices.Contains(c.session.viewer.GetShopIds(), shop), err
}

func authorize(value func(context.Context) (string, error)) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			v, err := value(ctx)
			if err != nil {
				return nil, err
			}
			req.Header().Set("Authorization", v)
			return next(ctx, req)
		}
	}))
}

// SampleAuth は、見本のサービス用に、好きな権限のトークンを付けて要求を送る設定を返す。
func SampleAuth(ctx context.Context, q url.Values) (connect.ClientOption, error) {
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
	return authorize(func(context.Context) (string, error) { return "Bearer " + string(token), nil }), nil
}
