//go:build e2e

package e2e

import (
	"crypto/rand"
	"testing"
	"time"

	"connectrpc.com/connect"
	catalogv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// 店舗が決めた選択肢に1点ずつ違う答えを付けて注文し、店舗に届くことを確かめる。
func TestGiftAndEngraving(t *testing.T) {
	t.Parallel()
	ctx, g, buyer := t.Context(), openShop(t, 3), member(t)
	p := must[catalogv1.GetProductResponse](t)(g.owner.Catalog.GetProduct(ctx, connect.NewRequest(&catalogv1.GetProductRequest{ShopId: g.shop, ProductId: g.product}))).GetProduct()
	p.Content.Options = []*catalogv1.ProductOption{
		{Name: "包装", Kind: catalogv1.OptionKind_OPTION_KIND_CHOICE, Choices: []*catalogv1.OptionChoice{{Name: "包装紙"}, {Name: "桐箱", ExtraYen: 800}}},
		{Name: "名入れ", Kind: catalogv1.OptionKind_OPTION_KIND_TEXT, Required: true, MaxLength: 5, ExtraYen: 500},
	}
	k := p.GetSkus()[0]
	must[catalogv1.UpdateProductResponse](t)(g.owner.Catalog.UpdateProduct(ctx, connect.NewRequest(&catalogv1.UpdateProductRequest{
		ShopId: g.shop, ProductId: g.product, Content: p.GetContent(), Skus: []*catalogv1.SkuInput{{Id: k.GetId(), Code: k.GetCode(), Name: k.GetName(), PriceYen: k.GetPriceYen()}},
	})))

	_, err := buyer.Order.SetCartItem(ctx, connect.NewRequest(&orderv1.SetCartItemRequest{SkuId: g.sku, Quantity: 1}))
	wantCode(t, "名入れのない注文", err, connect.CodeInvalidArgument)
	parts := []*orderv1.Customization{
		{Quantity: 2, Answers: []*orderv1.OptionAnswer{{Option: "包装", Value: "桐箱"}, {Option: "名入れ", Value: "太郎"}}},
		{Quantity: 1, Answers: []*orderv1.OptionAnswer{{Option: "名入れ", Value: "花子"}}},
	}
	must[orderv1.SetCartItemResponse](t)(buyer.Order.SetCartItem(ctx, connect.NewRequest(&orderv1.SetCartItemRequest{SkuId: g.sku, Quantity: 3, Customizations: parts})))
	// 1,100円が3点、桐箱が2点、名入れが3点と、送料500円。
	const options, total = 800*2 + 500*3, 1100*3 + 800*2 + 500*3 + 500
	res := must[orderv1.PlaceOrderResponse](t)(buyer.Order.PlaceOrder(ctx, connect.NewRequest(&orderv1.PlaceOrderRequest{
		ExpectedTotalYen: total, PaymentMethodToken: "test_ok", ReturnUrl: local.Storefront + "/orders/return", IdempotencyKey: rand.Text(),
		Lines:           []*orderv1.PlaceOrderLine{{SkuId: g.sku, Quantity: 3, Customizations: parts}},
		ShippingAddress: &orderv1.ShippingAddress{RecipientName: "確認用", PostalCode: "1110032", Prefecture: "東京都", AddressLine1: "見本町1-1", PhoneNumber: "0300000000"},
	})))
	id := sellerOrder(t, res.GetOrder(), g.shop).GetId()
	eventually(t, "店舗の画面に注文が出る", 15*time.Second, func() (bool, error) {
		r, err := g.owner.Order.GetShopOrder(ctx, connect.NewRequest(&orderv1.GetShopOrderRequest{ShopId: g.shop, SellerOrderId: id}))
		if err != nil {
			return false, err
		}
		l := r.Msg.GetOrder().GetSellerOrder().GetLines()[0]
		if c := l.GetCustomizations(); len(c) != 2 || l.GetOptionsYen() != options {
			t.Fatalf("got %v", l)
		} else if a := c[0].GetAnswers(); c[0].GetQuantity() != 2 || len(a) != 2 || a[1].GetValue() != "太郎" || !a[1].GetText() {
			t.Fatalf("got %v", c)
		}
		return true, nil
	})
}
