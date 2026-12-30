//go:build e2e

package e2e

import (
	"crypto/rand"
	"testing"

	"connectrpc.com/connect"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"
	sellerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// 届け先で送料が変わり、店舗の決めた発送の期限が注文に写ることを確かめる。
func TestRegionalFeeAndShipBy(t *testing.T) {
	t.Parallel()
	ctx, g, buyer := t.Context(), openShop(t, 1), member(t)
	must[sellerv1.SetShippingRuleResponse](t)(g.owner.Seller.SetShippingRule(ctx, connect.NewRequest(&sellerv1.SetShippingRuleRequest{
		ShopId: g.shop, ShippingRule: &sellerv1.ShippingRule{FlatFeeYen: 500, RegionalFees: []*sellerv1.RegionalFee{{Prefecture: "北海道", FeeYen: 1500}}},
	})))
	must[sellerv1.SetShippingScheduleResponse](t)(g.owner.Seller.SetShippingSchedule(ctx, connect.NewRequest(&sellerv1.SetShippingScheduleRequest{
		ShopId: g.shop, ShippingSchedule: &sellerv1.ShippingSchedule{LeadDays: 2, ClosedWeekdays: []int32{0}},
	})))
	want := must[sellerv1.GetPublicShopResponse](t)(buyer.Seller.GetPublicShop(ctx, connect.NewRequest(&sellerv1.GetPublicShopRequest{ShopId: g.shop}))).GetShop().GetShipBy()
	if want == "" {
		t.Fatal("発送の期限がありません")
	}

	must[orderv1.SetCartItemResponse](t)(buyer.Order.SetCartItem(ctx, connect.NewRequest(&orderv1.SetCartItemRequest{SkuId: g.sku, Quantity: 1})))
	total := func(prefecture string) int64 {
		t.Helper()
		return must[orderv1.GetCartResponse](t)(buyer.Order.GetCart(ctx, connect.NewRequest(&orderv1.GetCartRequest{Prefecture: prefecture}))).GetCart().GetTotalYen()
	}
	if tokyo, hokkaido := total("東京都"), total("北海道"); tokyo != 1600 || hokkaido != 2600 {
		t.Fatalf("東京都が %d 円、北海道が %d 円です", tokyo, hokkaido)
	}
	res := must[orderv1.PlaceOrderResponse](t)(buyer.Order.PlaceOrder(ctx, connect.NewRequest(&orderv1.PlaceOrderRequest{
		ExpectedTotalYen: 2600, PaymentMethodToken: "test_ok", ReturnUrl: local.Storefront + "/orders/return", IdempotencyKey: rand.Text(),
		Lines:           []*orderv1.PlaceOrderLine{{SkuId: g.sku, Quantity: 1}},
		ShippingAddress: &orderv1.ShippingAddress{RecipientName: "確認用", PostalCode: "0600001", Prefecture: "北海道", AddressLine1: "見本町1-1", PhoneNumber: "0300000000"},
	})))
	if so := sellerOrder(t, res.GetOrder(), g.shop); so.GetShippingFeeYen() != 1500 || so.GetShipBy() != want {
		t.Fatalf("送料が %d 円、発送の期限が %s です。%s のはずです", so.GetShippingFeeYen(), so.GetShipBy(), want)
	}
}
