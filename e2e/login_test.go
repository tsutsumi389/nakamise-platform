//go:build e2e

package e2e

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/tsutsumi389/nakamise-platform/local"
)

// browser は、Cookie を持ち、移動先を自分で決めるブラウザーの代わり。
type browser struct {
	t *testing.T
	c *http.Client
}

func newBrowser(t *testing.T) browser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return browser{t, &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (b browser) do(method, target, body string) (*http.Response, string) {
	b.t.Helper()
	req, err := http.NewRequestWithContext(b.t.Context(), method, target, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	got, err := io.ReadAll(res.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return res, string(got)
}

// login は、screen からログイン画面へ行って戻り、最後に開く場所を返す。
func (b browser) login(screen, next, email string) string {
	b.t.Helper()
	res, body := b.do("GET", screen+"/login?next="+url.QueryEscape(next), "")
	to, err := res.Location()
	if err != nil {
		b.t.Fatalf("%s のログインが始まりません: %s %s", screen, res.Status, body)
	}
	back, err := local.PassLogin(b.t.Context(), to.String(), email)
	if err != nil {
		b.t.Fatal(err)
	}
	if !strings.HasPrefix(back.String(), screen+"/login/callback?") {
		b.t.Fatalf("戻り先が %s です", back)
	}
	res, body = b.do("GET", back.String(), "")
	last, err := res.Location()
	if err != nil {
		b.t.Fatalf("ログインが終わりません: %s %s", res.Status, body)
	}
	return last.RequestURI()
}

func newAccount(t *testing.T) string {
	t.Helper()
	email := "e2e-" + strings.ToLower(rand.Text()) + "@example.com"
	if err := local.EnsureAccount(t.Context(), email, "確認", "用"); err != nil {
		t.Fatal(err)
	}
	return email
}

func TestStorefrontLogin(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	if _, body := b.do("GET", local.Storefront+"/orders", ""); !strings.Contains(body, "ログインして注文を見る") {
		t.Fatal("ログイン前に注文の画面が開きます")
	}
	if to := b.login(local.Storefront, "/orders", newAccount(t)); to != "/orders" {
		t.Fatalf("戻り先が %s です", to)
	}
	if _, body := b.do("GET", local.Storefront+"/orders", ""); !strings.Contains(body, "注文はまだありません") || !strings.Contains(body, "ログアウト") {
		t.Fatal("ログインした後に注文の画面が開きません")
	}
}

func TestPortalLogin(t *testing.T) {
	t.Parallel()
	b, email := newBrowser(t), newAccount(t)
	const myShops = "/api/nakamise.seller.v1.SellerService/ListMyShops"
	if res, _ := b.do("POST", local.Portal+myShops, "{}"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ログイン前のAPIが %s", res.Status)
	}
	if to := b.login(local.Portal, "/products", email); to != "/products" {
		t.Fatalf("戻り先が %s です", to)
	}
	var me struct{ Email string }
	if _, body := b.do("GET", local.Portal+"/me", ""); json.Unmarshal([]byte(body), &me) != nil || me.Email != email {
		t.Fatalf("got %s", body)
	}
	if res, body := b.do("POST", local.Portal+myShops, "{}"); res.StatusCode != http.StatusOK {
		t.Fatalf("got %s %s", res.Status, body)
	}
	// 出店者としてのログインでは、運営の操作はできない。
	if res, body := b.do("POST", local.Portal+"/api/nakamise.identity.v1.StaffService/ListStaff", "{}"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("got %s %s", res.Status, body)
	}
	_, body := b.do("POST", local.Portal+"/logout", "")
	if !strings.Contains(body, local.LoginURL) {
		t.Fatalf("got %s", body)
	}
	if res, _ := b.do("GET", local.Portal+"/me", ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ログアウト後に %s", res.Status)
	}
}

func TestAdminLoginIsForStaffOnly(t *testing.T) {
	t.Parallel()
	if _, err := local.Admin(t.Context()); err != nil { // 管理者のアカウントを用意する
		t.Fatal(err)
	}
	b := newBrowser(t)
	if to := b.login(local.AdminURL, "/staff", newAccount(t)); to != "/?login_error=denied" {
		t.Fatalf("登録のない人が %s へ進みました", to)
	}
	if res, _ := b.do("GET", local.AdminURL+"/me", ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("got %s", res.Status)
	}
	if to := b.login(local.AdminURL, "/staff", local.AdminEmail); to != "/staff" {
		t.Fatalf("管理者の戻り先が %s です", to)
	}
	if res, body := b.do("POST", local.AdminURL+"/api/nakamise.identity.v1.StaffService/ListStaff", "{}"); res.StatusCode != http.StatusOK || !strings.Contains(body, local.AdminEmail) {
		t.Fatalf("got %s %s", res.Status, body)
	}
}

// LoginService と、サービスのトークンの発行は、外の入口から呼べない。
func TestInternalLoginAPIIsNotExposed(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	for _, path := range []string{"/nakamise.identity.v1.LoginService/StartLogin", "/nakamise.identity.v1.ContactService/GetContact", "/token", "/jwks"} {
		if res, _ := b.do("POST", local.Gateway+path, "{}"); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s が %s", path, res.Status)
		}
	}
}

// ZITADEL の管理のAPIと画面は、ブラウザーから見える入口に出さない。初めからある管理者も残さない。
func TestLoginAdministrationIsNotExposed(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	for _, path := range []string{"/ui/console", "/admin/v1/events/_search", "/management/v1/orgs/me", "/v2/sessions", "/zitadel.user.v2.UserService/ListUsers", "/debug/healthz"} {
		if res, _ := b.do("POST", local.LoginURL+path, "{}"); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s が %s", path, res.Status)
		}
	}
	if res, _ := b.do("GET", local.LoginURL+"/ui/console", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("管理の画面が %s", res.Status)
	}
	if ok, err := local.HasAccount(t.Context(), "zitadel-admin@zitadel.localhost"); err != nil || ok {
		t.Errorf("公開されたパスワードの管理者が残っています: %v", err)
	}
}

// 盗まれたログインは、本人がパスワードを変えるか、すべての端末からログアウトすると使えなくなる。
func TestLoginsEndEverywhere(t *testing.T) {
	t.Parallel()
	ctx, email := t.Context(), newAccount(t)
	stolen, err := local.Member(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	if err := stolen.Renew(ctx); err != nil {
		t.Fatal(err)
	}
	if err := local.ChangePassword(ctx, email); err != nil {
		t.Fatal(err)
	}
	ended := func(c local.Clients) func() (bool, error) {
		return func() (bool, error) {
			err := c.Renew(ctx)
			if err == nil || connect.CodeOf(err) == connect.CodeUnauthenticated {
				return err != nil, nil
			}
			return false, err
		}
	}
	eventually(t, "パスワードを変えた後に、前のログインが終わること", 90*time.Second, ended(stolen))

	// 変えた後のログインは続く。
	again, err := local.Member(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	b := newBrowser(t)
	b.login(local.Portal, "/", email)
	if err := again.Renew(ctx); err != nil {
		t.Fatal(err)
	}
	if res, body := b.do("POST", local.Portal+"/logout?everywhere=1", ""); res.StatusCode != http.StatusOK || !strings.Contains(body, local.LoginURL) {
		t.Fatalf("got %s %s", res.Status, body)
	}
	if ok, err := ended(again)(); err != nil || !ok {
		t.Fatalf("別の画面のログインが残っています: %v", err)
	}
	if to := b.login(local.Portal, "/products", email); to != "/products" {
		t.Fatalf("ログアウトした後に入り直せません: %s", to)
	}
}
