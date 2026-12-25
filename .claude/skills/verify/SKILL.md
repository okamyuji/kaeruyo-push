---
name: verify
description: kaeruyo-pushの登録、招待、参加、送信の流れをflociの上で通し、変えたアプリのテストとビルドを確かめる。バックエンド、iOS、Androidの動きを変えたら、出す前に使う。文書だけの変更では使わない。
---

リポジトリの直下で、次の順に実行する。

1. 登録から送信までを、AWSのエミュレータの上で通す。`KAERUYO_DDB_ENDPOINT`がないと通しのテストは飛ばされるので、必ず付ける。

   ```sh
   docker compose up -d
   curl -s --retry 30 --retry-all-errors --retry-delay 1 -o /dev/null http://localhost:4577
   KAERUYO_DDB_ENDPOINT=http://localhost:4577 go -C backend test -count=1 ./internal/ddbstore/ ./internal/flow/
   ```

2. 変えたアプリのロジックのテストを流す。

   ```sh
   swift test --package-path ios/KaeruyoCore
   test -e android/local.properties || printf 'kaeruyo.apiUrl=https://example.invalid\nkaeruyo.apiKey=unused\n' > android/local.properties
   (cd android && ./gradlew :core:test)
   ```

   `android/local.properties`はgitに入らないので、新しいworktreeにはない。上の仮の値はロジックのテストにだけ使い、このworktreeでビルドしたアプリを端末に入れない。

   iOSかAndroidのコードを変えたら、変えた側のアプリ本体もビルドする。鍵の設定ファイルが要るので、READMEの「鍵と設定ファイルを用意する」を済ませたフォルダで行う。

   - Android `(cd android && ./gradlew :app:assembleDebug)`
   - iOS `xcodebuild -project ios/Kaeruyo.xcodeproj -scheme Kaeruyo -destination 'generic/platform=iOS Simulator' build`

3. 壊しにいく。期限切れや使用済みの招待、同じQRの2回の読み取り、10人を超える参加、抜けた直後の送信、無効になった端末トークンから、変更に関わるものを選び、`backend/internal/flow`のテストで確かめる。無ければ足す。手順1のflociを動かしたまま、`KAERUYO_DDB_ENDPOINT`を付けて流す。

4. QRの読み取り、通知の受信、APIとアプリの型の一致は、シミュレーターとモックでは確かめられない。READMEの「テスト」にある実機のE2Eが確かめるのは、QRの中身を渡した後の参加、送信、脱退まで。カメラでの読み取りと通知の受信は、2台の端末を手で操作して確かめる。実機のE2Eはデプロイ済みのAPIを使い、端末のグループを変えるので、流す前に利用者に聞く。Androidではアプリも消えることを伝える。

5. 途中で失敗しても片付ける。`android/local.properties`は、手順2で仮の値を書いたときだけ消す。

   ```sh
   docker compose down
   grep -qs 'example.invalid' android/local.properties && rm android/local.properties
   ```

6. 実行したコマンドと出力を報告する。実機で確かめていない流れがあれば、合格とは書かず、その流れの名前を書く。
