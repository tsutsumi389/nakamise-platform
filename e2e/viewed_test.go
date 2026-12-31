//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	searchv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/search/v1"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// 見た商品がブラウザーに残り、トップに出て、検索の並びに使われ、一緒に買われた商品がおすすめに出ることを確かめる。
func TestViewedAndRecommended(t *testing.T) {
	t.Parallel()
	ctx, seen, other := t.Context(), openShop(t, 3), openShop(t, 3)
	record := func(id, from string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, local.Storefront+"/viewed/record", strings.NewReader(id))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Sec-Fetch-Site", from)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		for _, c := range res.Cookies() {
			return res.StatusCode, fmt.Sprintf("%s=%s", c.Name, c.Value)
		}
		return res.StatusCode, ""
	}
	if code, cookie := record(seen.product, "cross-site"); code != http.StatusForbidden || cookie != "" {
		t.Fatalf("ほかのサイトから加えられます: %d %s", code, cookie)
	}
	if code, _ := record("x", "same-origin"); code != http.StatusBadRequest {
		t.Fatalf("正しくないIDを受け付けます: %d", code)
	}
	_, cookie := record(seen.product, "same-origin")
	eventually(t, "トップに最近見た商品が出る", 15*time.Second, func() (bool, error) {
		_, body := page(t, "/", cookie)
		return strings.Contains(body, "最近見た商品") && strings.Contains(body, "/products/"+seen.product), nil
	})
	if _, body := page(t, "/"); strings.Contains(body, "最近見た商品") {
		t.Fatal("何も見ていない人に、最近見た商品が出ます")
	}

	// 同じ言葉に合う商品でも、見た商品と同じ店舗の商品が、ほかの店舗の同じ条件の商品より先に出る。
	const note = "に近いものを上げています"
	search := "/?q=" + url.QueryEscape("確認")
	eventually(t, "検索で、見た商品に近いものが先に出る", 15*time.Second, func() (bool, error) {
		_, body := page(t, search, cookie)
		near, far := strings.Index(body, "/products/"+seen.product), strings.Index(body, "/products/"+other.product)
		return strings.Contains(body, note) && near >= 0 && (far < 0 || near < far), nil
	})
	if _, body := page(t, search); strings.Contains(body, note) {
		t.Fatal("何も見ていない人の検索も、並べ方が変わります")
	}
	if _, body := page(t, search+"&sort=new", cookie); strings.Contains(body, note) {
		t.Fatal("選んだ並べ方まで変わります")
	}

	buyer := member(t)
	eventually(t, "2つの商品が一緒に売れる", 15*time.Second, func() (bool, error) {
		_, err := buy(ctx, buyer, "test_ok", seen.sku, other.sku)
		return err == nil, err
	})
	eventually(t, "一緒に買われた商品がおすすめに出る", 15*time.Second, func() (bool, error) {
		res, err := buyer.Search.ListRecommendedProducts(ctx, connect.NewRequest(&searchv1.ListRecommendedProductsRequest{ProductIds: []string{seen.product}}))
		return err == nil && slices.ContainsFunc(res.Msg.GetProducts(), func(p *searchv1.ProductHit) bool { return p.GetProductId() == other.product }), err
	})
}
