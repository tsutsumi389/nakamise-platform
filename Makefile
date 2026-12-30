# ひな型の版。上げるときは、nakamise-service-template のコミットIDに書き換える。
TEMPLATE_VERSION := 719489530da138e94d37b6f4d2306ee2fae05609
NEW := go run github.com/tsutsumi389/nakamise-service-template/cmd/new@$(TEMPLATE_VERSION)

.PHONY: up seed down e2e logs check samples secrets audit

# すべて起動し、見本の商品を入れる。
up: samples
	docker compose up -d --build
	$(MAKE) seed

# 見本の店舗、商品、在庫を入れる。何度実行しても増えない。
seed:
	go run ./seed

# 止める。データは残る。消すときは docker compose down -v を使う。
down:
	docker compose down

logs:
	docker compose logs -f

# 起動済みの環境に対して、通しの確認をする。
e2e:
	go test -count=1 -tags e2e ./e2e

# ひな型から見本サービスを作る。
samples: .samples/$(TEMPLATE_VERSION)

.samples/$(TEMPLATE_VERSION):
	rm -rf .samples
	$(NEW) -type rich -name sample-reservation -out .samples/sample-reservation
	$(NEW) -type simple -name sample-activity -out .samples/sample-activity
	touch $@

check:
	@test -z "$$(gofmt -l devauth e2e seed local)" || (gofmt -l devauth e2e seed local && exit 1)
	go vet -tags e2e ./...
	go mod tidy -diff
	go test ./devauth
	docker compose config -q

# 全サービスの、依存する部品の弱点を調べる。
audit:
	./audit/audit.sh

# 秘密情報が混ざっていないかを、履歴を含めて調べる。
secrets:
	go run github.com/zricethezav/gitleaks/v8@v8.30.1 git --redact .
