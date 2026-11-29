# SNMPレスポンスダミー

ホストの裏にあたかもネットワークがあるかのように、そのネットワーク範囲に届いたSNMPリクエストに対して適当な値を返す。

## Docker Composeでの実行（推奨）
リポジトリルートの [docker-compose.yml](../docker-compose.yml) から起動できます。

```
docker compose up -d --build snmpstorm
```

`snmpstorm` サービスは [snmpstorm/Dockerfile](Dockerfile) でイメージを作成します。  
初回はビルドに時間がかかりますが、起動時の依存導入は不要です。  
`docker compose logs -f snmpstorm` で `SNMP Simulator: listening on ...` が出てから疎通確認してください。

デフォルト値は `docker-compose.yml` の環境変数で設定されています。

- `SNMPSTORM_IFACE`: 監視するインターフェイス名
- `SNMPSTORM_CSV`: CSVファイル（`/work/snmpstorm` からの相対パス）
- `SNMPSTORM_PORT`: 待ち受けUDPポート
- `SNMPSTORM_HOTSPOT_ENABLED`: ホットスポット挙動の有効/無効（`true`/`false`）
- `SNMPSTORM_HOTSPOT_PRIMARY_BOOST`: 主要ホットポートの増幅係数
- `SNMPSTORM_HOTSPOT_SECONDARY_BOOST`: 副ホットポートの増幅係数

Composeのデフォルトでは、10台分のテスト設定ファイル `snmp_config_test_10.csv` を使います。
`ping/delays_test_10.csv` とIP対応を揃えてあり、ping遅延・ロスが大きいホストほどSNMP側でも品質劣化（discards/errors増、octets減）が出るサンプルです。

`snmpstorm` は `SNMPSTORM_CSV` のうち `delay_ms >= 0` のIPに対してローカル配送ルート（`local x.x.x.x/32 dev lo`）を追加してから起動します（非ローカル宛先IPへのSNMP要求を受け取るため）。  
`delay_ms < 0` のIPはローカル配送ルートも作らないため、SNMP無応答だけでなく不要なICMP応答も抑制できます。

`snmpstorm` は `network_mode: host` で動くため、`delay_ms >= 0` のIPにはホストカーネル由来のICMP応答が返ることがあります。  
pingの遅延シミュレーション（`sim-ping`）だけを見たい場合は、ホスト側で `net.ipv4.icmp_echo_ignore_all=1` を有効にしてください（詳細は [README.md](../README.md) の「ping・snmpstormで共存するための設定」を参照）。

### インターフェイス名の変更手順（環境依存）
`SNMPSTORM_IFACE` はホスト環境ごとに異なります（例: `eno1`, `enp0s3`）。

1. 利用可能なインターフェイス名を確認
   ```
   ip -o link show | awk -F': ' '{print $2}'
   ```
2. デフォルトルートのIFを使う場合
   ```
   ip route show default | awk '{print $5; exit}'
   ```
3. 起動時に環境変数で上書き
   ```
   SNMPSTORM_IFACE=eno1 docker compose up -d snmpstorm
   ```

`docker-compose.yml` の既定値を直接変更しても構いません（[docker-compose.yml](docker-compose.yml) の `SNMPSTORM_IFACE`）。

### `.env` 方式
リポジトリルートに `.env` を置くと、`docker compose` 実行時に自動で読み込まれます。

1. テンプレートをコピー
   ```
   cp .env.example .env
   ```
2. `.env` の `SNMPSTORM_IFACE` などを環境に合わせて編集
3. 通常どおり起動
   ```
   docker compose up -d snmpstorm
   ```

テンプレートは [/.env.example](../.env.example) を参照してください。

値を変える場合の例:

```
SNMPSTORM_IFACE=enp1s0 SNMPSTORM_CSV=snmp_config.csv SNMPSTORM_PORT=1611 docker compose up -d snmpstorm
```

## 参考（以下はDocker以外の補足）

## 必要なもの
- Goビルド環境

## snmp_config.csv書式
```
ip,if_count,delay_ms
127.0.0.1,5,100
127.0.0.2,10,200
127.0.0.3,2,-1
```

- `ip`: IPアドレス
- `if_count`: ポート数
- `delay_ms`: 応答までの遅延 (ms)。負値の場合は返答しない。
  ダミー値生成では `delay_ms` が大きいほど、`ifIn/OutDiscards`・`ifIn/OutErrors` が増え、`ifIn/OutOctets`・`ifHCIn/OutOctets` は相対的に小さくなる（品質劣化を表現）。
  また、ポートごとの偏りを出すために一部ポートがホットスポット化し、discards/errors が局所的に大きくなる。
  octets系カウンタは単調増加し、ホットスポット切替で急減しないようにしている。

## 実行書式
```
./snmpstorm --iface インターフェイス --csv CSVファイル
```

- `--iface`: SNMPリクエスト側に対して待ち構えているインターフェイス名
- `--csv`: CSVファイル

たとえば

```
./snmpstorm --iface enp0s3 --csv snmp_config.csv
```

## 同一ホストでの動作確認（ping-client）
同一ホスト内テストでは [docker-compose.yml](../docker-compose.yml) の `ping-client` を使えます。

1. `.env` を作成して環境に合わせる（特に `MACVLAN_*`, `SIMULATOR_HOST_IP`）
   ```
   cp .env.example .env
   ```
   `MACVLAN_GATEWAY` はホストのデフォルトゲートウェイに合わせてください。
   ```
   ip route show default | awk '{print $3; exit}'
   ```
2. simulator と client を起動
   ```
   docker compose up -d --build snmpstorm ping-client
   ```
3. `ping-client` からSNMP確認（例）
   ```
   docker compose exec ping-client snmpwalk -v2c -c public 10.0.0.1:1611 1.3.6.1.2.1.2
   ```

`Unable to connect ... No route to host` が出る場合は、`.env` の `MACVLAN_GATEWAY` を見直してください。

`sabapingd-client` / `sabatrafficd-client` を使う場合は、次のように起動します。

```
docker compose up -d --build snmpstorm sabapingd-client sabatrafficd-client
```
