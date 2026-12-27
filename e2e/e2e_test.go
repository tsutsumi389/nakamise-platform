//go:build e2e

// Package e2e は、起動済みの環境に入口から要求を送り、サービスをまたぐ動きを確かめる。
package e2e

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	samplev1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/sample/v1"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/sample/v1/samplev1connect"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

var (
	gateway = "http://127.0.0.1:" + env("GATEWAY_PORT", "18080")
	devauth = "http://127.0.0.1:" + env("DEVAUTH_PORT", "18081")
)

type clients struct {
	reservation samplev1connect.ReservationServiceClient
	activity    samplev1connect.ActivityServiceClient
}

// seller は、shop に所属する出店者としてつなぐ。
func seller(t *testing.T, shop string) clients {
	t.Helper()
	q := url.Values{"sub": {"seller-" + shop}, "kind": {"seller"}, "shop": {shop}}
	res, err := http.Get(devauth + "/token?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	token, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	auth := connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("Authorization", "Bearer "+string(token))
			return next(ctx, req)
		}
	}))
	return clients{
		reservation: samplev1connect.NewReservationServiceClient(http.DefaultClient, gateway, auth),
		activity:    samplev1connect.NewActivityServiceClient(http.DefaultClient, gateway, auth),
	}
}

// eventually は、fn が true を返すまで待つ。
func eventually(t *testing.T, what string, limit time.Duration, fn func() (bool, error)) {
	t.Helper()
	var err error
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		var ok bool
		if ok, err = fn(); ok {
			return
		}
	}
	t.Fatalf("時間内に満たされませんでした: %s（最後のエラー: %v）", what, err)
}

func list(t *testing.T, c clients, shop string) ([]*samplev1.Activity, error) {
	res, err := c.activity.ListActivities(t.Context(), connect.NewRequest(&samplev1.ListActivitiesRequest{ShopId: shop}))
	if err != nil {
		return nil, err
	}
	return res.Msg.GetActivities(), nil
}

func TestReservationReachesActivity(t *testing.T) {
	ctx := t.Context()
	// 前回のデータと混ざらないよう、毎回新しい店舗を使う。
	shopA, shopB := "a-"+strings.ToLower(rand.Text()), "b-"+strings.ToLower(rand.Text())
	a, b := seller(t, shopA), seller(t, shopB)

	eventually(t, "両サービスの起動", time.Minute, func() (bool, error) {
		if _, err := list(t, a, shopA); err != nil {
			return false, err
		}
		_, err := a.reservation.GetReservation(ctx, connect.NewRequest(&samplev1.GetReservationRequest{ShopId: shopA, ReservationId: "none"}))
		// 入口が返す 404 と区別するため、サービスが返したエラーかも見る。
		return connect.CodeOf(err) == connect.CodeNotFound, err
	})

	created, err := a.reservation.CreateReservation(ctx, connect.NewRequest(&samplev1.CreateReservationRequest{
		ShopId: shopA, Item: "茶碗", Quantity: 2, IdempotencyKey: rand.Text(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Msg.GetReservation().GetId()

	// 他店舗の出店者は、読むことも変えることもできない。
	_, err = b.reservation.GetReservation(ctx, connect.NewRequest(&samplev1.GetReservationRequest{ShopId: shopA, ReservationId: id}))
	wantCode(t, "他店舗の予約の取得", err, connect.CodePermissionDenied)
	_, err = b.reservation.ConfirmReservation(ctx, connect.NewRequest(&samplev1.ConfirmReservationRequest{ShopId: shopA, ReservationId: id}))
	wantCode(t, "他店舗の予約の確定", err, connect.CodePermissionDenied)
	_, err = b.reservation.ConfirmReservation(ctx, connect.NewRequest(&samplev1.ConfirmReservationRequest{ShopId: shopB, ReservationId: id}))
	wantCode(t, "自店舗を名乗った、他店舗の予約の確定", err, connect.CodeNotFound)
	_, err = list(t, b, shopA)
	wantCode(t, "他店舗の履歴", err, connect.CodePermissionDenied)

	// 確定すると、イベントが別のサービスに届く。
	if _, err := a.reservation.ConfirmReservation(ctx, connect.NewRequest(&samplev1.ConfirmReservationRequest{ShopId: shopA, ReservationId: id})); err != nil {
		t.Fatal(err)
	}
	eventually(t, "確定が履歴に届く", 15*time.Second, func() (bool, error) {
		got, err := list(t, a, shopA)
		return len(got) == 1 && got[0].GetMessage() == "茶碗 2点の予約が確定しました", err
	})
	if got, err := list(t, b, shopB); err != nil || len(got) != 0 {
		t.Fatalf("別の店舗に履歴が出ています: %v %v", got, err)
	}
}

func TestLoginIsRequired(t *testing.T) {
	c := samplev1connect.NewActivityServiceClient(http.DefaultClient, gateway)
	_, err := c.ListActivities(t.Context(), connect.NewRequest(&samplev1.ListActivitiesRequest{ShopId: "a"}))
	wantCode(t, "トークンなし", err, connect.CodeUnauthenticated)
}

func wantCode(t *testing.T, what string, err error, want connect.Code) {
	t.Helper()
	if err == nil || connect.CodeOf(err) != want {
		t.Fatalf("%s: got %v, want %v", what, err, want)
	}
}
