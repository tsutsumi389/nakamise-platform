//go:build e2e

package e2e

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"
	paymentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/payment/v1"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// 運営が注文を番号で探し、店舗の分を取り消し、返金の記録まで見られることを確かめる。
func TestStaffFindsAndCancelsOrder(t *testing.T) {
	t.Parallel()
	ctx, g, buyer := t.Context(), openShop(t, 1), member(t)
	placed, err := buy(ctx, buyer, "test_ok", g.sku)
	if err != nil {
		t.Fatal(err)
	}
	o := placed.GetOrder()
	search := connect.NewRequest(&orderv1.SearchOrdersRequest{OrderNumber: o.GetNumber()})
	_, err = g.owner.Order.SearchOrders(ctx, search)
	wantCode(t, "店舗が注文を探す", err, connect.CodePermissionDenied)

	admin, err := local.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := must[orderv1.SearchOrdersResponse](t)(admin.Order.SearchOrders(ctx, connect.NewRequest(search.Msg))).GetOrders()
	if len(found) != 1 || found[0].GetId() != o.GetId() || found[0].GetShippingAddress() != nil {
		t.Fatalf("got %v", found)
	}
	seen := must[orderv1.InspectOrderResponse](t)(admin.Order.InspectOrder(ctx, connect.NewRequest(&orderv1.InspectOrderRequest{OrderId: o.GetId()})))
	if seen.GetOrder().GetShippingAddress().GetPostalCode() != "1110032" {
		t.Fatalf("got %v", seen)
	}
	eventually(t, "運営の取消", 15*time.Second, func() (bool, error) {
		_, err := admin.Order.CancelShopOrder(ctx, connect.NewRequest(&orderv1.CancelShopOrderRequest{ShopId: g.shop, SellerOrderId: sellerOrder(t, o, g.shop).GetId(), Reason: "店舗と連絡が取れないため"}))
		return err == nil, err
	})
	eventually(t, "返金の記録", 20*time.Second, func() (bool, error) {
		res, err := admin.Payment.GetPayment(ctx, connect.NewRequest(&paymentv1.GetPaymentRequest{PaymentId: seen.GetPaymentId()}))
		if err != nil {
			return false, err
		}
		r := res.Msg.GetPayment().GetRefunds()
		return len(r) == 1 && r[0].GetStatus() == paymentv1.RefundStatus_REFUND_STATUS_SUCCEEDED && r[0].GetAmountYen() == 1600, nil
	})
}
