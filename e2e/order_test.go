//go:build e2e

package e2e

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	catalogv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1"
	inventoryv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/inventory/v1"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"
	sellerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1"

	"github.com/tsutsumi389/nakamise-platform/local"
)

type goods struct {
	shop, product, sku, email string
	owner                     local.Clients
}

// openShop は、店舗を開き、税込み1,100円の商品を1つ公開して n 個を入荷する。
func openShop(t *testing.T, n int64) goods {
	t.Helper()
	ctx, id := t.Context(), rand.Text()
	email := strings.ToLower(id) + "@example.com"
	admin, err := local.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	owner := account(t, local.Seller)
	shop := must[sellerv1.ApplyShopResponse](t)(owner.Seller.ApplyShop(ctx, connect.NewRequest(&sellerv1.ApplyShopRequest{
		Profile:        &sellerv1.ShopProfile{Name: "注文の確認用 " + id, LegalName: "確認", Address: "確認", Phone: "03-0000-0000", Email: email},
		IdempotencyKey: id,
	}))).GetShop().GetId()
	must[sellerv1.ApproveShopResponse](t)(admin.Seller.ApproveShop(ctx, connect.NewRequest(&sellerv1.ApproveShopRequest{ShopId: shop, CommissionRateBps: 1000})))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = admin.Seller.CloseShop(ctx, connect.NewRequest(&sellerv1.CloseShopRequest{ShopId: shop}))
	})
	owns(t, owner, shop)
	must[sellerv1.SetShippingRuleResponse](t)(owner.Seller.SetShippingRule(ctx, connect.NewRequest(&sellerv1.SetShippingRuleRequest{ShopId: shop, ShippingRule: &sellerv1.ShippingRule{FlatFeeYen: 500}})))
	category := must[catalogv1.ListCategoriesResponse](t)(admin.Catalog.ListCategories(ctx, connect.NewRequest(&catalogv1.ListCategoriesRequest{}))).GetCategories()[0].GetId()
	var p *catalogv1.Product
	eventually(t, "承認が catalog に届く", 15*time.Second, func() (bool, error) {
		res, err := owner.Catalog.CreateProduct(ctx, connect.NewRequest(&catalogv1.CreateProductRequest{
			ShopId: shop, IdempotencyKey: id, Skus: []*catalogv1.SkuInput{{Code: "1", Name: "並", PriceYen: 1100}},
			Content: &catalogv1.ProductContent{Name: "注文の確認用 " + id, CategoryId: category, TaxCategory: catalogv1.TaxCategory_TAX_CATEGORY_STANDARD},
		}))
		if err != nil {
			return false, err
		}
		p = res.Msg.GetProduct()
		return true, nil
	})
	must[catalogv1.SubmitProductResponse](t)(owner.Catalog.SubmitProduct(ctx, connect.NewRequest(&catalogv1.SubmitProductRequest{ShopId: shop, ProductId: p.GetId()})))
	must[catalogv1.ApproveProductResponse](t)(admin.Catalog.ApproveProduct(ctx, connect.NewRequest(&catalogv1.ApproveProductRequest{ShopId: shop, ProductId: p.GetId()})))
	g := goods{shop, p.GetId(), p.GetSkus()[0].GetId(), email, owner}
	eventually(t, "SKUが inventory に届く", 15*time.Second, func() (bool, error) {
		_, err := owner.Inventory.ReceiveStock(ctx, connect.NewRequest(&inventoryv1.ReceiveStockRequest{ShopId: shop, SkuId: g.sku, Quantity: n, IdempotencyKey: id}))
		return err == nil, err
	})
	return g
}

func available(t *testing.T, c local.Clients, sku string) int64 {
	t.Helper()
	res := must[inventoryv1.BatchGetAvailabilityResponse](t)(c.Inventory.BatchGetAvailability(t.Context(), connect.NewRequest(&inventoryv1.BatchGetAvailabilityRequest{SkuIds: []string{sku}})))
	return res.GetAvailabilities()[0].GetAvailable()
}

