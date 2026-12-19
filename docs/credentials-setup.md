# 通知用の鍵と設定ファイルを用意する手順

この手順書ではAWSのSNSがiPhoneとAndroidへ通知を送るために必要な鍵と設定ファイルを用意します。作業を終えると次のファイルがそろいます。

| ファイル | 置き場所 | 用途 |
|---|---|---|
| APNs認証キー `AuthKey_<鍵ID>.p8` | `infra/secrets/` | SNSがAppleの通知サービス（APNs）に接続するときに使います |
| FCM送信用のサービスアカウント鍵 `fcm-service-account.json` | `infra/secrets/` | SNSがFirebase Cloud Messaging（FCM）のHTTP v1 APIを呼ぶときに使います |
| `google-services.json` | `android/app/` | AndroidアプリがFirebaseのプロジェクトを特定するときに使います |

どのファイルも秘密情報として扱います。`.gitignore`がこれらを除外しており、pre-commitフックのgitleaksも鍵の混入を止めます。

## 前提

- 作業者はApple Developer Programに登録済みのApple Accountを使います。無料のApple AccountではAPNsの鍵を作れません。
- Firebaseの作業にはGoogleアカウントを使います。Google Workspaceの組織に属するアカウントでは、後述する組織のポリシーの操作が必要になる場合があります。
- このリポジトリはBundle IDとAndroidのパッケージ名に`work.okamyuji.kaeruyo`を使います。別の値を使う場合は、以降の手順の値と`infra/variables.tf`の`ios_bundle_id`、Androidの`applicationId`をそろえて読み替えてください。

## APNs認証キーを作る

