# kaeruyo-push

kaeruyo-pushは「帰るよ」ボタンを持つiOSとAndroidのアプリです。ボタンを押すと同じグループの自分以外の端末に「<名前>が今から帰ります（18:05）」という通知が届きます。グループへの参加に使うのはメンバーの端末が出す使い捨てのQRコードです。通知を届けるのはAmazon SNSのモバイルプッシュで、iPhoneにはAPNs、AndroidにはFCMを通します。

## 仕組み

```text
アプリ ──HTTPS（APIキー＋端末ID＋秘密の値）──> API Gateway ──> Lambda（Go, arm64）
                                                                 │
                                    DynamoDB（端末, グループ, 招待）┤
                                                                 │ メンバーごとにTargetArnでPublish
                         ┌───────────────────────────────────────┴──────────┐
   Platform Application（APNS_SANDBOX, APNS）         Platform Application（GCM, FCM v1）
                         │                                                  │
                      iPhone                                             Android
```

- 端末登録 アプリは初回の起動時に端末トークンと名前を`POST /devices`へ送ります。Lambdaはトークンから[SNSのプラットフォームエンドポイント](https://docs.aws.amazon.com/sns/latest/dg/mobile-platform-endpoint.html)を作り、端末IDと秘密の値を返します。サーバーは秘密の値のSHA-256だけを保存します。登録した端末は自分1人のグループのオーナーになります。
- 招待と参加 メンバーは5分で失効する招待QRを出します。読み取った人は招待した人とメンバーの名前を確かめてから参加します。招待は1回しか使えません。誰かが参加するとほかのメンバーに通知が届きます。
- 送信 Lambdaは送信者のグループから本人以外のメンバーを選び、各エンドポイントへ1件ずつPublishします。グループの外の端末には届きません。
- iPhoneの通知の経路 Xcodeで入れた開発用のビルドはAPNsのsandbox、TestFlightのビルドはAPNsの本番の経路でトークンを受け取ります。アプリは登録のときに`ios`か`ios-production`を送り、Lambdaは対応するPlatform Applicationにエンドポイントを作ります。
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

API Gatewayの使用量プランは、1秒あたり5件、バースト20件、1日1000件に流量を絞っています。費用の上限は1日の件数で決まります。APIキーはアプリに埋め込むので、第三者がキーを抜き出すことは防げません。その場合も、端末の秘密の値と招待がなければ、グループの通知を受け取ることも送ることもできません。

## アプリを入れる

iOSはApple DeveloperのチームIDを渡してXcodeのプロジェクトを生成し、実機向けにビルドします。

```sh
cd ios
DEVELOPMENT_TEAM=<チームID> xcodegen generate --spec project.yml
xcodebuild -project Kaeruyo.xcodeproj -scheme Kaeruyo -destination 'generic/platform=iOS' -allowProvisioningUpdates build
```

ビルドしたアプリはXcodeの実行ボタンか`xcrun devicectl device install app`で実機に入れます。

### 家族のiPhoneにTestFlightで配る

家族のiPhoneにはTestFlightの外部テスターとして配るので、家族は開発者アカウントのメンバーになりません。ただし外部テストの最初のビルドだけはAppleのベータ審査を通す必要があります。

1. App Store Connectでアプリ（Bundle ID `work.okamyuji.kaeruyo`）を作り、TestFlightの「テスト情報」を入力します。
2. 「ユーザとアクセス → 統合 → App Store Connect API」で、役割「管理者」のチームキーを作ります。CIで署名に使う配布用の証明書を、Appleのクラウドで自動管理するためです。
3. GitHubのリポジトリのSecretsに、次の値を登録します。

| Secret | 値 |
|---|---|
| `KAERUYO_API_URL` | `terraform -chdir=infra output -raw api_url` |
| `KAERUYO_API_KEY` | `terraform -chdir=infra output -raw api_key` |
| `ASC_API_KEY_P8` | App Store Connect APIキーの`.p8`ファイルの中身 |
| `ASC_API_KEY_ID` | APIキーのキーID |
| `ASC_API_ISSUER_ID` | APIキーの画面に出る発行者ID（Issuer ID） |
| `APPLE_TEAM_ID` | Apple DeveloperのチームID |

4. TestFlightに外部グループ「家族」を作ります。
5. GitHub Actionsの「TestFlight」ワークフローを手動で実行します。ビルドしてTestFlightに上げ、処理が終わるのを待ってから「家族」に付けてベータ審査に出します。ビルド番号には実行番号を使います。
6. 審査に通ったら、家族をメールアドレスか公開リンクで招待します。
7. 家族はApp StoreからTestFlightアプリを入れ、招待を受けてから「帰るよ」を入れます。

TestFlightのビルドの期限は90日です。ワークフローは毎月1日に自動で実行され、期限が切れる前に新しいビルドを「家族」に配ります。外部グループには新しいビルドが自動では配られないので、ワークフローがグループに付けて審査に出す仕組みです。同じバージョンのビルドは1件ずつしか審査に出せず、前のビルドが審査中だとこの手順は失敗します。ただし公開リポジトリでは60日間コミットなどの活動がないとGitHubが定期実行を止めます。Actionsの画面に「This scheduled workflow is disabled」と出ていたら、「Enable workflow」を押して戻し、手動で1回実行してください。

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

DynamoDBとSNSを使う結合テストは、AWSのエミュレータ[floci](https://github.com/floci-io/floci)の上で動かします。テストが動くのは`KAERUYO_DDB_ENDPOINT`を設定したときだけです。CIでもflociを起動して毎回流します。

```sh
docker compose up -d
KAERUYO_DDB_ENDPOINT=http://localhost:4577 go -C backend test -count=1 ./internal/ddbstore/ ./internal/flow/
```

アプリのロジックのテストは次のとおりです。

```sh
swift test --package-path ios/KaeruyoCore
(cd android && ./gradlew :core:test :core:pitest)
```

QRを読んでから参加、送信、脱退までのE2Eテストは、デプロイ済みのAPIを相手に実機で動かします。テストが相手役の端末をAPIで登録して招待を作り、カメラの代わりにQRの中身をアプリへ渡します。相手役の登録には固定の偽トークンを使うので、何度流してもSNSエンドポイントは増えません。家族が普段使う端末でE2Eを流すと、その端末はテストの中で相手役のグループに参加し、抜けた時点で1人のグループに戻ります。Androidの`connectedDebugAndroidTest`は終わるとアプリをアンインストールするので、端末の登録も消えます。流したあとはアプリを開き直し、招待QRでグループに入り直してください。iPhoneでは「設定 → プライバシーとセキュリティ → デベロッパ」の「UIオートメーションを有効にする」をオンにし、ロックを解除しておいてください。

```sh
(cd android && ./gradlew :app:connectedDebugAndroidTest)
xcodebuild test -project ios/Kaeruyo.xcodeproj -scheme Kaeruyo -destination 'id=<iPhoneのUDID>' -allowProvisioningUpdates -allowProvisioningDeviceRegistration
```

GitHub Actionsは[okamyuji/reusable-workflows](https://github.com/okamyuji/reusable-workflows)のGoとセキュリティの共通ワークフローを`.github/workflows/ci.yml`経由で実行します。

## 片付ける

```sh
terraform -chdir=infra destroy
```
