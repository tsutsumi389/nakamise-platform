package local

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Password は、見本のアカウントに共通のパスワード。手元専用。
const Password = "Nakamise-1"

// ログイン画面の代わりに ZITADEL を呼ぶための、手元専用の権限。
var tokens = sync.OnceValues(func() (t struct{ setup, login, org string }, err error) {
	if t.setup, err = readToken("setup"); err != nil {
		return t, err
	}
	if t.login, err = readToken("login"); err != nil {
		return t, err
	}
	var me struct {
		Org struct {
			ID string `json:"id"`
		} `json:"org"`
	}
	err = zitadel(context.Background(), http.MethodGet, "/management/v1/orgs/me", t.setup, nil, &me)
	t.org = me.Org.ID
	return t, err
})

func readToken(name string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.Command("docker", "compose", "cp", "zitadel:/tokens/"+name+".pat", "-")
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("ログイン基盤の権限の読み取り: %w %s", err, stderr.String())
	}
	r := tar.NewReader(bytes.NewReader(b))
	if _, err := r.Next(); err != nil {
		return "", err
	}
	b, err = io.ReadAll(r)
	return strings.TrimSpace(string(b)), err
}

type zitadelError struct {
	status  int
	message string
}

func (e *zitadelError) Error() string { return fmt.Sprintf("ZITADEL: %d %s", e.status, e.message) }

func zitadel(ctx context.Context, method, path, token string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, LoginAdminURL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Host = strings.TrimPrefix(LoginURL, "http://") // ZITADEL は、この名前で開いたときだけ応える
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if b, err = io.ReadAll(res.Body); err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		return &zitadelError{res.StatusCode, string(b)}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

// EnsureAccount は、メールの確認が済んだアカウントを作る。すでにあれば何もしない。
func EnsureAccount(ctx context.Context, email, family, given string) error {
	t, err := tokens()
	if err != nil {
		return err
	}
	err = zitadel(ctx, http.MethodPost, "/zitadel.user.v2.UserService/AddHumanUser", t.setup, map[string]any{
		"organization": map[string]any{"orgId": t.org},
		"username":     email,
		"profile":      map[string]any{"familyName": family, "givenName": given, "displayName": family + " " + given, "preferredLanguage": "ja"},
		"email":        map[string]any{"email": email, "isVerified": true},
		"password":     map[string]any{"password": Password, "changeRequired": false},
	}, nil)
	if e, ok := errors.AsType[*zitadelError](err); ok && e.status == http.StatusConflict {
		return nil
	}
	return err
}

// accountID は、email の人の ZITADEL での番号を返す。いなければ空。
func accountID(ctx context.Context, email string) (string, error) {
	t, err := tokens()
	if err != nil {
		return "", err
	}
	var list struct {
		Result []struct {
			ID string `json:"userId"`
		} `json:"result"`
	}
	in := map[string]any{"queries": []any{map[string]any{"emailQuery": map[string]string{"emailAddress": email}}}}
	if err := zitadel(ctx, http.MethodPost, "/zitadel.user.v2.UserService/ListUsers", t.setup, in, &list); err != nil || len(list.Result) == 0 {
		return "", err
	}
	return list.Result[0].ID, nil
}

// HasAccount は、email の人が ZITADEL にいるかを返す。
func HasAccount(ctx context.Context, email string) (bool, error) {
	id, err := accountID(ctx, email)
	return id != "", err
}

// ChangePassword は、email の人がパスワードを再設定したのと同じことをする。パスワードは同じものにする。
func ChangePassword(ctx context.Context, email string) error {
	id, err := accountID(ctx, email)
	if err != nil {
		return err
	}
	t, err := tokens()
	if err != nil {
		return err
	}
	return zitadel(ctx, http.MethodPost, "/zitadel.user.v2.UserService/SetPassword", t.setup, map[string]any{
		"userId": id, "newPassword": map[string]any{"password": Password, "changeRequired": false},
	}, nil)
}

// PassLogin は、authorizationURL のログイン画面でパスワードを入れたのと同じことをし、画面へ戻るURLを返す。
func PassLogin(ctx context.Context, authorizationURL, email string) (*url.URL, error) {
	t, err := tokens()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, authorizationURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultTransport.RoundTrip(req) // ログイン画面へは移らない
	if err != nil {
		return nil, err
	}
	res.Body.Close()
	page, err := res.Location()
	if err != nil {
		return nil, fmt.Errorf("ログイン画面へ移りません: %s", res.Status)
	}
	id := page.Query().Get("authRequest")
	if id == "" {
		return nil, fmt.Errorf("ログインを始められません: %s", page)
	}
	var session struct {
		ID    string `json:"sessionId"`
		Token string `json:"sessionToken"`
	}
	in := map[string]any{"checks": map[string]any{
		"user": map[string]any{"loginName": email}, "password": map[string]any{"password": Password},
	}}
	// 作ったばかりのアカウントは、ZITADEL で引けるようになるまで少しかかる。
	for wait := time.Now().Add(10 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		err := zitadel(ctx, http.MethodPost, "/v2/sessions", t.login, in, &session)
		if e, ok := errors.AsType[*zitadelError](err); ok && e.status == http.StatusNotFound && time.Now().Before(wait) {
			continue
		}
		if err != nil {
			return nil, err
		}
		break
	}
	var done struct {
		CallbackURL string `json:"callbackUrl"`
	}
	if err := zitadel(ctx, http.MethodPost, "/v2/oidc/auth_requests/"+url.PathEscape(id), t.login, map[string]any{
		"session": map[string]any{"sessionId": session.ID, "sessionToken": session.Token},
	}, &done); err != nil {
		return nil, err
	}
	return url.Parse(done.CallbackURL)
}
