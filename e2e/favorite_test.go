//go:build e2e

package e2e

import (
	"crypto/rand"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	catalogv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1"
	customerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/customer/v1"
	inventoryv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/inventory/v1"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// お気に入りに入れた商品の値下げと入荷が、メールで届くことを確かめる。
func TestFavoriteNotices(t *testing.T) {
	t.Parallel()
	ctx, g, email := t.Context(), openShop(t, 1), newAccount(t)
	fan, err := local.Member(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "商品が customer に届く", 15*time.Second, func() (bool, error) {
		_, err := fan.Customer.AddFavorite(ctx, connect.NewRequest(&customerv1.AddFavoriteRequest{ProductId: g.product}))
		return err == nil, err
	})
	favorite := func() *customerv1.Favorite {
		t.Helper()
		got := must[customerv1.ListFavoritesResponse](t)(fan.Customer.ListFavorites(ctx, connect.NewRequest(&customerv1.ListFavoritesRequest{}))).GetFavorites()
		if len(got) != 1 {
			t.Fatalf("お気に入りが %d 件です", len(got))
		}
		return got[0]
	}
	eventually(t, "在庫が customer に届く", 15*time.Second, func() (bool, error) { return favorite().GetInStock(), nil })

	p := must[catalogv1.GetProductResponse](t)(g.owner.Catalog.GetProduct(ctx, connect.NewRequest(&catalogv1.GetProductRequest{ShopId: g.shop, ProductId: g.product}))).GetProduct()
	must[catalogv1.UpdateProductResponse](t)(g.owner.Catalog.UpdateProduct(ctx, connect.NewRequest(&catalogv1.UpdateProductRequest{
		ShopId: g.shop, ProductId: g.product, Content: p.GetContent(), Skus: []*catalogv1.SkuInput{{Id: g.sku, Code: "1", Name: "並", PriceYen: 900}},
	})))
	received := func(subject string) {
		t.Helper()
		eventually(t, subject, 20*time.Second, func() (bool, error) {
			got, err := mailed(email)
			return slices.Contains(got, subject), err
		})
	}
	received("お気に入りの商品が値下げされました")

	eventually(t, "最後の1つが売れる", 15*time.Second, func() (bool, error) {
		_, err := buy(ctx, member(t), "test_ok", g.sku)
		return err == nil, err
	})
	eventually(t, "売り切れが customer に届く", 15*time.Second, func() (bool, error) { return !favorite().GetInStock(), nil })
	must[inventoryv1.ReceiveStockResponse](t)(g.owner.Inventory.ReceiveStock(ctx, connect.NewRequest(&inventoryv1.ReceiveStockRequest{ShopId: g.shop, SkuId: g.sku, Quantity: 2, IdempotencyKey: rand.Text()})))
	received("お気に入りの商品が入荷しました")
}
