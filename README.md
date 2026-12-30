# nakamise-platform

nakamise の全サービスを手元で動かすための環境です。Docker と Go が必要です。

```sh
make up    # すべて起動し、見本の商品を入れる
make e2e   # 出店の申込から、注文、発送、返品、返金、出店者への支払い、クーポン、レビュー、問い合わせまでを通しで確かめる
make down  # 止める（データは残る）
```

| 場所 | 内容 |
|---|---|
| http://127.0.0.1:13000 | 購入画面 |
| http://127.0.0.1:13001 | 出店者の画面 |
| http://127.0.0.1:13002 | 運営の画面 |
| http://127.0.0.1:13011/mcp | AIが出店者の仕事をするための入口（MCP） |
| http://127.0.0.1:13012/mcp | AIが運営の仕事をするための入口（MCP） |
| http://127.0.0.1:18025 | 送られたメール。外には送らず、ここに溜まる |
| http://127.0.0.1:18080 | API の入口 |
| http://127.0.0.1:18081 | identity（画面を手元で開発するとき用） |
| http://127.0.0.1:18082 | テスト用の決済代行。本人認証の画面を出す |
| http://localhost:18083 | ログインの画面（ZITADEL）。各画面から自動で開く |
| http://127.0.0.1:18085 | 処理の追跡（Jaeger）。1つの操作が、どのサービスとDBで何ミリ秒かかったかを見る |
| http://127.0.0.1:18086 | ZITADEL の管理のAPI。`seed` と `e2e` が使う。ログインの画面の入口には出していない |
| 127.0.0.1:15432 | PostgreSQL（`postgres` / `local-only`） |

ポートは `STOREFRONT_PORT`、`SELLER_PORTAL_PORT`、`ADMIN_PORT`、`SELLER_MCP_PORT`、`ADMIN_MCP_PORT`、`MAIL_PORT`、`GATEWAY_PORT`、`IDENTITY_PORT`、`TESTPAY_PORT`、`LOGIN_PORT`、`LOGIN_ADMIN_PORT`、`POSTGRES_PORT`、`DEVAUTH_PORT`、`TRACE_PORT` で変えられます。ログインの基盤は最初の起動でURLを覚えるため、`LOGIN_PORT` は最初に決めてください。

## 見本のアカウント

パスワードはすべて `Nakamise-1` です。

| メールアドレス | 使う画面 |
|---|---|
| `hanako@example.com` | 購入画面 |
| `shop1@example.com`、`shop2@example.com`、`shop3@example.com` | 出店者の画面（3つの見本の店舗） |
| `admin@example.com` | 運営の画面 |

新しいアカウントも作れます。登録のときの確認の番号は、メールの画面に届きます。
ログインは3つの画面で共通です。出店者と運営の画面では、毎回アカウントを選べます。購入画面で別の人になるときは、先にログアウトしてください。

出店から販売までは、次の順で試せます。

1. 出店者の画面でアカウントを作り、出店を申し込む。
2. 運営の画面で申込を承認する。
3. 出店者の画面で商品を登録し、審査に出す。運営の画面で承認する。
4. 出店者の画面の「在庫」で入荷を登録する。
5. 購入画面で買い、出店者の画面の「注文」で確かめる。
6. 出店者の画面で発送を登録する。送り状の番号は見本でよい。お客さまへのメールは、メールの画面に届く。
7. 購入画面の注文の内容から返品を申し込み、出店者の画面の「返品」で認めて、検品を登録する。返金まで進む。
8. 出店者の画面の注文で「配達済みにする」を押し、運営の画面の「支払い」で「いま締める」を押す。支払いを認めると、テスト用の決済代行が送金する。
9. 運営の画面の「会計」で仕訳と突き合わせを、出店者の画面の「売上と入金」で支払明細を、購入画面の注文の内容で請求書を見る。
10. 購入画面の注文手続きで、クーポン `NAKAMISE300`（モール、2,000円以上で300円引き）か `UTSUWA10`（うつわ まるよし、3,000円以上で10%引き）と、もらったポイントを使う。
11. 配達済みの注文の内容からレビューを書き、店舗に問い合わせる。出店者の画面の「レビュー」と「メッセージ」で返事をする。
12. やり取りで運営に相談すると、運営の画面の「相談」に届く。「クーポン」と「分析」は、出店者と運営の両方の画面にある。買った人の層は出店者の画面の「お客さま」、全店舗の商品の順位は運営の画面の「売れ筋」で見る。
13. 購入画面の注文手続きで、届け先を北海道や沖縄県に変えると送料が変わる。発送の期限も見える。地域ごとの送料、発送までの日数、休業日は、出店者の画面の「店舗の設定」で決める。
14. 購入画面で商品をお気に入りに入れる。出店者の画面で価格を下げるか、売り切れた商品を入荷すると、メールの画面に知らせが届く。
15. 購入画面で「波もようの茶碗」を開き、のし、桐箱、名入れを選んで注文する。1点ずつ違う名前も入れられる。出店者の画面の注文で、選んだことを確かめる。選択肢は、出店者の画面の商品の登録で決める。
16. 出店者の画面の「商品」「在庫」「注文」の「CSV」で、書き出したファイルを直して取り込む。注文のファイルに送り状の番号を入れると、まとめて発送を登録できる。
17. 運営の画面の「注文」で、注文番号か電話番号から注文を探す。支払いと返金の記録を見て、店舗の分を取り消せる。
18. 購入画面のトップの「特集」を開く。運営の画面の「特集」で中身を直し、公開をやめられる。AIに作らせる方法は「AIに仕事を任せる」にある。

