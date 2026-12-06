#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
if [ -e .env ];then echo '.env exists, unchanged';exit 0;fi
command -v openssl >/dev/null || { echo 'openssl is required';exit 1; }
DB_PASSWORD="$(openssl rand -hex 24)"
CRYPT_KEY="$(openssl rand -hex 32)"
ENGINE_KEY="$(openssl rand -hex 32)"
CONNECT_CODE="$(openssl rand -hex 24)"
sed -e "s/CHANGE_TO_LONG_RANDOM_PASSWORD/$DB_PASSWORD/" -e "0,/REPLACE_WITH_OPENSSL_RAND_HEX_32/s//$CRYPT_KEY/" -e "s/REPLACE_WITH_OPENSSL_RAND_HEX_32/$ENGINE_KEY/" -e "s/^ENGINE_CONNECT_CODE=$/ENGINE_CONNECT_CODE=$CONNECT_CODE/" .env.example > .env
chmod 600 .env
echo 'Created .env with unique PostgreSQL and encryption secrets.'
echo 'Set COOKIE_SECURE=true behind public HTTPS and turn DEMO_OTP_ENABLED off before production.'
