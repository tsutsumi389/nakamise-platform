//go:build e2e

package e2e

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	customerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/customer/v1"
	fulfillmentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1"
	notificationv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/notification/v1"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// mailed は、email に届いたメールの件名を返す。
func mailed(email string) (subjects []string, err error) {
	res, err := http.Get(local.Mail + "/api/v1/search?query=" + url.QueryEscape("to:"+email))
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var got struct{ Messages []struct{ Subject string } }
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		return nil, err
	}
	for _, m := range got.Messages {
		subjects = append(subjects, m.Subject)
	}
	return subjects, nil
}

// 注文から、発送、メールの知らせ、返品、返金、在庫の戻しまでを通しで確かめる。
func TestShipNotifyAndReturn(t *testing.T) {
	t.Parallel()
	ctx, g, email := t.Context(), openShop(t, 3), newAccount(t)
	buyer, err := local.Member(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	res, err := buy(ctx, buyer, "test_ok", g.sku)
	if err != nil {
		t.Fatal(err)
	}
	orderID, id := res.GetOrder().GetId(), sellerOrder(t, res.GetOrder(), g.shop).GetId()
	current := func() *orderv1.SellerOrder {
		t.Helper()
		r := must[orderv1.GetOrderResponse](t)(buyer.Order.GetOrder(ctx, connect.NewRequest(&orderv1.GetOrderRequest{OrderId: orderID})))
		return sellerOrder(t, r.GetOrder(), g.shop)
	}

	eventually(t, "注文が fulfillment に届く", 15*time.Second, func() (bool, error) {
		_, err := g.owner.Fulfillment.StartPacking(ctx, connect.NewRequest(&fulfillmentv1.StartPackingRequest{ShopId: g.shop, SellerOrderId: id}))
		return err == nil, err
	})
	// 準備を始めた注文は、order にまだ届いていなくても、お客さまからは取り消せない。
	_, err = buyer.Order.CancelSellerOrder(ctx, connect.NewRequest(&orderv1.CancelSellerOrderRequest{SellerOrderId: id}))
	wantCode(t, "準備を始めた注文の取消", err, connect.CodeFailedPrecondition)

	must[fulfillmentv1.ShipShipmentResponse](t)(g.owner.Fulfillment.ShipShipment(ctx, connect.NewRequest(&fulfillmentv1.ShipShipmentRequest{
		ShopId: g.shop, SellerOrderId: id, Carrier: fulfillmentv1.Carrier_CARRIER_YAMATO, TrackingNumber: "1234-5678-9012",
	})))
	eventually(t, "発送が order に届く", 15*time.Second, func() (bool, error) {
		so := current()
		return so.GetStatus() == orderv1.SellerOrderStatus_SELLER_ORDER_STATUS_SHIPPED && so.GetDelivery().GetTrackingNumber() == "123456789012" && so.GetReturnable(), nil
	})
	eventually(t, "注文と発送のメール", 20*time.Second, func() (bool, error) {
		got, err := mailed(email)
		all := strings.Join(got, "\n")
		return len(got) == 2 && strings.Contains(all, "注文") && strings.Contains(all, "発送"), err
	})

	must[orderv1.RequestReturnResponse](t)(buyer.Order.RequestReturn(ctx, connect.NewRequest(&orderv1.RequestReturnRequest{
		SellerOrderId: id, Lines: []*orderv1.RequestReturnLine{{SkuId: g.sku, Quantity: 1}},
		Reason: orderv1.ReturnReason_RETURN_REASON_DEFECTIVE, Detail: "欠けていました", IdempotencyKey: rand.Text(),
	})))
	returns := must[orderv1.ListShopReturnsResponse](t)(g.owner.Order.ListShopReturns(ctx, connect.NewRequest(&orderv1.ListShopReturnsRequest{ShopId: g.shop}))).GetReturns()
	if len(returns) != 1 {
		t.Fatalf("返品が %d 件です", len(returns))
	}
	returnID := returns[0].GetReturn().GetId()
	must[orderv1.ApproveReturnResponse](t)(g.owner.Order.ApproveReturn(ctx, connect.NewRequest(&orderv1.ApproveReturnRequest{ShopId: g.shop, ReturnId: returnID})))
	eventually(t, "返品が fulfillment に届く", 15*time.Second, func() (bool, error) {
		_, err := g.owner.Fulfillment.InspectReturn(ctx, connect.NewRequest(&fulfillmentv1.InspectReturnRequest{
			ShopId: g.shop, ReturnId: returnID, Lines: []*fulfillmentv1.InspectedLine{{SkuId: g.sku, AcceptedQuantity: 1, RestockQuantity: 1}},
		}))
		return err == nil, err
	})
	// 店舗の責任ですべてを返したので、送料の500円も返す。
	eventually(t, "返金と在庫の戻し", 20*time.Second, func() (bool, error) {
		so := current()
		return so.GetReturns()[0].GetStatus() == orderv1.ReturnStatus_RETURN_STATUS_REFUNDED && so.GetRefundedYen() == 1600 && available(t, buyer, g.sku) == 3, nil
	})
}

// 住所帳とメールの記録は、使ってよい人だけが読める。
func TestAddressBookAndMailRecordAreProtected(t *testing.T) {
	t.Parallel()
	ctx, a, b := t.Context(), member(t), member(t)
	must[customerv1.CreateAddressResponse](t)(a.Customer.CreateAddress(ctx, connect.NewRequest(&customerv1.CreateAddressRequest{
		Content:        &customerv1.AddressContent{RecipientName: "確認用", PostalCode: "1110032", Prefecture: "東京都", AddressLine1: "見本町1-1", PhoneNumber: "0300000000"},
		IdempotencyKey: rand.Text(),
	})))
	count := func(c local.Clients) int {
		t.Helper()
		return len(must[customerv1.ListAddressesResponse](t)(c.Customer.ListAddresses(ctx, connect.NewRequest(&customerv1.ListAddressesRequest{}))).GetAddresses())
	}
	if x, y := count(a), count(b); x != 1 || y != 0 {
		t.Fatalf("本人に %d 件、ほかの人に %d 件見えます", x, y)
	}
	_, err := a.Notification.ListMessages(ctx, connect.NewRequest(&notificationv1.ListMessagesRequest{}))
	wantCode(t, "会員が見るメールの記録", err, connect.CodePermissionDenied)
	admin, err := local.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	must[notificationv1.ListMessagesResponse](t)(admin.Notification.ListMessages(ctx, connect.NewRequest(&notificationv1.ListMessagesRequest{})))
}
