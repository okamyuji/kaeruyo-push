#!/bin/sh
# terraform の出力から iOS と Android のアプリ設定を書き出す。どちらも git に入れない。
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
url=$(terraform -chdir="$root/infra" output -raw api_url)
key=$(terraform -chdir="$root/infra" output -raw api_key)

# xcconfig は "//" 以降をコメントとして捨てるため、"/$()/" で区切りを保つ。
printf 'API_URL = %s\nAPI_KEY = %s\n' "$(printf '%s' "$url" | sed 's#//#/$()/#')" "$key" > "$root/ios/Config.xcconfig"

props="$root/android/local.properties"
sdk=$(grep '^sdk.dir=' "$props" 2>/dev/null || printf 'sdk.dir=%s' "${ANDROID_HOME:-$HOME/Library/Android/sdk}")
printf '%s\nkaeruyo.apiUrl=%s\nkaeruyo.apiKey=%s\n' "$sdk" "$url" "$key" > "$props"
echo "wrote ios/Config.xcconfig and android/local.properties"
