//go:build e2e

package e2e

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	sellerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1"
)

// 店舗が決めた見た目と読み物が、購入画面の店舗のページに出る。ほかの店舗の商品は、入れても出ない。
func TestShopDesignReachesStorefront(t *testing.T) {
	t.Parallel()
	ctx, g, other := t.Context(), openShop(t, 1), openShop(t, 1)
	path := "/shops/" + g.shop
	if code, body := page(t, path); code != http.StatusOK || strings.Contains(body, "お知らせ") {
		t.Fatalf("決める前のページ: %d", code)
	}
	must[sellerv1.SetShopDesignResponse](t)(g.owner.Seller.SetShopDesign(ctx, connect.NewRequest(&sellerv1.SetShopDesignRequest{ShopId: g.shop, Design: &sellerv1.ShopDesign{
		LogoUrl: "https://example.com/logo.png", Tagline: "確認用の言葉", Color: "#2f4b6e", CoverLayout: sellerv1.CoverLayout_COVER_LAYOUT_CENTER, Announcement: "確認用の案内",
		Sections: []*sellerv1.ShopSection{{Heading: "確認用のおすすめ", ProductIds: []string{g.product, other.product}}, {Heading: "出ない段", ProductIds: []string{other.product}}},
	}})))
	// おすすめの商品は、search に届いてから出る。
	eventually(t, "見た目が購入画面に出る", 15*time.Second, func() (bool, error) {
		_, body := page(t, path)
		for _, want := range []string{"https://example.com/logo.png", "確認用の言葉", "--shop:#2f4b6e", `data-layout="center"`, "確認用の案内", "確認用のおすすめ"} {
			if !strings.Contains(body, want) {
				return false, nil
			}
		}
		if strings.Contains(body, "/products/"+other.product) || strings.Contains(body, "出ない段") {
			t.Fatal("ほかの店舗の商品が出ます")
		}
		return true, nil
	})
	_, err := g.owner.Seller.SetShopDesign(ctx, connect.NewRequest(&sellerv1.SetShopDesignRequest{ShopId: other.shop, Design: &sellerv1.ShopDesign{}}))
	wantCode(t, "ほかの店舗の見た目の変更", err, connect.CodePermissionDenied)
}