// account は、新しい人を登録し、login の画面にログインする。
func account(t *testing.T, login func(context.Context, string) (local.Clients, error)) local.Clients {
	t.Helper()
	c, err := login(t.Context(), newAccount(t))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func member(t *testing.T) local.Clients { return account(t, local.Member) }

// sellerOrder は、注文の、shop の分を返す。
func sellerOrder(t *testing.T, o *orderv1.Order, shop string) *orderv1.SellerOrder {
	t.Helper()
	for _, so := range o.GetSellerOrders() {
		if so.GetShopId() == shop {
			return so
		}
	}
	t.Fatal("店舗の注文がありません")
	return nil
}

// owns は、承認した店舗を持ち主が扱えるようになるまで待つ。
func owns(t *testing.T, c local.Clients, shop string) {
	t.Helper()
	eventually(t, "承認が identity に届く", 15*time.Second, func() (bool, error) { return c.Owns(t.Context(), shop) })
}

// buy は、skus を1つずつカートに入れて注文する。
func buy(ctx context.Context, c local.Clients, card string, skus ...string) (*orderv1.PlaceOrderResponse, error) {
	return buyWith(ctx, c, card, "", 0, skus...)
}

// buyWith は、クーポンとポイントを使って注文する。
func buyWith(ctx context.Context, c local.Clients, card, coupon string, points int64, skus ...string) (*orderv1.PlaceOrderResponse, error) {
	for _, sku := range skus {
		if _, err := c.Order.SetCartItem(ctx, connect.NewRequest(&orderv1.SetCartItemRequest{SkuId: sku, Quantity: 1})); err != nil {
			return nil, err
		}
	}
	cart, err := c.Order.GetCart(ctx, connect.NewRequest(&orderv1.GetCartRequest{CouponCode: coupon, Points: points}))
	if err != nil {
		return nil, err
	}
	req := &orderv1.PlaceOrderRequest{
		CouponCode: coupon, Points: points, ExpectedTotalYen: cart.Msg.GetCart().GetTotalYen(), PaymentMethodToken: card, ReturnUrl: local.Storefront + "/orders/return", IdempotencyKey: rand.Text(),
		ShippingAddress: &orderv1.ShippingAddress{RecipientName: "確認用", PostalCode: "1110032", Prefecture: "東京都", AddressLine1: "見本町1-1", PhoneNumber: "0300000000"},
	}
	for _, sku := range skus {
		req.Lines = append(req.Lines, &orderv1.PlaceOrderLine{SkuId: sku, Quantity: 1})
	}
	res, err := c.Order.PlaceOrder(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// 2店舗の商品を1回のテスト決済で注文し、片方だけを取り消して返金されるまでを確かめる。
func TestOrderTwoShopsThenCancelOne(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a, b, buyer := openShop(t, 3), openShop(t, 3), member(t)
	res, err := buy(ctx, buyer, "test_ok", a.sku, b.sku)
	if err != nil {
		t.Fatal(err)
	}
	o := res.GetOrder()
	if o.GetStatus() != orderv1.OrderStatus_ORDER_STATUS_CONFIRMED || len(o.GetSellerOrders()) != 2 || o.GetTotalYen() != 3200 {
		t.Fatalf("got %v", res)
	}
	if x, y := available(t, buyer, a.sku), available(t, buyer, b.sku); x != 2 || y != 2 {
		t.Fatalf("在庫が %d と %d です", x, y)
	}
	shop := must[orderv1.ListShopOrdersResponse](t)(a.owner.Order.ListShopOrders(ctx, connect.NewRequest(&orderv1.ListShopOrdersRequest{ShopId: a.shop})))
	if len(shop.GetOrders()) != 1 || shop.GetOrders()[0].GetOrderNumber() != o.GetNumber() {
		t.Fatalf("店舗に注文が届いていません: %v", shop)
	}
	target := sellerOrder(t, o, a.shop).GetId()
	must[orderv1.CancelSellerOrderResponse](t)(buyer.Order.CancelSellerOrder(ctx, connect.NewRequest(&orderv1.CancelSellerOrderRequest{SellerOrderId: target})))
	eventually(t, "返金と在庫の戻し", 20*time.Second, func() (bool, error) {
		got, err := buyer.Order.GetOrder(ctx, connect.NewRequest(&orderv1.GetOrderRequest{OrderId: o.GetId()}))
		if err != nil {
			return false, err
		}
		var refunded int64
		for _, so := range got.Msg.GetOrder().GetSellerOrders() {
			refunded += so.GetRefundedYen()
		}
		return refunded == 1600 && available(t, buyer, a.sku) == 3, nil
	})
	if n := available(t, buyer, b.sku); n != 2 {
		t.Fatalf("取り消していない店舗の在庫が %d になりました", n)
	}
}

func TestAuthenticationAndDecline(t *testing.T) {
	t.Parallel()
	ctx, g, buyer := t.Context(), openShop(t, 2), member(t)
	res, err := buy(ctx, buyer, "test_declined", g.sku)
	if err != nil || res.GetOrder().GetStatus() != orderv1.OrderStatus_ORDER_STATUS_FAILED {
		t.Fatalf("got %v %v", res, err)
	}
	if n := available(t, buyer, g.sku); n != 2 {
		t.Fatalf("断られた注文の在庫が戻っていません: %d", n)
	}
	res, err = buy(ctx, buyer, "test_3ds", g.sku)
	if err != nil || res.GetActionUrl() == "" {
		t.Fatalf("got %v %v", res, err)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := noFollow.PostForm(res.GetActionUrl(), url.Values{"result": {"ok"}})
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if want := local.Storefront + "/orders/return?order=" + res.GetOrder().GetId(); r.Header.Get("Location") != want {
		t.Fatalf("戻り先が %s です", r.Header.Get("Location"))
	}
	// 画面に戻らなくても、注文は成立する。
	eventually(t, "成立", 40*time.Second, func() (bool, error) {
		got, err := buyer.Order.GetOrder(ctx, connect.NewRequest(&orderv1.GetOrderRequest{OrderId: res.GetOrder().GetId()}))
		return got != nil && got.Msg.GetOrder().GetStatus() == orderv1.OrderStatus_ORDER_STATUS_CONFIRMED, err
	})
}

// 在庫より多い人が同時に注文しても、在庫の数だけ成立する。
func TestNoOversell(t *testing.T) {
	t.Parallel()
	ctx, g := t.Context(), openShop(t, 5)
	buyers := make([]local.Clients, 15)
	for i := range buyers {
		buyers[i] = member(t)
	}
	var ok atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, len(buyers))
	for _, c := range buyers {
		wg.Go(func() {
			res, err := buy(ctx, c, "test_ok", g.sku)
			switch {
			case err != nil:
				errs <- err
			case res.GetOrder().GetStatus() == orderv1.OrderStatus_ORDER_STATUS_CONFIRMED:
				ok.Add(1)
			case res.GetChangedCart() == nil:
				errs <- fmt.Errorf("got %v", res)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if n := available(t, buyers[0], g.sku); ok.Load() != 5 || n != 0 {
		t.Fatalf("成立 %d 件、残り %d 個", ok.Load(), n)
	}
}
