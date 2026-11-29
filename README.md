# ネットワーク検証ツール

- [ping](ping/README.md): ping応答ダミー `sim_ping.py`
- [snmpstorm](snmpstorm/README.md): SNMPメトリック応答ダミー `snmpstorm`

## Docker実行手順（この順に実行）
以下の手順どおりに進めると、Docker Composeで `sim-ping` / `snmpstorm` / 検証用クライアントを起動できます。

### 1. `.env` を作成して環境に合わせる
```
cp .env.example .env
```

最低限、次を確認してください。

- `SIM_PING_IFACE` / `SNMPSTORM_IFACE`: ホスト側インターフェイス名（例: `eno1`）
- `MACVLAN_PARENT_IFACE`: macvlan を張る親IF
- `MACVLAN_GATEWAY`: ホストのデフォルトゲートウェイと一致させる
- `SIMULATOR_HOST_IP`: ホスト側に用意した shim IP

確認例:
```
ip route show default
ip -o link show | awk -F': ' '{print $2}'
```

### 2. セットアップスクリプトを実行
`sabapingd`/`sabatrafficd` のダウンロード、`macvlan-shim` 作成、`sysctl` 設定をまとめて実行します。

```
./scripts/setup-docker-host.sh
```

必要なら個別実行もできます。

```
./scripts/setup-docker-host.sh --download-only
./scripts/setup-docker-host.sh --network-only
./scripts/setup-docker-host.sh --sysctl-only
./scripts/setup-docker-host.sh --teardown
```

### 3. 必要サービスを起動
```
docker compose up -d --build sim-ping snmpstorm ping-client
```

### 4. 動作確認
```
docker compose exec ping-client ping -c 3 10.0.0.1
docker compose exec ping-client ping -c 3 10.0.0.10
docker compose exec ping-client snmpwalk -v2c -c public 10.0.0.1:1611 1.3.6.1.2.1.2
docker compose logs -f sim-ping snmpstorm
```

### 5. 終了時の後片付け
コンテナ停止・`macvlan-shim` 削除・`icmp_echo_ignore_all` 復帰をまとめて行います。

```
./scripts/setup-docker-host.sh --teardown
```

## Mackerelへの送信コンテナ
`docker-compose.yml` には、送信側として以下のサービスがあります。

- `ping-client`: 疎通確認用（`ping` / `snmpwalk` を手動実行）
- `sabapingd-client`: `sabapingd` を実行
- `sabatrafficd-client`: `sabatrafficd` を実行

`sabapingd` と `sabatrafficd` は配布元バイナリのローカルコピーを [binary/](binary) に配置しておきます。

- sabapingd: https://github.com/mackerelio-labs/sabapingd
- sabatrafficd: https://github.com/mackerelio-labs/sabatrafficd

`sabapingd-client` / `sabatrafficd-client` で使う API キーは `.env` の `MACKEREL_APIKEY` で指定します。  
起動時に設定ファイルの `x-api-key` へ反映されます。

## 参考（以下は補足）

### 設定ファイルの作成
- `create_ip_and_delays.rb`: `sim_ping.py`や設定ファイル作成ツール向けのCSV生成。生成したCSVファイルを`sim_ping.py`に指定する
  - 第1引数: 生成するCSVファイル名
  - 第2引数: IPアドレス数。省略すると1000
  - 第3引数: 先頭IPアドレス2オクテット。省略すると10.0
  - 第4引数: 何番目から開始するか
- `create_mackerel_hosts.rb`: Mackerelホストの生成
  - 第1引数: IPアドレス一覧のCSVファイル名 (`create_ip_and_delays.rb`で生成したCSV)
  - 第2引数: 所属する「サービス:ロール」の文字列。省略すると`switches:tokyo`
  - `MACKEREL_APIKEY`環境変数付きで実行すること
- `retire_mackerel_hosts.rb`: Mackerelホストの退役。指定のサービス:ロールのホストを退役するので注意
  - 第1引数: サービス名。省略すると`switches`
  - 第2引数: ロール名。省略すると`tokyo`
  - `MACKEREL_APIKEY`環境変数付きで実行すること
- `create_sabapingdconfig.rb`: sabapingdの設定ファイルを生成
  - 第1引数: IPアドレス一覧のCSVファイル名 (`create_ip_and_delays.rb`で作成したCSV)
  - 第2引数: 書き出す設定ファイル名
  - 第3引数: ID指定モード。`custom-identifier`(既定) または `host-id`
  - `MACKEREL_APIKEY`環境変数付きで実行すること
- `create_snmpconfig.rb`: snmpstormツールの設定ファイルを生成
  - 第1引数: IPアドレス一覧のCSVファイル名 (`create_ip_and_delays.rb`で作成したCSV)
  - 第2引数: 書き出す設定ファイル名
- `create_sabatrafficdconfig.rb`: sabatrafficdの設定ファイルを生成
  - 第1引数: 書き出す設定ファイル名
  - 第2引数: サービス名。省略すると`switches`
  - 第3引数: ロール名。省略すると`tokyo`
  - 第4引数: ID指定モード。`host-id`(既定) または `custom-identifier`
  - `MACKEREL_APIKEY`環境変数付きで実行すること

### 応答側の例（Docker未使用時）
- 10.0.0.0/20ネットワークを仮想利用
- `create_ip_and_delays.rb`で`ip.csv`を作成
- `create_snmpconfig.rb`で`snmpstorm.csv`を作成
- 物理インターフェイスはenp0s3

```
sudo python3 sim_ping.py --iface enp0s3 --net 10.0.0.0/20 --csv ip.csv
./snmpstorm -csv snmpstorm.csv -iface enp0s3
```
