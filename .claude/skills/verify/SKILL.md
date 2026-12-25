---
name: verify
description: kaeruyo-pushの登録、招待、参加、送信の流れをflociの上で通し、変えたアプリをビルドして確かめる。バックエンド、iOS、Androidの動きを変えたら、出す前に使う。文書だけの変更では使わない。
---

リポジトリの直下で、次の順に実行する。

1. 登録から送信までを、AWSのエミュレータの上で通す。`KAERUYO_DDB_ENDPOINT`がないと通しのテストは飛ばされるので、必ず付ける。

   ```sh
   docker compose up -d
   curl -s --retry 30 --retry-all-errors --retry-delay 1 -o /dev/null http://localhost:4577
   KAERUYO_DDB_ENDPOINT=http://localhost:4577 go -C backend test -count=1 -v ./internal/ddbstore/ ./internal/flow/ | grep -E '^(--- (FAIL|SKIP)|ok|FAIL)'
   docker compose down
   ```

2. 変えたアプリのロジックのテストを流す。

   ```sh
   swift test --package-path ios/KaeruyoCore
   test -e android/local.properties || printf 'kaeruyo.apiUrl=https://example.invalid\nkaeruyo.apiKey=unused\n' > android/local.properties
   (cd android && ./gradlew :core:test)
   ```

   `android/local.properties`はgitに入らないので、新しいworktreeにはない。上の仮の値はロジックのテストにだけ使い、このworktreeでビルドしたアプリを端末に入れない。

3. 壊しにいく。期限切れや使用済みの招待、同じQRの2回の読み取り、10人を超える参加、抜けた直後の送信、無効になった端末トークンから、変更に関わるものを選び、`backend/internal/flow`のテストで確かめる。無ければ足す。

4. QRの読み取り、通知の受信、APIとアプリの型の一致は、シミュレーターとモックでは確かめられない。ここを変えたら、READMEの「テスト」にある実機のE2Eが要る。実機のE2Eはデプロイ済みのAPIを使い、端末のグループを変えるので、流す前に利用者に聞く。Androidではアプリも消えることを伝える。

5. 実行したコマンドと出力を報告する。実機で確かめていない流れがあれば、合格とは書かず、その流れの名前を書く。
