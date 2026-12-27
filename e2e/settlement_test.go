//go:build e2e

package e2e

import (
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	accountingv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/accounting/v1"
	fulfillmentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1"
	sellerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1"
	settlementv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/settlement/v1"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// 手数料率の変更から、注文、配達、請求書、締め、送金、会計の記録までを通しで確かめる。
func TestSettleAndPayOut(t *testing.T) {
	t.Parallel()
	ctx, g, buyer := t.Context(), openShop(t, 3), member(t)
	admin, err := local.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	must[sellerv1.SetCommissionRateResponse](t)(admin.Seller.SetCommissionRate(ctx, connect.NewRequest(&sellerv1.SetCommissionRateRequest{ShopId: g.shop, CommissionRateBps: 500})))
	res, err := buy(ctx, buyer, "test_ok", g.sku)
	if err != nil {
		t.Fatal(err)
	}
	id := sellerOrder(t, res.GetOrder(), g.shop).GetId()
	eventually(t, "発送", 15*time.Second, func() (bool, error) {
		_, err := g.owner.Fulfillment.ShipShipment(ctx, connect.NewRequest(&fulfillmentv1.ShipShipmentRequest{
			ShopId: g.shop, SellerOrderId: id, Carrier: fulfillmentv1.Carrier_CARRIER_YAMATO, TrackingNumber: "1234-5678-9012",
		}))
		return err == nil, err
	})
	eventually(t, "請求書", 15*time.Second, func() (bool, error) {
		r, err := buyer.Accounting.GetInvoice(ctx, connect.NewRequest(&accountingv1.GetInvoiceRequest{SellerOrderId: id}))
		if err != nil {
			return false, err
		}
		v := r.Msg.GetInvoice()
		return v.GetTotalYen() == 1600 && len(v.GetTaxes()) == 1 && v.GetTaxes()[0].GetTaxYen() == 145, nil
	})
	if _, err := member(t).Accounting.GetInvoice(ctx, connect.NewRequest(&accountingv1.GetInvoiceRequest{SellerOrderId: id})); err == nil {
		t.Fatal("ほかの人が請求書を読めます")
	}

	must[fulfillmentv1.MarkDeliveredResponse](t)(g.owner.Fulfillment.MarkDelivered(ctx, connect.NewRequest(&fulfillmentv1.MarkDeliveredRequest{ShopId: g.shop, SellerOrderId: id})))
	// 売上は送料込みの1,600円、手数料は5%の80円。
	const payout = 1520
	eventually(t, "売上が締められるようになる", 15*time.Second, func() (bool, error) {
		r, err := g.owner.Settlement.GetBalance(ctx, connect.NewRequest(&settlementv1.GetBalanceRequest{ShopId: g.shop}))
		return err == nil && r.Msg.GetReadyYen() == payout, err
	})
	deposit := func() int64 {
		t.Helper()
		shops := must[accountingv1.GetBalancesResponse](t)(admin.Accounting.GetBalances(ctx, connect.NewRequest(&accountingv1.GetBalancesRequest{}))).GetShops()
		if i := slices.IndexFunc(shops, func(s *accountingv1.ShopDeposit) bool { return s.GetShopId() == g.shop }); i >= 0 {
			return shops[i].GetDepositYen()
		}
		return 0
	}
	eventually(t, "預り金に載る", 15*time.Second, func() (bool, error) { return deposit() == 1600, nil })

	must[settlementv1.CloseSettlementsResponse](t)(admin.Settlement.CloseSettlements(ctx, connect.NewRequest(&settlementv1.CloseSettlementsRequest{})))
	current := func() *settlementv1.Settlement {
		t.Helper()
		list := must[settlementv1.ListSettlementsResponse](t)(g.owner.Settlement.ListSettlements(ctx, connect.NewRequest(&settlementv1.ListSettlementsRequest{ShopId: g.shop}))).GetSettlements()
		if len(list) != 1 {
			t.Fatalf("支払明細が %d 件です", len(list))
		}
		return list[0]
	}
	s := current()
	if s.GetStatus() != settlementv1.SettlementStatus_SETTLEMENT_STATUS_CLOSED || s.GetPayoutYen() != payout || s.GetCommissionYen() != 80 {
		t.Fatalf("支払明細が正しくありません: %v", s)
	}
	approve := connect.NewRequest(&settlementv1.ApproveSettlementRequest{ShopId: g.shop, SettlementId: s.GetId()})
	_, err = g.owner.Settlement.ApproveSettlement(ctx, approve)
	wantCode(t, "店舗が認める支払い", err, connect.CodePermissionDenied)
	must[settlementv1.ApproveSettlementResponse](t)(admin.Settlement.ApproveSettlement(ctx, approve))
	eventually(t, "送金", 20*time.Second, func() (bool, error) {
		return current().GetStatus() == settlementv1.SettlementStatus_SETTLEMENT_STATUS_PAID, nil
	})
	paid := time.Now()
	eventually(t, "送金が会計に載る", 15*time.Second, func() (bool, error) { return deposit() == 0, nil })
	eventually(t, "締めと送金のメール", 20*time.Second, func() (bool, error) {
		got, err := mailed(g.email)
		return slices.Contains(got, "支払明細ができました") && slices.Contains(got, "売上を送金しました"), err
	})
	// 突き合わせは10秒ごとに、10秒より前の取引を調べる。
	eventually(t, "決済代行の記録と合う", time.Minute, func() (bool, error) {
		r, err := admin.Accounting.ListDiscrepancies(ctx, connect.NewRequest(&accountingv1.ListDiscrepanciesRequest{}))
		if err != nil {
			return false, err
		}
		return len(r.Msg.GetDiscrepancies()) == 0 && r.Msg.GetCheckedAt().AsTime().After(paid.Add(12*time.Second)), nil
	})
}
