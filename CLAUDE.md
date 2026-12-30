# nakamise-platform

@README.md

## 検査

```sh
make check  # 起動せずにできる検査
make up && make e2e
```

- `compose.yaml`、`deploy/`、`seed/`、`e2e/` を変えたら、`make e2e` まで通します。`make check` だけでは動くかどうか分かりません。
- `make up` は GitHub からサービスを取ってビルドするので、初めては時間がかかります。
- 遅いときは、http://127.0.0.1:18085 の追跡で、どのサービスのどの問い合わせかを確かめてから直します。
- うまく動かないときは `docker compose ps` と `docker compose logs <サービス>` を見ます。
- `docker compose down -v` は手元のデータをすべて消します。頼まれたときだけ実行します。

## ファイルの場所

- `compose.yaml`: 全サービスの起動。各サービスの版をコミットIDで持つ。
- `deploy/gateway/routes.yaml`: API の入口。`deploy/postgres/init.sh`: サービスごとのDBとユーザー。
- `deploy/login/routes.yaml`: ログインの画面と ZITADEL を1つのURLにまとめ、送信の回数を抑える。外に出すのはログインに要る場所だけで、管理のAPIは別の入口（`internal`）に分ける。
- `deploy/nats/start.sh`: サービスごとに、出せるイベントと受け取りの名前を決める。受信（`NewSubscriber`）を増やしたら、ここにも名前を足す。
- `audit/audit.sh`: 依存する部品の弱点を調べる。
- `devauth/`: 見本のサービス用のトークンの発行。ほかのサービスは identity のトークンだけを受け付ける。
- `local/`: `seed` と `e2e` が使う、画面と同じ手順のログイン。
- `seed/`: 見本の店舗、商品、クーポン。何度実行しても増えないように書く。
- `e2e/`: サービスをまたぐ確認。`e2e` のビルドタグが付いている。
- `.samples/`: ひな型から作る見本サービス。コミットしない。

## ZITADEL の版を上げる

`zitadel` と `zitadel-login` を同じ版にし、`make up` と `make e2e` を通します。画面の文が増えていたら、nakamise-identity の `cmd/setup/branding/login.ja.json` も、その版のものに入れ替えます。

## サービスの版を上げる

1. サービスの変更を、そのリポジトリの main に入れる。
2. `compose.yaml` の、そのサービスの `#` の後ろを新しいコミットIDにする。payment は `payment` と `testpay` の2か所を揃える。nakamise-mcp の版は `seller-mcp` の1か所で、`admin-mcp` も同じものを使う。
   `login` は起動のときに画面の文を覚えるので、`identity-setup` の文を変えたら `docker compose restart login` を実行する。
3. `make up` と `make e2e` を通す。

複数のサービスにまたがる変更は、イベントやAPIを出す側から先に上げます。
ひな型の版は `Makefile` の `TEMPLATE_VERSION` です。版は、タグではなくコミットIDで指定します。

コメント、エラーの文、コミットの文は日本語で書きます。
