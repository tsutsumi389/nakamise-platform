# nakamise-platform

nakamise の全サービスを手元で動かすための環境です。Docker と Go が必要です。

```sh
make up    # すべて起動し、見本の商品を入れる
make e2e   # 出店の申込から、注文、取消、返金までを通しで確かめる
make down  # 止める（データは残る）
```

| 場所 | 内容 |
|---|---|
| http://127.0.0.1:13000 | 購入画面 |
| http://127.0.0.1:18080 | API の入口 |
| http://127.0.0.1:18082 | テスト用の決済代行。本人認証の画面を出す |
| http://127.0.0.1:18081/token?sub=seller-1&kind=seller&shop=shop-a | 手元用のトークン |
| 127.0.0.1:15432 | PostgreSQL（`postgres` / `local-only`） |

ポートは `STOREFRONT_PORT`、`GATEWAY_PORT`、`DEVAUTH_PORT`、`TESTPAY_PORT`、`POSTGRES_PORT` で変えられます。

## API を試す

```sh
TOKEN=$(curl -s 'http://127.0.0.1:18081/token?sub=seller-1&kind=seller&shop=shop-a')
curl http://127.0.0.1:18080/nakamise.sample.v1.ReservationService/CreateReservation \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"shopId":"shop-a","item":"茶碗","quantity":2,"idempotencyKey":"k1"}'
```

見本の店舗と商品は架空のものです。画像も含めて `seed/` にあります。

## 手元で直したコードを動かす

サービスは、`compose.yaml` に書いたコミットを GitHub から取ってビルドします。手元のコードを使うときは、場所を指定します。

```sh
CATALOG_SRC=../nakamise-catalog make up
```

`SELLER_SRC`、`INVENTORY_SRC`、`ORDER_SRC`、`PAYMENT_SRC`、`STOREFRONT_SRC` も同じです。

## サービスを増やす

1. `compose.yaml` にサービスを足し、`db-init` の `SERVICES` に名前を加える。
2. `deploy/gateway/routes.yaml` に入口を足す。

見本の2サービスは、`make up` のたびに必要なら [ひな型](https://github.com/tsutsumi389/nakamise-service-template) から作ります。

## 注意

ここにあるパスワードと `devauth` は手元専用です。`devauth` は誰にでもトークンを出すので、外部に公開しないでください。
