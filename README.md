# kaeruyo-push

kaeruyo-pushは「帰るよ」ボタンを持つiOSとAndroidのアプリです。ボタンを押すと同じグループの自分以外の端末に「<名前>が今から帰ります（18:05）」という通知が届きます。グループへの参加に使うのは、メンバーの端末が出す使い捨てのQRコードです。通知を届けるのはAmazon SNSのモバイルプッシュで、iPhoneにはAPNs、AndroidにはFCMを通します。

## 仕組み

```text
アプリ ──HTTPS（APIキー＋端末ID＋秘密の値）──> API Gateway ──> Lambda（Go, arm64）
                                                                 │
                                    DynamoDB（端末, グループ, 招待）┤
                                                                 │ メンバーごとにTargetArnでPublish
                         ┌───────────────────────────────────────┴──────────┐
              Platform Application（APNS_SANDBOX）              Platform Application（GCM, FCM v1）
                         │                                                  │
                      iPhone                                             Android
```

- 端末登録 アプリは初回の起動時に端末トークンと名前を`POST /devices`へ送ります。Lambdaはトークンから[SNSのプラットフォームエンドポイント](https://docs.aws.amazon.com/sns/latest/dg/mobile-platform-endpoint.html)を作り、端末IDと秘密の値を返します。サーバーは秘密の値のSHA-256だけを保存します。登録した端末は自分1人のグループのオーナーになります。
- 招待と参加 メンバーは5分で失効する招待QRを出します。読み取った人は招待した人とメンバーの名前を確かめてから参加します。招待は1回しか使えません。誰かが参加するとほかのメンバーに通知が届きます。
- 送信 Lambdaは送信者のグループから本人以外のメンバーを選び、各エンドポイントへ1件ずつPublishします。グループの外の端末には届きません。
- オーナー グループを作った人がオーナーです。オーナーはメンバーを外せます。オーナーが抜けるとグループは解散し、ほかのメンバーはそれぞれ1人のグループに戻ります。

## ディレクトリ

| パス | 内容 |
|---|---|
| `backend/` | LambdaのGoのコード。`cmd/lambda`が入口で、`internal/kaeruyo`が操作の規則、`internal/ddbstore`がDynamoDB、`internal/snsgw`がSNS、`internal/httpapi`がAPI Gatewayの要求と応答の変換を受け持ちます。`internal/flow`はflociの上で通しの動作を確かめるテストです |
| `infra/` | Terraform。SNS、DynamoDB、Lambda、API Gateway、配信ログ用のIAMロールを作ります |
| `scripts/` | Lambdaのビルドと、アプリの設定ファイルの書き出し |
| `ios/` | SwiftUIのiOSアプリ。APIの要求の組み立てとQRの解析は`KaeruyoCore`パッケージに分けています |
| `android/` | Jetpack ComposeのAndroidアプリ。同じ役割のロジックは`core`モジュールにあります |
| `docs/` | 鍵と設定ファイルの作り方 |

## 必要なもの

- AWSアカウントの認証情報（SNS、DynamoDB、Lambda、API Gateway、IAM、CloudWatch Logsを作れる権限）
- Terraform、Go、AWS CLI、Docker（flociでの結合テストに使います）
- Apple Developer Programのアカウント、Xcode、[XcodeGen](https://github.com/yonaskolb/XcodeGen)、iPhone実機
- Firebaseのプロジェクト、JDK 21、Android SDK、Android実機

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

API Gatewayの使用量プランは、1秒あたり1件、バースト5件、1日1000件に流量を絞っています。APIキーはアプリに埋め込まれるので、第三者がキーを抜き出すこともできます。その場合も、端末の秘密の値と招待がなければグループの通知は受け取れず、送れもしません。

## アプリを入れる

iOSはApple DeveloperのチームIDを渡してXcodeのプロジェクトを生成し、実機向けにビルドします。

```sh
cd ios
DEVELOPMENT_TEAM=<チームID> xcodegen generate --spec project.yml
xcodebuild -project Kaeruyo.xcodeproj -scheme Kaeruyo -destination 'generic/platform=iOS' -allowProvisioningUpdates build
```

ビルドしたアプリはXcodeの実行ボタンか`xcrun devicectl device install app`で実機に入れます。

### 家族のiPhoneに入れる

このアプリはストアで配布せず、開発用の署名で家族のiPhoneに直接入れます。通知も開発用の経路（APNsのsandbox）で届くので、サーバーの設定は変えません。

1. 家族のiPhoneをMacにケーブルでつなぎ、「このコンピュータを信頼しますか」で「信頼」を押します。
2. iPhoneで「設定 → プライバシーとセキュリティ → デベロッパモード」をオンにして、再起動します。
3. リポジトリの最上位で、次のコマンドでビルドして入れます。`-allowProvisioningDeviceRegistration`が、初めての端末をApple Developerに登録します。

```sh
xcrun xctrace list devices   # iPhoneのUDIDを調べる
xcodebuild -project ios/Kaeruyo.xcodeproj -scheme Kaeruyo -destination 'id=<UDID>' -derivedDataPath ios/build -allowProvisioningUpdates -allowProvisioningDeviceRegistration build
xcrun devicectl device install app --device <UDID> ios/build/Build/Products/Debug-iphoneos/Kaeruyo.app
```

開発用の署名には期限があります。期限が切れるとアプリが起動しなくなるので、同じ手順で入れ直します。入れ直しても端末の登録とグループは残ります。

AndroidはUSBかワイヤレスデバッグで実機をadbにつないでから入れます。

```sh
cd android
./gradlew :app:installDebug
```

## 使い方

1. 両方の端末でアプリを開き、通知を許可します。名前の欄に、通知に出す名前を入れます。
2. 片方の端末で「招待QRを表示」を押します。
3. もう片方の端末で「QRを読み取る」を押してQRを読み、確認画面で「参加する」を押します。
4. どちらかが「帰るよ」を押すと、もう片方に通知が届きます。

## APIを確かめる

```sh
url=$(terraform -chdir=infra output -raw api_url)
key=$(terraform -chdir=infra output -raw api_key)

# APIキーなしは403になります
curl -s -o /dev/null -w '%{http_code}\n' -X POST "$url/notifications"

# 端末の認証がなければ401になります
curl -s -X POST "$url/notifications" -H "x-api-key: $key"
# {"error":"unauthorized"}
```

| メソッドとパス | 端末の認証 | 成功時の応答 |
|---|---|---|
| `POST /devices` | なし（新規）、あり（更新） | `{"deviceId", "secret"}`（`secret`は新規のときだけ） |
| `POST /invites` | あり | `{"code", "expiresAt"}` |
| `GET /invites/{code}` | あり | `{"inviterName", "members", "closesGroup"}` |
| `POST /invites/{code}/join` | あり | `{"members"}` |
| `GET /group` | あり | `{"members": [{"id", "name", "platform", "self", "owner"}]}` |
| `POST /group/members/{id}/remove` | あり（オーナーだけ） | `{"members"}` |
| `POST /group/leave` | あり | `{"members"}` |
| `POST /notifications` | あり | `{"sent", "skipped"}` |

端末の認証は`x-device-id`と`x-device-secret`のヘッダーで渡します。`POST /devices`の本文は`{"platform": "ios" または "android", "token": "<端末トークン>", "name": "<1〜20文字>"}`です。

入力の誤りは400、AWSの失敗は502と`{"error":"upstream"}`を返します。502の詳細はLambdaのログ（`/aws/lambda/kaeruyo-api`）にだけ出ます。

## 配信の結果を見る

SNSはPlatform Applicationごとに配信の結果をすべてCloudWatch Logsへ書きます。ロググループの保存期間は14日です。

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

## テスト

バックエンドの単体テストと変異テストは次のとおりです。

```sh
cd backend
go vet ./...
golangci-lint run ./...
go test -count=1 -cover ./...
gremlins unleash ./...
```

`gremlins`は変異テストのツールです。コードを少しずつ書き換えた変異体を作り、テストがその変化を検出できるかを確かめます。

DynamoDBとSNSを使う結合テストは、AWSのエミュレータ[floci](https://github.com/floci-io/floci)の上で動かします。テストは`KAERUYO_DDB_ENDPOINT`を設定したときだけ動く作りで、CIでもflociを起動して毎回流します。

```sh
docker compose up -d
KAERUYO_DDB_ENDPOINT=http://localhost:4577 go -C backend test -count=1 ./internal/ddbstore/ ./internal/flow/
```

アプリのロジックのテストは次のとおりです。

```sh
swift test --package-path ios/KaeruyoCore
(cd android && ./gradlew :core:test :core:pitest)
```

QRを読んでから参加、送信、脱退までのE2Eテストは、デプロイ済みのAPIを相手に実機で動かします。テストが相手役の端末をAPIで登録して招待を作り、カメラの代わりにQRの中身をアプリへ渡します。相手役は固定の偽トークンで登録するので、何度流しても同じSNSエンドポイントを使い回します。iPhoneでは「設定 → プライバシーとセキュリティ → デベロッパ」の「UIオートメーションを有効にする」をオンにし、ロックを解除しておきます。

```sh
(cd android && ./gradlew :app:connectedDebugAndroidTest)
xcodebuild test -project ios/Kaeruyo.xcodeproj -scheme Kaeruyo -destination 'id=<iPhoneのUDID>' -allowProvisioningUpdates -allowProvisioningDeviceRegistration
```

GitHub Actionsは[okamyuji/reusable-workflows](https://github.com/okamyuji/reusable-workflows)のGoとセキュリティの共通ワークフローを`.github/workflows/ci.yml`経由で実行します。

## 片付ける

```sh
terraform -chdir=infra destroy
```