Appleはトークン方式の認証キー（.p8）を推奨しています。証明書方式と違い、このキーは毎年の更新が要りません。仕組みはAppleの[トークン方式でAPNsに接続する説明](https://developer.apple.com/documentation/usernotifications/establishing-a-token-based-connection-to-apns)に書かれています。

1. [Apple Developerのアカウント画面](https://developer.apple.com/account)にサインインします。
2. 「Certificates, Identifiers & Profiles」を開き、左のメニューから「Keys」を選びます。
3. 「Keys」の横にある「+」ボタンを押します。
4. 「Key Name」に`kaeruyo-apns`のような識別しやすい名前を入れます。
5. 「Apple Push Notifications service (APNs)」にチェックを入れ、右側の「Configure」を押します。
6. 「Environment」で「Sandbox & Production」を選びます。開発ビルドだけで試すなら「Sandbox」でも動きますが、保存後は変更できません。
7. 「Key Restriction」は「Team Scoped (All Topics)」のままにして「Save」を押します。
8. 元の画面に戻ったら「Continue」を押し、確認画面で「Register」を押します。
9. 「Download」を押して`AuthKey_<鍵ID>.p8`を保存します。Appleはこのファイルを1回しかダウンロードさせません。失くした場合はキーを取り消して作り直します。
10. 同じ画面に表示される「Key ID」（10文字）を控えます。
11. 画面右上のチーム名の下、または「Membership details」に表示される「Team ID」（10文字）を控えます。
12. ダウンロードしたファイルを`infra/secrets/`へ移し、本人だけが読める権限にします。

```sh
mkdir -p infra/secrets
mv ~/Downloads/AuthKey_*.p8 infra/secrets/
chmod 600 infra/secrets/AuthKey_*.p8
```

iOSアプリのApp ID（`work.okamyuji.kaeruyo`）は、Xcodeの自動署名が最初のビルドで登録します。そのときPush Notificationsの機能も有効になるので、ここでApp IDを手で作る必要はありません。

## Firebaseのプロジェクトを作る

FCMはFirebaseのプロジェクト単位で動きます。手順は[FirebaseのAndroid向けセットアップ](https://firebase.google.com/docs/android/setup)に沿っています。

1. [Firebaseコンソール](https://console.firebase.google.com/)を開き、使うGoogleアカウントでサインインしていることを画面右上のアイコンで確かめます。複数のアカウントでサインインしている場合、URLの`/u/1/`のような番号がアカウントを表します。
2. 「Firebaseプロジェクトを設定して開始」または「プロジェクトを作成」を押します。
3. プロジェクト名に`kaeruyo-push`と入れます。プロジェクトIDは自動で決まり、`kaeruyo-push-xxxxx`のように末尾が付く場合があります。
4. 初めてFirebaseを使うアカウントでは「Firebaseの規約に同意します」のチェックが表示されます。内容を読んで同意します。
5. Google Workspaceの組織に属するアカウントでは「親リソースを選択」が表示されます。特別な理由がなければ、表示された組織を選びます。
6. 「続行」を押します。Geminiの有効化を尋ねる画面では、通知の送信に不要なのでオフにします。
7. Googleアナリティクスの画面でも、通知の送信に不要なのでオフにします。
8. 「プロジェクトを作成」を押し、作成が終わるまで待ちます。

## Androidアプリを登録してgoogle-services.jsonを取得する

1. プロジェクトの概要ページで、Androidのアイコン（「アプリを追加」）を押します。
2. 「Androidパッケージ名」に`work.okamyuji.kaeruyo`と入れます。ニックネームとSHA-1は空欄のままで構いません。
3. 「アプリを登録」を押します。
4. 「google-services.jsonをダウンロード」を押し、ファイルを`android/app/`に保存します。
5. 残りの手順（SDKの追加など）は、このリポジトリの`android/`がすでに済ませているので「次へ」で進めて終えます。

```sh
mv ~/Downloads/google-services.json android/app/
```

## FCM送信用のサービスアカウントを作る

SNSはサービスアカウントの鍵（JSON）を使ってFCMのHTTP v1 APIを呼びます。Firebaseが自動で作る管理用のサービスアカウントは権限が広すぎるので、通知の送信だけを許す専用のアカウントを作ります。

1. [Google Cloudコンソール](https://console.cloud.google.com/)を開き、画面上部のプロジェクト選択で、先ほど作ったFirebaseのプロジェクトを選びます。
2. 「IAMと管理」から「サービスアカウント」を開き、「サービスアカウントを作成」を押します。
3. サービスアカウント名に`kaeruyo-sns-fcm`と入れて「作成して続行」を押します。
4. 「ロールを選択」でFirebase Cloud Messagingの管理者ロール（`roles/firebasecloudmessaging.admin`）を選び、「続行」を押します。ほかのロールは付けません。
5. 「完了」を押します。
6. 一覧から`kaeruyo-sns-fcm`を開き、「鍵」タブを選びます。
7. 「キーを追加」から「新しい鍵を作成」を選び、「JSON」を選んで「作成」を押します。JSONファイルが自動でダウンロードされます。この鍵も再ダウンロードはできません。
8. ファイルを`infra/secrets/fcm-service-account.json`という名前で保存し、本人だけが読める権限にします。

```sh
mv ~/Downloads/<プロジェクトID>-*.json infra/secrets/fcm-service-account.json
chmod 600 infra/secrets/fcm-service-account.json
```

### 「サービスアカウントキーの作成が無効になっています」と表示された場合

Googleは[2024年5月3日以降に作られた組織](https://cloud.google.com/resource-manager/docs/secure-by-default-organizations)に、サービスアカウント鍵の作成を止める組織のポリシーを既定で適用しています。このポリシーが有効な間は手順7で鍵を作れません。SNSのFCM連携はサービスアカウント鍵しか受け付けないので、このプロジェクトに限って一時的にポリシーを外し、鍵を作ったら元に戻します。詳細はGoogle Cloudの[サービスアカウントの使用を制限する説明](https://cloud.google.com/resource-manager/docs/organization-policy/restricting-service-accounts)にあります。

作業者には組織に対する「組織のポリシー管理者」（`roles/orgpolicy.policyAdmin`）のロールが必要です。組織の特権管理者にもこのロールが付いていないことがあるので、その場合は先に付与します。

1. Google Cloudコンソールで対象のプロジェクトを選んだまま、「IAMと管理」から「組織のポリシー」を開きます。
2. フィルタに`iam.disableServiceAccountKeyCreation`と入れ、「サービス アカウント キーの作成を無効化」を開きます。
3. 「ポリシーを管理」を押します。
4. 「ポリシーのソース」で「親のポリシーをオーバーライドする」を選びます。
5. 「ルールを追加」を押し、「適用」を「オフ」にして「完了」を押します。
6. 「ポリシーを設定」を押します。反映まで数分かかります。
7. 前の節の手順6に戻り、鍵を作ってダウンロードします。
8. 鍵を保存できたら、同じポリシーの画面で「ポリシーのソース」を「親のポリシーを継承する」に戻し、「ポリシーを設定」を押します。作成済みの鍵はポリシーを戻した後もそのまま使えます。

同じ画面に`iam.managed.disableServiceAccountKeyCreation`という新しい制約が表示され、こちらも「適用」になっている場合は、同じ手順でこちらも一時的に外して戻します。

## Terraformの変数ファイルを作る

控えた値を`infra/terraform.tfvars`に書きます。このファイルも`.gitignore`の対象です。

```sh
cp infra/terraform.tfvars.example infra/terraform.tfvars
```

| 変数 | 入れる値 |
|---|---|
| `apns_key_path` | `secrets/AuthKey_<鍵ID>.p8` |
| `apns_key_id` | APNs認証キーのKey ID |
| `apple_team_id` | Apple DeveloperのTeam ID |
| `fcm_service_account_path` | `secrets/fcm-service-account.json` |

ここまでで鍵と設定ファイルがそろいました。続きのデプロイ手順は[README](../README.md)にあります。

## 鍵を失くしたときや漏らしたとき

- APNs認証キーはApple Developerの「Keys」で該当のキーを「Revoke」し、この手順で作り直します。
- サービスアカウント鍵はGoogle Cloudコンソールの「鍵」タブで該当の鍵を削除し、作り直します。組織のポリシーの一時的な解除ももう一度必要になります。
- どちらの場合も、作り直したファイルを`infra/secrets/`に置いて`terraform apply`を実行すると、SNSのPlatform Applicationが新しい鍵に切り替わります。
