//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// 検索エンジンと同じように、robots.txt からサイトマップをたどり、商品の画面にある情報を読む。
func TestSearchEngineFindsProducts(t *testing.T) {
	t.Parallel()
	open := func(path string) string {
		t.Helper()
		code, body := page(t, path)
		if code != http.StatusOK {
			t.Fatalf("%s: %d", path, code)
		}
		return body
	}
	if body := open("/robots.txt"); !strings.Contains(body, "Sitemap: "+local.Storefront+"/sitemap.xml") {
		t.Fatalf("robots.txt: %s", body)
	}
	path := regexp.MustCompile(`/products/[0-9a-f-]{36}`).FindString(open("/?q=" + url.QueryEscape("波もようの茶碗")))
	if path == "" {
		t.Fatal("見本の商品がありません。先に make seed を実行してください")
	}
	// カテゴリは、search が1分ごとに写す。
	eventually(t, "サイトマップに載る", 90*time.Second, func() (bool, error) {
		all := ""
		for _, m := range regexp.MustCompile(`<loc>([^<]+)</loc>`).FindAllStringSubmatch(open("/sitemap.xml"), -1) {
			all += open(strings.TrimPrefix(m[1], local.Storefront))
		}
		for _, want := range []string{path, "/shops/", "/?category=", "/features"} {
			if !strings.Contains(all, "<loc>"+local.Storefront+want) {
				return false, fmt.Errorf("%s がありません", want)
			}
		}
		return true, nil
	})
	body := open(path)
	for _, want := range []string{`<link rel="canonical" href="` + local.Storefront + path + `"/>`, `"priceCurrency":"JPY"`, `"shippingDetails"`, `property="og:image"`} {
		if !strings.Contains(body, want) {
			t.Errorf("商品の画面に %s がありません", want)
		}
	}
	// 探した結果と、本人だけの画面は、検索エンジンに出さない。
	for _, path := range []string{"/?q=" + url.QueryEscape("茶碗"), "/?sort=cheap", "/cart"} {
		if !strings.Contains(open(path), `<meta name="robots" content="noindex"/>`) {
			t.Errorf("%s が検索エンジンに出ます", path)
		}
	}
}
