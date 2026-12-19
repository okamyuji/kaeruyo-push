# kaeruyo-push

kaeruyo-pushは「帰るよ」ボタンだけを持つiOSとAndroidのアプリです。片方の端末でボタンを押すともう片方の端末に「<名前>が今から帰ります（18:05）」という通知が届きます。通知はAmazon SNSのモバイルプッシュが、iPhoneにはAPNs、AndroidにはFCMを通して届けます。

## 仕組み

```text
アプリ ──POST /devices, /kaeruyo──> API Gateway（APIキー必須） ──> Lambda（Go, arm64）
                                                                     │
                                       SNSトピック <──Publish───────┘
                                          │  購読ごとのフィルター「sender が自分以外」
                       ┌──────────────────┴──────────────────┐
              Platform Application（APNS_SANDBOX）   Platform Application（GCM, FCM v1）
                       │                                      │
                    iPhone                                 Android
```

- 端末登録 アプリは起動時に端末トークンを`POST /devices`へ送ります。Lambdaはトークンから[SNSのプラットフォームエンドポイント](https://docs.aws.amazon.com/sns/latest/dg/mobile-platform-endpoint.html)を作り、共通トピックへ購読させます。購読には自分のエンドポイントARNを除く[フィルターポリシー](https://docs.aws.amazon.com/sns/latest/dg/sns-message-filtering.html)を付けます。
- 送信 アプリはボタンが押されると登録時に受け取ったエンドポイントARNと名前を`POST /kaeruyo`へ送ります。Lambdaはトピックへ1回だけPublishし、SNSが押した本人以外の端末へ配ります。
- 再登録 同じトークンで登録し直しても、SNSは同じエンドポイントを返し、購読も増えません。配信の失敗で無効になったエンドポイントは、再登録の時点でLambdaが有効に戻します。

## ディレクトリ

| パス | 内容 |
|---|---|
| `backend/` | LambdaのGoのコード。`cmd/lambda`が入口で、`internal/kaeruyo`が入力検証と通知文、`internal/snsgw`がSNSの呼び出し、`internal/httpapi`がAPI Gatewayの要求と応答の変換を受け持ちます |
| `infra/` | Terraform。SNS、Lambda、API Gateway、配信ログ用のIAMロールを作ります |
| `scripts/` | Lambdaのビルドと、アプリの設定ファイルの書き出し |
| `ios/` | SwiftUIのiOSアプリ |
| `android/` | Jetpack ComposeのAndroidアプリ |
| `docs/` | 鍵と設定ファイルの作り方 |

## 必要なもの

- AWSアカウントの認証情報（SNS、Lambda、API Gateway、IAM、CloudWatch Logsを作れる権限）
- Terraform、Go、AWS CLI
- Apple Developer Programのアカウント、Xcode、iPhone実機
- Firebaseのプロジェクト、Android Studio、Android実機

iOSのシミュレーターはAPNsのリモート通知を受け取れないので、動作確認には実機を使います。

## 鍵と設定ファイルを用意する

[通知用の鍵と設定ファイルを用意する手順](docs/credentials-setup.md)に沿って、APNs認証キー、FCM送信用のサービスアカウント鍵、`google-services.json`、`infra/terraform.tfvars`を用意します。これらは`.gitignore`の対象です。

コミット時に秘密情報の混入を止めるため、最初に一度だけgitのフックを有効にします。フックは[gitleaks](https://github.com/gitleaks/gitleaks)を使うので、事前にインストールしておきます。

```sh
git config core.hooksPath .githooks
```

## AWSへデプロイする

Terraformの`archive_file`はビルド済みの`infra/build/bootstrap`をzipにするので、applyの前に必ずビルドします。

```sh
scripts/build-lambda.sh
terraform -chdir=infra init
terraform -chdir=infra apply
scripts/write-app-config.sh
```

`scripts/write-app-config.sh`は、Terraformの出力からAPIのURLとAPIキーを読み、`ios/Config.xcconfig`と`android/local.properties`に書き出します。どちらもgitに入れません。

API Gatewayの使用量プランは、1秒あたり1件、バースト5件、1日1000件に流量を絞っています。APIキーはアプリに埋め込まれるので、この制限が第三者による大量送信を抑えます。

## APIを確かめる

```sh
url=$(terraform -chdir=infra output -raw api_url)
key=$(terraform -chdir=infra output -raw api_key)

# APIキーなしは403になります
curl -s -o /dev/null -w '%{http_code}\n' -X POST "$url/kaeruyo"

# 不正な入力は400と理由を返します
curl -s -X POST "$url/devices" -H "x-api-key: $key" -d '{"platform":"ios","token":"zz"}'
# {"error":"ios token must be hex"}
```

| エンドポイント | 本文 | 成功時の応答 |
|---|---|---|
| `POST /devices` | `{"platform": "ios" または "android", "token": "<端末トークン>"}` | `{"endpointArn": "..."}` |
| `POST /kaeruyo` | `{"endpointArn": "<登録で受け取った値>", "name": "<1〜20文字>"}` | `{"messageId": "..."}` |

入力の誤りは400、SNSの失敗は502と`{"error":"upstream"}`を返します。502の詳細はLambdaのログ（`/aws/lambda/kaeruyo-api`）にだけ出ます。

## 配信の結果を見る

SNSはPlatform Applicationごとに配信の結果をすべてCloudWatch Logsへ書きます。トピック経由で配信した場合もログはPlatform Application側のロググループに出ます。

```text
sns/<リージョン>/<アカウントID>/app/APNS_SANDBOX/kaeruyo-ios           成功
sns/<リージョン>/<アカウントID>/app/APNS_SANDBOX/kaeruyo-ios/Failure   失敗（すべて）
sns/<リージョン>/<アカウントID>/app/GCM/kaeruyo-android                成功
sns/<リージョン>/<アカウントID>/app/GCM/kaeruyo-android/Failure        失敗（すべて）
```

次の例は既定のリージョン（`ap-northeast-1`）の場合です。`infra/terraform.tfvars`で`region`を変えたときは読み替えてください。

```sh
aws logs filter-log-events \
  --log-group-name "sns/ap-northeast-1/$(aws sts get-caller-identity --query Account --output text)/app/APNS_SANDBOX/kaeruyo-ios/Failure" \
  --query 'events[].message' --output text
```

失敗のログの`delivery.providerResponse`には、APNsやFCMが返した理由（`BadDeviceToken`など）が入ります。

## バックエンドのテスト

```sh
cd backend
go vet ./...
golangci-lint run ./...
go test -count=1 -cover ./...
gremlins unleash ./...
```

`gremlins`は変異テストのツールです。コードを少しずつ書き換えた変異体を作り、テストがその変化を検出できるかを確かめます。GitHub Actionsは[okamyuji/reusable-workflows](https://github.com/okamyuji/reusable-workflows)のGoとセキュリティの共通ワークフローを`.github/workflows/ci.yml`経由で実行します。

## 片付ける

```sh
terraform -chdir=infra destroy
```
