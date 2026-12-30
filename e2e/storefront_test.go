//go:build e2e

package e2e

import (
	"crypto/rand"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	catalogv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1"
	inventoryv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/inventory/v1"
	sellerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// page は、購入画面を開く。cookies は、ブラウザーが覚えている値（名前=値）。
func page(t *testing.T, path string, cookies ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, local.Storefront+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cookies) > 0 {
		req.Header.Set("Cookie", strings.Join(cookies, "; "))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	// React は続く文字の間に印を入れるので、取り除いて比べる。
	return res.StatusCode, strings.ReplaceAll(string(b), "<!-- -->", "")
}

func must[T any](t *testing.T) func(*connect.Response[T], error) *T {
	return func(r *connect.Response[T], err error) *T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return r.Msg
	}
}

// 出店の申込から、商品がお客さまの画面に出て、休止で消えるまでを通しで確かめる。
func TestProductReachesStorefront(t *testing.T) {
	t.Parallel()
	ctx, id := t.Context(), rand.Text()
	admin, err := local.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	owner := account(t, local.Seller)
	shop := must[sellerv1.ApplyShopResponse](t)(owner.Seller.ApplyShop(ctx, connect.NewRequest(&sellerv1.ApplyShopRequest{
		Profile:        &sellerv1.ShopProfile{Name: "確認用の店 " + id, LegalName: "確認", Address: "確認", Phone: "03-0000-0000", Email: "e2e@example.com"},
		IdempotencyKey: id,
	}))).GetShop().GetId()
	must[sellerv1.ApproveShopResponse](t)(admin.Seller.ApproveShop(ctx, connect.NewRequest(&sellerv1.ApproveShopRequest{ShopId: shop, CommissionRateBps: 1000})))
	// 確認用の商品が、手元の一覧に残らないようにする。
	defer func() {
		_, _ = admin.Seller.CloseShop(ctx, connect.NewRequest(&sellerv1.CloseShopRequest{ShopId: shop}))
	}()

	owns(t, owner, shop)
	categories := must[catalogv1.ListCategoriesResponse](t)(admin.Catalog.ListCategories(ctx, connect.NewRequest(&catalogv1.ListCategoriesRequest{}))).GetCategories()
	if len(categories) == 0 {
		t.Fatal("カテゴリがありません。先に make seed を実行してください")
	}
	name := "確認用の品 " + id
	var product *catalogv1.Product
	eventually(t, "承認が catalog に届く", 15*time.Second, func() (bool, error) {
		res, err := owner.Catalog.CreateProduct(ctx, connect.NewRequest(&catalogv1.CreateProductRequest{
			ShopId: shop, IdempotencyKey: id, Skus: []*catalogv1.SkuInput{{Code: "1", Name: "並", PriceYen: 1234}},
			Content: &catalogv1.ProductContent{Name: name, CategoryId: categories[0].GetId(), TaxCategory: catalogv1.TaxCategory_TAX_CATEGORY_STANDARD},
		}))
		if err != nil {
			return false, err
		}
		product = res.Msg.GetProduct()
		return true, nil
	})
	path := "/products/" + product.GetId()
	if code, _ := page(t, path); code != http.StatusNotFound {
		t.Fatalf("下書きの商品が見えます: %d", code)
	}
	must[catalogv1.SubmitProductResponse](t)(owner.Catalog.SubmitProduct(ctx, connect.NewRequest(&catalogv1.SubmitProductRequest{ShopId: shop, ProductId: product.GetId()})))
	must[catalogv1.ApproveProductResponse](t)(admin.Catalog.ApproveProduct(ctx, connect.NewRequest(&catalogv1.ApproveProductRequest{ShopId: shop, ProductId: product.GetId()})))
	if code, body := page(t, path); code != http.StatusOK || !strings.Contains(body, name) || !strings.Contains(body, "1,234円") || !strings.Contains(body, "売り切れ") {
		t.Fatalf("公開した商品が正しく出ません: %d", code)
	}
	eventually(t, "SKUが inventory に届く", 15*time.Second, func() (bool, error) {
		_, err := owner.Inventory.ReceiveStock(ctx, connect.NewRequest(&inventoryv1.ReceiveStockRequest{ShopId: shop, SkuId: product.GetSkus()[0].GetId(), Quantity: 4, IdempotencyKey: id}))
		return err == nil, err
	})
	if _, body := page(t, path); !strings.Contains(body, "残り4点") {
		t.Fatal("入荷した数が画面に出ません")
	}
	found := func() bool {
		_, body := page(t, "/?q="+id)
		return strings.Contains(body, path)
	}
	eventually(t, "検索で見つかる", 15*time.Second, func() (bool, error) { return found(), nil })

	must[sellerv1.SuspendShopResponse](t)(owner.Seller.SuspendShop(ctx, connect.NewRequest(&sellerv1.SuspendShopRequest{ShopId: shop})))
	eventually(t, "休止で商品が消える", 15*time.Second, func() (bool, error) {
		code, _ := page(t, path)
		return code == http.StatusNotFound && !found(), nil
	})
}
