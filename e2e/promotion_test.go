//go:build e2e

package e2e

import (
	"crypto/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	analyticsv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/analytics/v1"
	fulfillmentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"
	promotionv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/promotion/v1"
	searchv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/search/v1"
	settlementv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/settlement/v1"
	supportv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/support/v1"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// coupon は、1時間だけ使えるクーポンを作り、コードを返す。shop が空なら、モールのクーポン。
func coupon(t *testing.T, c local.Clients, shop string, yen int64) string {
	t.Helper()
	code := rand.Text()[:12]
	must[promotionv1.CreateCouponResponse](t)(c.Promotion.CreateCoupon(t.Context(), connect.NewRequest(&promotionv1.CreateCouponRequest{ShopId: shop, Content: &promotionv1.CouponContent{
		Code: code, Name: "確認用", AmountYen: yen, MinPurchaseYen: 1000, PerMemberLimit: 1,
		StartsAt: timestamppb.New(time.Now().Add(-time.Minute)), EndsAt: timestamppb.New(time.Now().Add(time.Hour)),
	}})))
	return code
}

// deliver は、店舗の注文を発送し、配達済みにする。
func deliver(t *testing.T, g goods, sellerOrderID string) {
	t.Helper()
	ctx := t.Context()
	eventually(t, "発送", 15*time.Second, func() (bool, error) {
		_, err := g.owner.Fulfillment.ShipShipment(ctx, connect.NewRequest(&fulfillmentv1.ShipShipmentRequest{
			ShopId: g.shop, SellerOrderId: sellerOrderID, Carrier: fulfillmentv1.Carrier_CARRIER_YAMATO, TrackingNumber: "1234-5678-9012",
		}))
		return err == nil, err
	})
	must[fulfillmentv1.MarkDeliveredResponse](t)(g.owner.Fulfillment.MarkDelivered(ctx, connect.NewRequest(&fulfillmentv1.MarkDeliveredRequest{ShopId: g.shop, SellerOrderId: sellerOrderID})))
}

// 店舗のクーポンでの注文、もらったポイントとモールのクーポンでの注文、取消での戻し、店舗への支払いまでを通しで確かめる。
func TestCouponAndPoints(t *testing.T) {
	t.Parallel()
	ctx, a, b, buyer := t.Context(), openShop(t, 5), openShop(t, 5), member(t)
	admin, err := local.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	points := func() int64 {
		t.Helper()
		return must[promotionv1.GetPointsResponse](t)(buyer.Promotion.GetPoints(ctx, connect.NewRequest(&promotionv1.GetPointsRequest{}))).GetBalance()
	}

	shopCode := coupon(t, a.owner, a.shop, 100)
	res, err := buyWith(ctx, buyer, "test_ok", shopCode, 0, a.sku)
	if err != nil {
		t.Fatal(err)
	}
	first := sellerOrder(t, res.GetOrder(), a.shop)
	if res.GetOrder().GetTotalYen() != 1500 || first.GetDiscountYen() != 100 || first.GetTotalYen() != 1500 {
		t.Fatalf("店舗のクーポンが効いていません: %v", res)
	}
	if res, err := buyWith(ctx, buyer, "test_ok", shopCode, 0, a.sku); err != nil || res.GetChangedCart().GetCouponIssue() != orderv1.CouponIssue_COUPON_ISSUE_USED_UP {
		t.Fatalf("使い終わったクーポンで注文できます: %v %v", res, err)
	}
	deliver(t, a, first.GetId())
	eventually(t, "1,500円の1%のポイント", 30*time.Second, func() (bool, error) { return points() == 15, nil })

	// 店舗の売上は減らさず、カードで支払う額だけを 200 円と 15 ポイント減らす。
	res, err = buyWith(ctx, buyer, "test_ok", coupon(t, admin, "", 200), 15, a.sku, b.sku)
	if err != nil {
		t.Fatal(err)
	}
	o := res.GetOrder()
	if o.GetStatus() != orderv1.OrderStatus_ORDER_STATUS_CONFIRMED || o.GetTotalYen() != 2985 || sellerOrder(t, o, a.shop).GetTotalYen() != 1600 || points() != 0 {
		t.Fatalf("モールのクーポンとポイントが効いていません: %v", res)
	}
	canceled := sellerOrder(t, o, b.shop)
	must[orderv1.CancelSellerOrderResponse](t)(buyer.Order.CancelSellerOrder(ctx, connect.NewRequest(&orderv1.CancelSellerOrderRequest{SellerOrderId: canceled.GetId()})))
	card := canceled.GetTotalYen() - canceled.GetMallDiscountYen() - canceled.GetPoints()
	eventually(t, "カードへの返金とポイントの戻し", 20*time.Second, func() (bool, error) {
		got, err := buyer.Order.GetOrder(ctx, connect.NewRequest(&orderv1.GetOrderRequest{OrderId: o.GetId()}))
		if err != nil {
			return false, err
		}
		return sellerOrder(t, got.Msg.GetOrder(), b.shop).GetRefundedYen() == card && points() == canceled.GetPoints(), nil
	})

	// 店舗が受け取るのは、店舗のクーポンだけを引いた 1,500 円と、値引きのない 1,600 円から、10%の手数料を引いた額。
	deliver(t, a, sellerOrder(t, o, a.shop).GetId())
	eventually(t, "店舗への支払額", 20*time.Second, func() (bool, error) {
		r, err := a.owner.Settlement.GetBalance(ctx, connect.NewRequest(&settlementv1.GetBalanceRequest{ShopId: a.shop}))
		if err != nil {
			return false, err
		}
		if r.Msg.GetReadyYen() == 2790 {
			return true, nil
		}
		// 並んで動く別の確認が、先に全店舗を締めることがある。
		list, err := a.owner.Settlement.ListSettlements(ctx, connect.NewRequest(&settlementv1.ListSettlementsRequest{ShopId: a.shop}))
		if err != nil {
			return false, err
		}
		sum := r.Msg.GetReadyYen()
		for _, s := range list.Msg.GetSettlements() {
			sum += s.GetPayoutYen()
		}
		return sum == 2790, nil
	})
}

// 届いた商品のレビューが検索に、売上が分析に届き、問い合わせが店舗と運営に届くまでを通しで確かめる。
func TestReviewMessageAndAnalytics(t *testing.T) {
	t.Parallel()
	ctx, g, email := t.Context(), openShop(t, 3), newAccount(t)
	buyer, err := local.Member(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := local.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := buy(ctx, buyer, "test_ok", g.sku)
	if err != nil {
		t.Fatal(err)
	}
	so := sellerOrder(t, res.GetOrder(), g.shop)
	review := connect.NewRequest(&supportv1.PostReviewRequest{OrderId: res.GetOrder().GetId(), SellerOrderId: so.GetId(), ProductId: g.product, Rating: 4, Body: "使いやすいです"})
	if _, err := buyer.Support.PostReview(ctx, review); err == nil {
		t.Fatal("届く前にレビューを書けます")
	}
	deliver(t, g, so.GetId())
	eventually(t, "配達の後のレビュー", 15*time.Second, func() (bool, error) {
		_, err := buyer.Support.PostReview(ctx, review)
		return err == nil, err
	})
	eventually(t, "評価が検索に届く", 15*time.Second, func() (bool, error) {
		r, err := buyer.Search.SearchProducts(ctx, connect.NewRequest(&searchv1.SearchProductsRequest{ShopId: g.shop, MinRatingX10: 40, InStockOnly: true}))
		return err == nil && len(r.Msg.GetProducts()) == 1 && r.Msg.GetProducts()[0].GetRatingX10() == 40, err
	})

	thread := must[supportv1.StartThreadResponse](t)(buyer.Support.StartThread(ctx, connect.NewRequest(&supportv1.StartThreadRequest{
		OrderId: res.GetOrder().GetId(), SellerOrderId: so.GetId(), Subject: "箱について", Body: "箱はありますか", IdempotencyKey: rand.Text(),
	}))).GetThread().GetId()
	get := connect.NewRequest(&supportv1.GetThreadRequest{ThreadId: thread})
	if _, err := admin.Support.GetThread(ctx, get); err == nil {
		t.Fatal("相談されていないやり取りを、運営が読めます")
	}
	must[supportv1.SendMessageResponse](t)(g.owner.Support.SendMessage(ctx, connect.NewRequest(&supportv1.SendMessageRequest{ThreadId: thread, Body: "あります", IdempotencyKey: rand.Text()})))
	eventually(t, "メッセージのメール", 20*time.Second, func() (bool, error) {
		has := func(email string) (bool, error) {
			got, err := mailed(email)
			return slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "メッセージ") }), err
		}
		toBuyer, err := has(email)
		if err != nil {
			return false, err
		}
		toShop, err := has(g.email)
		return toBuyer && toShop, err
	})
	must[supportv1.EscalateThreadResponse](t)(buyer.Support.EscalateThread(ctx, connect.NewRequest(&supportv1.EscalateThreadRequest{ThreadId: thread, Body: "間に入ってください"})))
	if n := len(must[supportv1.GetThreadResponse](t)(admin.Support.GetThread(ctx, get)).GetMessages()); n != 3 {
		t.Fatalf("運営に見える連絡が %d 件です", n)
	}
	must[supportv1.ResolveThreadResponse](t)(admin.Support.ResolveThread(ctx, connect.NewRequest(&supportv1.ResolveThreadRequest{ThreadId: thread, Body: "確認しました"})))

	today := time.Now().In(time.FixedZone("JST", 9*60*60))
	period := &analyticsv1.Period{From: today.AddDate(0, 0, -1).Format(time.DateOnly), To: today.AddDate(0, 0, 1).Format(time.DateOnly)}
	eventually(t, "売上が分析に届く", 15*time.Second, func() (bool, error) {
		r, err := g.owner.Analytics.GetShopReport(ctx, connect.NewRequest(&analyticsv1.GetShopReportRequest{ShopId: g.shop, Period: period}))
		return err == nil && r.Msg.GetTotals().GetSalesYen() == 1600 && r.Msg.GetTotals().GetBuyers() == 1, err
	})
	customers := must[analyticsv1.GetShopCustomersResponse](t)(g.owner.Analytics.GetShopCustomers(ctx, connect.NewRequest(&analyticsv1.GetShopCustomersRequest{ShopId: g.shop, Period: period})))
	if s := customers.GetSales(); s.GetFirstOrders() != 1 || s.GetFirstSalesYen() != 1600 || s.GetRepeatOrders() != 0 || customers.GetSegments()[0].GetBuyers() != 1 {
		t.Fatalf("お客さまの集計が違います: %v", customers)
	}
	eventually(t, "商品がカテゴリと一緒に売れ筋に出る", 15*time.Second, func() (bool, error) {
		req := &analyticsv1.ListProductRankingRequest{Period: period, PageSize: 100}
		for {
			r, err := admin.Analytics.ListProductRanking(ctx, connect.NewRequest(req))
			if err != nil {
				return false, err
			}
			if slices.ContainsFunc(r.Msg.GetProducts(), func(p *analyticsv1.RankedProduct) bool {
				return p.GetProductId() == g.product && p.GetCategoryId() != "" && p.GetBuyers() == 1
			}) {
				return true, nil
			}
			if req.PageToken = r.Msg.GetNextPageToken(); req.PageToken == "" {
				return false, nil
			}
		}
	})
	_, err = g.owner.Analytics.ListProductRanking(ctx, connect.NewRequest(&analyticsv1.ListProductRankingRequest{Period: period}))
	wantCode(t, "店舗が見る全店舗の売れ筋", err, connect.CodePermissionDenied)
	_, err = g.owner.Analytics.GetMallReport(ctx, connect.NewRequest(&analyticsv1.GetMallReportRequest{Period: period}))
	wantCode(t, "店舗が見るモールの集計", err, connect.CodePermissionDenied)
}
