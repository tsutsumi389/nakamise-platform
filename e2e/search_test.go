//go:build e2e

package e2e

import (
	"net/url"
	"strings"
	"testing"
	"time"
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
