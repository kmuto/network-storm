# pingレスポンスダミー

ホストの裏にあたかもネットワークがあるかのように、そのネットワーク範囲に届いたpingリクエストに対して任意の反応速度で返す。

## 必要なもの
- Python 3
- python3-scapy
- root権限

## delays.csv書式
```
ip,median_ms,jitter_ms,loss_rate
10.0.0.1,10,2,0
10.0.0.2,142,134,0.29
10.0.0.3,2201,500,0.93
```

- `ip`: IPアドレス
- `median_ms`: pingレスポンスの中央値（ms）
- `jitter_ms`: `median_ms`に対するランダムな振れ幅（ms）
- `loss_rate`: パケットロス率

## 実行書式
```
sudo python3 sim_ping.py --iface インターフェイス --net ネットワーク/マスク --csv CSVファイル
```

- `--iface`: ping送信側に対して待ち構えているインターフェイス名
- `--net`: ダミーとして構成するネットワークとネットマスク値
- `--csv`: CSVファイル

たとえば

```
sudo python3 sim_ping.py --iface enp0s3 --net 10.0.0.0/22 --csv delays.csv
```

## pingリクエスト側ホストの設定
ネットワーク・ネットマスク値の範囲に対して、sim_ping.pyを実行しているホストに向けるようルーティングする。

たとえば

```
sudo route add -net 10.0.0.0/22 gw ホストIPアドレス
```

## Docker Composeでの実行
リポジトリルートに [docker-compose.yml](../docker-compose.yml) を用意しているので、次のように起動できます。

```
docker compose up -d --build sim-ping
```

`sim-ping` サービスは [ping/Dockerfile](Dockerfile) でイメージを作成します。  
初回はビルドに時間がかかりますが、起動時の依存導入は不要です。

デフォルト値は `docker-compose.yml` の環境変数で設定されています。

- `SIM_PING_IFACE`: 監視するインターフェイス名
- `SIM_PING_NET`: 対象ネットワーク
- `SIM_PING_CSV`: CSVファイル（`/work/ping` からの相対パス）

Composeのデフォルトでは、10台分のテスト設定ファイル `delays_test_10.csv` を使います。
`snmpstorm/snmp_config_test_10.csv` とIP対応を揃えてあり、遅延・ロスが大きいホストほどSNMP側でも品質劣化（discards/errors増、octets減）が出るサンプルです。

### インターフェイス名の変更手順（環境依存）
`SIM_PING_IFACE` はホスト環境ごとに異なります（例: `eno1`, `enp0s3`）。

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
   SIM_PING_IFACE=eno1 docker compose up -d sim-ping
   ```

`docker-compose.yml` の既定値を直接変更しても構いません（[docker-compose.yml](docker-compose.yml) の `SIM_PING_IFACE`）。

### `.env` 方式
リポジトリルートに `.env` を置くと、`docker compose` 実行時に自動で読み込まれます。

1. テンプレートをコピー
   ```
   cp .env.example .env
   ```
2. `.env` の `SIM_PING_IFACE` などを環境に合わせて編集
3. 通常どおり起動
   ```
   docker compose up -d --build sim-ping
   ```

テンプレートは [/.env.example](.env.example) を参照してください。

値を変える場合の例:

```
SIM_PING_IFACE=enp1s0 SIM_PING_NET=10.1.0.0/16 SIM_PING_CSV=delays.csv docker compose up -d sim-ping
```

## 同一ホストでの動作確認（ping-client）
同一ホスト内でテストする場合は、`host` ネットワーク上の `sim-ping` 自身からのパケットが除外されるため、`macvlan` の `ping-client` を使うのが簡単です。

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
   docker compose up -d --build sim-ping ping-client
   ```
3. `ping-client` から疎通確認
   ```
   docker compose exec ping-client ping -c 3 10.0.0.1
   ```

`ping-client` は起動時に `SIM_PING_NET` 宛ルートを `SIMULATOR_HOST_IP` へ自動追加します。
`Unable to connect ... No route to host` が出る場合は、`.env` の `MACVLAN_GATEWAY` を見直してください。

`sabapingd-client` / `sabatrafficd-client` を使う場合は、次のように起動します。

```
docker compose up -d --build sim-ping sabapingd-client sabatrafficd-client
```
