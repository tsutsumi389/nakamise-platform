#!/bin/sh
# compose.yaml に書いた版の全サービスと、このリポジトリについて、依存する部品に公開済みの弱点がないかを調べる。
# 1つでも見つかると失敗する。Go は govulncheck で、実際に呼んでいる弱点だけを数える。画面は npm audit で、動かすときに使う部品だけを見る。
# https://vuln.go.dev につなげないところでは、VULN_DB に別の置き場所を入れる。
set -u
GOVULNCHECK=golang.org/x/vuln/cmd/govulncheck@v1.11.0
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=

check() { # 名前 場所
  echo "== $1"
  if [ -f "$2/go.mod" ] && ! (cd "$2" && go run "$GOVULNCHECK" ${VULN_DB:+-db="$VULN_DB"} ./...); then
    failed="$failed $1(Go)"
  fi
  if [ -f "$2/package-lock.json" ] && ! (cd "$2" && npm audit --omit=dev); then
    failed="$failed $1(npm)"
  fi
}

check nakamise-platform "$root"
for source in $(grep -o 'https://github.com/tsutsumi389/[a-z-]*\.git#[0-9a-f]*' "$root/compose.yaml" | sort -u); do
  url=${source%#*} commit=${source#*#}
  name=$(basename "$url" .git)
  dir=$work/$name-$commit
  if ! { git init -q "$dir" && git -C "$dir" fetch -q --depth 1 "$url" "$commit" && git -C "$dir" checkout -q FETCH_HEAD; }; then
    failed="$failed $name(取得)"
    continue
  fi
  check "$name" "$dir"
done

if [ -n "$failed" ]; then
  echo "見つかりました:$failed"
  exit 1
fi
echo "公開済みの弱点は見つかりませんでした"
