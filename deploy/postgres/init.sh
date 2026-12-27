#!/bin/sh
# サービスごとに、専用のユーザーとデータベースを用意する。何度実行してもよい。
set -eu

for service in $SERVICES; do
  psql -v ON_ERROR_STOP=1 -v name="$service" -v password="$SERVICE_DB_PASSWORD" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN PASSWORD %L', :'name', :'password')
 WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = :'name') \gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'name', :'name')
 WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'name') \gexec
-- 他のサービスのユーザーは接続できないようにする。
SELECT format('REVOKE ALL ON DATABASE %I FROM PUBLIC', :'name') \gexec
SQL
done