本番では、配達から14日たった売上を毎月1日に締めます。手元ではすぐに試せるよう、配達が済んだらいつでも締められます（`compose.yaml` の `RETURN_WINDOW`）。ポイントも、本番では配達から14日後、手元では配達のすぐ後にもらえます（`EARN_AFTER`）。お気に入りの商品の入荷は、本番では30分以上売り切れていたときだけ、手元ではすぐに知らせます（`RESTOCK_AFTER`）。

見本の店舗と商品は架空のものです。画像も含めて `seed/` にあります。

## AIに仕事を任せる

出店者と運営の画面でできることは、すべてAIからも行えます。Claude Code では、次のように登録します。

```sh
claude mcp add --transport http nakamise-seller http://127.0.0.1:13011/mcp
claude mcp add --transport http nakamise-admin http://127.0.0.1:13012/mcp
```

Claude Code で `/mcp` を開いてログインし（見本のアカウントを使えます）、任せる範囲を選ぶと使えます。「新しい注文を確かめて」「審査を待つ商品を調べて」のように頼みます。
特集を作ることと見直しは、`/mcp__nakamise-admin__make_feature 母の日の贈り物` と `/mcp__nakamise-admin__review_features` で始められます。
手元の環境は外から見えないので、claude.ai やスマートフォンのアプリからはつなげません。使える操作と守りは [nakamise-mcp](https://github.com/tsutsumi389/nakamise-mcp) にあります。

## 運営の二段階認証を試す

本番では、運営の画面に入るのに二段階認証が要ります。手元では切ってあります。`make up` の後に次を実行し、運営の画面にログインすると試せます。

```sh
REQUIRE_STAFF_MFA=true docker compose up -d identity
```

元に戻すには `docker compose up -d identity` を実行します。`make seed` と `make e2e` は、管理者がパスワードだけで入るので、元に戻してから使います。
設定した認証アプリは残り、次からも番号を聞かれます。外し方は [nakamise-identity](https://github.com/tsutsumi389/nakamise-identity) の「ログインできなくなった人を助ける」にあります。

## 弱点を調べる

```sh
make audit
```

`compose.yaml` に書いた版の全サービスについて、使っている部品に公開済みの弱点がないかを調べます。GitHub でも毎週月曜日に動き、見つかると失敗を知らせます。
ログインの基盤（ZITADEL）などのイメージは、新しい版が出ると Dependabot がプルリクエストを出します。自動ではマージしません。ログインの基盤の弱点は乗っ取りにつながるので、早めに上げます。
PostgreSQL の大きな版上げ（18 から 19 など）は、いまのデータを移す作業が要るため、自動では提案しません。

## イベントを出せるサービス

NATS には、サービスごとの名前とパスワードでつなぎます。出せるイベントは自分のサービスのものだけで、保存したイベントを消すことも、保存の設定を変えることもできません（`deploy/nats/start.sh`）。

## 遅い処理を探す

http://127.0.0.1:18085 を開き、`Service` で最初に要求を受けるサービス（注文なら `order`）を、`Operation` で操作（`PlaceOrder` など）を選んで `Find Traces` を押します。
1つ選ぶと、呼んだサービス、DBの問い合わせ、イベントを受けた処理が、始まった順に、かかった時間の長さの棒で見えます。`pool.acquire` は、DBの接続が空くのを待った時間です。

- ログの `trace_id` で、その処理の追跡を直接開けます（`/trace/<trace_id>`）。
- 追跡は、APIを受けたサービスから始まります。購入画面とZITADELの中の時間は入りません。
- 直近の5千件をメモリーに残します。`make down` で消えます。
- 手元の速さは本番と違います。直す前と後を比べるために使います。

## 手元で直したコードを動かす

サービスは、`compose.yaml` に書いたコミットを GitHub から取ってビルドします。手元のコードを使うときは、場所を指定します。

```sh
CATALOG_SRC=../nakamise-catalog make up
```

`SELLER_SRC`、`INVENTORY_SRC`、`ORDER_SRC`、`PAYMENT_SRC`、`FULFILLMENT_SRC`、`CUSTOMER_SRC`、`NOTIFICATION_SRC`、`SETTLEMENT_SRC`、`ACCOUNTING_SRC`、`IDENTITY_SRC`、`STOREFRONT_SRC`、`SELLER_PORTAL_SRC`、`ADMIN_SRC`、`MCP_SRC`、`PROMOTION_SRC`、`SEARCH_SRC`、`SUPPORT_SRC`、`ANALYTICS_SRC` も同じです。

## サービスを増やす

1. `compose.yaml` にサービスを足し、`db-init` と `nats` の `SERVICES` に名前を加える。
2. `deploy/gateway/routes.yaml` に入口を足す。

ログインの要る画面や、他のサービスを呼ぶサービスは、`compose.yaml` の `CLIENTS` にも加えます。

見本の2サービスは、`make up` のたびに必要なら [ひな型](https://github.com/tsutsumi389/nakamise-service-template) から作ります。

見本のサービスだけは、好きな権限のトークンで試せます。

```sh
TOKEN=$(curl -s 'http://127.0.0.1:18084/token?sub=seller-1&kind=seller&shop=shop-a')
curl http://127.0.0.1:18080/nakamise.sample.v1.ReservationService/CreateReservation \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"shopId":"shop-a","item":"茶碗","quantity":2,"idempotencyKey":"k1"}'
```

## 注意

ここにあるパスワード、秘密の値、`devauth` は手元専用です。`devauth` は誰にでもトークンを出すので、外部に公開しないでください。
