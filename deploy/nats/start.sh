#!/bin/sh
# NATS を、サービスごとの利用者と権限を付けて起動する。
#
# - 出せるイベントは、自分のサービスのものだけ。payment を名乗って返金済みを知らせることなどを防ぐ。
# - 受け取りの記録（consumer）も、自分のものだけを使える。名前は「サービス名」か「サービス名-用途」。
# - 保存したイベントは、どのサービスも消せない。保存先の設定を変えて消すこともできないよう、作ることと見ることだけを許す。
set -eu
stream=NAKAMISE_EVENTS

{
  echo 'port: 4222'
  echo 'http: 8222'
  echo 'jetstream { store_dir: /data }'
  echo 'authorization { users: ['
  for name in $SERVICES; do
    case $name in
      sample-*) package=sample ;;
      *) package=$name ;;
    esac
    case $name in
      analytics) consumers="$name $name-products $name-image-tests" ;;
      notification) consumers="$name $name-favorites" ;;
      *) consumers=$name ;;
    esac
    echo "  { user: \"$name\", password: \"$SERVICE_NATS_PASSWORD\", permissions: {"
    echo "    subscribe: [\"_INBOX.>\"]"
    echo "    publish: ["
    echo "      \"nakamise.events.nakamise.$package.v1.>\""
    echo "      \"\$JS.API.INFO\""
    for action in CREATE INFO; do
      echo "      \"\$JS.API.STREAM.$action.$stream\""
    done
    for consumer in $consumers; do
      echo "      \"\$JS.API.CONSUMER.CREATE.$stream.$consumer\""
      echo "      \"\$JS.API.CONSUMER.CREATE.$stream.$consumer.>\""
      echo "      \"\$JS.API.CONSUMER.INFO.$stream.$consumer\""
      echo "      \"\$JS.API.CONSUMER.MSG.NEXT.$stream.$consumer\""
      echo "      \"\$JS.ACK.$stream.$consumer.>\""
    done
    echo "    ]"
    echo "  } }"
  done
  echo '] }'
} > /tmp/nats.conf

exec nats-server -c /tmp/nats.conf
