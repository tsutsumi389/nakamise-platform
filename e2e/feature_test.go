//go:build e2e

package e2e

import (
	"crypto/rand"
	"net/http"
	"strings"
	"testing"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// AIだけで、商品を選んで特集を作り、公開し、入れ替え、やめるまでを行う。
func TestAIRunsFeature(t *testing.T) {
	if _, err := local.Admin(t.Context()); err != nil { // 管理者の登録がなければ作る
		t.Fatal(err)
	}
	admin, title := connectAI(t, local.AdminMCP, local.AdminEmail, "3"), "確認用の特集 "+rand.Text()

	var found struct {
		Products []struct {
			ProductID string `json:"product_id"`
			Name      string
		}
	}
	admin.call("search_products", map[string]any{"in_stock_only": true, "page_size": 10}, &found)
	if len(found.Products) < 4 {
		t.Fatalf("在庫のある商品が足りません。先に make seed を実行してください: %v", found)
	}
	content := func(from, to int) map[string]any {
		var items []any
		for _, p := range found.Products[from:to] {
			items = append(items, map[string]any{"product_id": p.ProductID, "comment": "確認用"})
		}
		return map[string]any{"title": title, "lead": "確認用", "sections": []any{map[string]any{"items": items}}}
	}
	var res struct {
		Feature struct{ ID, State, Revision string }
	}
	admin.call("create_feature", map[string]any{"idempotency_key": rand.Text(), "content": content(0, 3)}, &res)
	id := map[string]any{"feature_id": res.Feature.ID}
	path := "/features/" + res.Feature.ID
	if code, _ := page(t, path); code != http.StatusNotFound {
		t.Fatalf("下書きの特集が見えます: %d", code)
	}
	admin.call("publish_feature", id, &res)
	if code, body := page(t, path); code != http.StatusOK || !strings.Contains(body, title) || !strings.Contains(body, found.Products[0].Name) {
		t.Fatalf("公開した特集が正しく出ません: %d", code)
	}
	if _, body := page(t, "/features"); !strings.Contains(body, title) {
		t.Error("特集の一覧に出ません")
	}
	admin.call("update_feature", map[string]any{"feature_id": res.Feature.ID, "revision": res.Feature.Revision, "content": content(1, 4)}, nil)
	if _, body := page(t, path); !strings.Contains(body, found.Products[3].Name) || strings.Contains(body, `href="/products/`+found.Products[0].ProductID) {
		t.Error("商品を入れ替えたのに、特集が変わりません")
	}
	admin.call("unpublish_feature", id, nil)
	if code, _ := page(t, path); code != http.StatusNotFound {
		t.Errorf("公開をやめた特集が見えます: %d", code)
	}
	admin.call("delete_feature", id, nil)
}
