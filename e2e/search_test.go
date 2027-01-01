//go:build e2e

package e2e

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// 見本の商品を、選択肢、続けて書いた言葉、ローマ字で見つけ、打ち間違いでは「もしかして」が出ることを確かめる。
func TestForgivingSearch(t *testing.T) {
	t.Parallel()
	for query, want := range map[string]string{"桐箱": "波もようの茶碗", "藍の皿": "藍絵の丸皿", "dorayaki": "つぶあんのどら焼き", "うつわまるよし": "細長い湯呑"} {
		eventually(t, query+"で見つかる", 15*time.Second, func() (bool, error) {
			_, body := page(t, "/?q="+url.QueryEscape(query))
			return strings.Contains(body, want) && !strings.Contains(body, "合う商品が見つかりませんでした"), nil
		})
	}
	_, body := page(t, "/?q="+url.QueryEscape("てぬくい"))
	for _, want := range []string{"合う商品が見つかりませんでした", "もしかして", "/?q=" + url.QueryEscape("手ぬぐい"), "輪つなぎの手ぬぐい"} {
		if !strings.Contains(body, want) {
			t.Errorf("「てぬくい」で %q が出ません", want)
		}
	}
}

// 検索欄に入力している途中の文字から、候補が出ることを確かめる。
func TestSuggestWhileTyping(t *testing.T) {
	t.Parallel()
	get := func(query, from string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, local.Storefront+"/suggest?q="+url.QueryEscape(query), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Sec-Fetch-Site", from)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(b)
	}
	for query, want := range map[string]string{"てぬ": "輪つなぎの手ぬぐい", "dora": "どら焼き", "うつ": "うつわ まるよし", "食": "食器"} {
		eventually(t, query+"の候補", 15*time.Second, func() (bool, error) {
			code, body := get(query, "same-origin")
			return code == http.StatusOK && strings.Contains(body, want), nil
		})
	}
	if code, _ := get("てぬ", "cross-site"); code != http.StatusForbidden {
		t.Errorf("ほかのサイトから使えます: %d", code)
	}
}

// 言葉に合う特集と店舗が商品の上に出て、店舗のページではその店舗の中だけを探すことを確かめる。
func TestSearchPlacesAndInShop(t *testing.T) {
	t.Parallel()
	eventually(t, "言葉に合う特集", 15*time.Second, func() (bool, error) {
		_, body := page(t, "/?q="+url.QueryEscape("贈り物"))
		return strings.Contains(body, "ありがとうを届ける、小さな贈り物"), nil
	})
	var shop string
	eventually(t, "言葉に合う店舗", 15*time.Second, func() (bool, error) {
		_, body := page(t, "/?q="+url.QueryEscape("花川"))
		_, list, _ := strings.Cut(body, `class="places"`)
		_, rest, ok := strings.Cut(list, `href="/shops/`)
		shop, _, _ = strings.Cut(rest, `"`)
		return ok, nil
	})
	if _, body := page(t, "/shops/"+shop+"?q="+url.QueryEscape("手ぬぐい")); !strings.Contains(body, "輪つなぎの手ぬぐい") || strings.Contains(body, "水玉の巾着") {
		t.Error("店舗の中の検索で、言葉に合う商品だけが出ません")
	}
	if _, body := page(t, "/shops/"+shop+"?q="+url.QueryEscape("茶碗")); strings.Contains(body, "波もようの茶碗") || !strings.Contains(body, "この店舗には、合う商品が見つかりませんでした") {
		t.Error("店舗の中の検索に、ほかの店舗の商品が出ます")
	}
}
