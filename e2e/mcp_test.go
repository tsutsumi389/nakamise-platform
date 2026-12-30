//go:build e2e

package e2e

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// ai は、使う人のログインでつないだAIの代わり。
type ai struct {
	t *testing.T
	s *mcp.ClientSession
}

var consentFlow = regexp.MustCompile(`name="flow" value="([^"]+)"`)

// connectAI は、email の人としてログインし、level の範囲を任せる。
func connectAI(t *testing.T, server, email, level string) ai {
	t.Helper()
	const redirect = "http://127.0.0.1:9/callback" // 戻り先のURLを読むだけで、開かない
	h, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		RedirectURL:                     redirect,
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{ClientName: "確認用のAI", RedirectURIs: []string{redirect}}},
		AuthorizationCodeFetcher: func(ctx context.Context, a *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			b := newBrowser(t)
			res, body := b.do("GET", a.URL, "")
			to, err := res.Location()
			if err != nil {
				t.Fatalf("ログインが始まりません: %s %s", res.Status, body)
			}
			back, err := local.PassLogin(ctx, to.String(), email)
			if err != nil {
				return nil, err
			}
			_, body = b.do("GET", back.String(), "")
			m := consentFlow.FindStringSubmatch(body)
			if m == nil {
				t.Fatalf("許可の画面が出ません: %s", body)
			}
			res, err = b.c.PostForm(server+"/consent", url.Values{"flow": {m[1]}, "answer": {"allow"}, "level": {level}})
			if err != nil {
				return nil, err
			}
			_, _ = io.Copy(io.Discard, res.Body)
			res.Body.Close()
			if to, err = res.Location(); err != nil {
				return nil, errors.New("AIへ戻りません: " + res.Status)
			}
			q := to.Query()
			return &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: server + "/mcp", OAuthHandler: h}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return ai{t, s}
}

func (a ai) try(name string, args map[string]any, out any) error {
	res, err := a.s.CallTool(a.t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return err
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		return errors.New(text)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal([]byte(text), out)
}

func (a ai) call(name string, args map[string]any, out any) {
	a.t.Helper()
	if err := a.try(name, args, out); err != nil {
		a.t.Fatalf("%s: %v", name, err)
	}
}

// AIだけで、出店の申込から、承認、商品の審査、入荷までを行う。
func TestAIOpensShop(t *testing.T) {
	email, id := newAccount(t), rand.Text()
	if _, err := local.Admin(t.Context()); err != nil { // 管理者の登録がなければ作る
		t.Fatal(err)
	}
	seller, admin := connectAI(t, local.SellerMCP, email, "3"), connectAI(t, local.AdminMCP, local.AdminEmail, "3")

	var applied struct{ Shop struct{ ID string } }
	seller.call("apply_shop", map[string]any{"idempotency_key": id, "profile": map[string]any{
		"name": "AIの確認用 " + id, "legal_name": "確認", "address": "確認", "phone": "03-0000-0000", "email": email,
	}}, &applied)
	shop := applied.Shop.ID
	admin.call("approve_shop", map[string]any{"shop_id": shop, "commission_rate_bps": 1000}, nil)

	var categories struct{ Categories []struct{ ID string } }
	seller.call("list_categories", nil, &categories)
	var created struct {
		Product struct {
			ID   string
			Skus []struct{ ID string }
		}
	}
	eventually(t, "承認が届き、AIが商品を登録できる", 15*time.Second, func() (bool, error) {
		err := seller.try("create_product", map[string]any{
			"shop_id": shop, "idempotency_key": id, "skus": []any{map[string]any{"code": "1", "name": "並", "price_yen": 1100}},
			"content": map[string]any{"name": "AIの確認用 " + id, "category_id": categories.Categories[0].ID, "tax_category": "TAX_CATEGORY_STANDARD"},
		}, &created)
		return err == nil, err
	})
	product := map[string]any{"shop_id": shop, "product_id": created.Product.ID}
	seller.call("submit_product", product, nil)
	admin.call("approve_product", product, nil)
	sku := created.Product.Skus[0].ID
	eventually(t, "SKUが inventory に届き、AIが入荷を登録できる", 15*time.Second, func() (bool, error) {
		err := seller.try("receive_stock", map[string]any{"shop_id": shop, "sku_id": sku, "quantity": 3, "idempotency_key": id}, nil)
		return err == nil, err
	})
	admin.call("close_shop", map[string]any{"shop_id": shop}, nil)
}

func TestAIStaysWithinItsLimits(t *testing.T) {
	seller := connectAI(t, local.SellerMCP, newAccount(t), "1")
	var names []string
	for tool, err := range seller.s.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, tool.Name)
	}
	if !slices.Contains(names, "list_shop_orders") || slices.Contains(names, "apply_shop") {
		t.Errorf("見るだけのAIの道具 = %v", names)
	}
	if err := seller.try("apply_shop", nil, nil); err == nil {
		t.Error("見るだけのAIが、出店を申し込めます")
	}
	if err := seller.try("list_shop_orders", map[string]any{"shop_id": "00000000-0000-0000-0000-000000000000"}, nil); err == nil || !strings.Contains(err.Error(), "permission_denied") {
		t.Errorf("ほかの店舗の注文 = %v", err)
	}
	res, err := http.Post(local.AdminMCP+"/mcp", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("ログインなしで %s", res.Status)
	}
}
