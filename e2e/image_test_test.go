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
	catalogv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1"
)

// 出店者が写真のA/Bテストを始めると、購入画面が写真を出し分け、見た人と開いた人を数え、選んだ写真が1枚目になることを確かめる。
func TestImageTest(t *testing.T) {
	t.Parallel()
	ctx, g := t.Context(), openShop(t, 1)
	const imageA, imageB = "https://example.com/a.png", "https://example.com/b.png"
	product := func() *catalogv1.Product {
		return must[catalogv1.GetProductResponse](t)(g.owner.Catalog.GetProduct(ctx, connect.NewRequest(&catalogv1.GetProductRequest{ShopId: g.shop, ProductId: g.product}))).GetProduct()
	}
	p := product()
	p.GetContent().ImageUrls = []string{imageA}
	must[catalogv1.UpdateProductResponse](t)(g.owner.Catalog.UpdateProduct(ctx, connect.NewRequest(&catalogv1.UpdateProductRequest{
		ShopId: g.shop, ProductId: g.product, Content: p.GetContent(), Skus: []*catalogv1.SkuInput{{Id: g.sku, Code: "1", Name: "並", PriceYen: 1100}},
	})))
	id := must[catalogv1.StartImageTestResponse](t)(g.owner.ImageTests.StartImageTest(ctx, connect.NewRequest(&catalogv1.StartImageTestRequest{
		ShopId: g.shop, ProductId: g.product, ImageUrl: imageB, IdempotencyKey: rand.Text(),
	}))).GetTest().GetId()

	trial := trialOf(t, g.product)
	var res *analyticsv1.GetImageTestResultResponse
	count := func(what, path, body string, n func(*analyticsv1.ImageVariantResult) int64) {
		t.Helper()
		eventually(t, what, 30*time.Second, func() (bool, error) {
			post(t, path, body, trial)
			r, err := g.owner.Experiments.GetImageTestResult(ctx, connect.NewRequest(&analyticsv1.GetImageTestResultRequest{ShopId: g.shop, TestId: id}))
			if err != nil {
				return false, err
			}
			res = r.Msg
			return n(res.GetA())+n(res.GetB()) == 1, nil
		})
	}
	count("一覧で見た人を数える", "/experiments/images", id, (*analyticsv1.ImageVariantResult).GetVisitors)
	count("開いた人を数える", "/viewed/record", g.product, (*analyticsv1.ImageVariantResult).GetOpened)
	if _, body := page(t, "/products/"+g.product, trial); strings.Contains(body, imageB) != (res.GetB().GetVisitors() == 1) {
		t.Errorf("記録したほうと違う写真を見せています: %v", res)
	}
	if _, body := page(t, "/products/"+g.product); strings.Contains(body, imageB) {
		t.Error("番号のないブラウザーに、試す写真を見せています")
	}

	must[catalogv1.FinishImageTestResponse](t)(g.owner.ImageTests.FinishImageTest(ctx, connect.NewRequest(&catalogv1.FinishImageTestRequest{ShopId: g.shop, TestId: id, Adopt: catalogv1.ImageVariant_IMAGE_VARIANT_B})))
	if got := product().GetContent().GetImageUrls(); !slices.Equal(got, []string{imageB, imageA}) {
		t.Errorf("選んだ後の写真: %v", got)
	}
}
