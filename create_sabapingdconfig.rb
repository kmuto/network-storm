#!/usr/bin/env ruby
# pingのメトリック設定ファイルを生成する
# 環境変数MACKEREL_APIKEY付きで呼び出す
#
# 第1引数: IPアドレス一覧のCSVファイル名 (create_ip_and_delays.rbで作成)
# 第2引数: 書き出す設定ファイル名
# 第3引数: ID指定モード。custom-identifier(既定) または host-id
require 'csv'

CSV_FILE = ARGV[0]
OUTPUT_FILE = ARGV[1]
IDENTIFIER_MODE = ARGV[2] ? ARGV[2] : 'custom-identifier'

unless %w[custom-identifier host-id].include?(IDENTIFIER_MODE)
  puts "Error: 第3引数は custom-identifier または host-id を指定してください。（現在: #{IDENTIFIER_MODE}）"
  exit
end

unless ENV['MACKEREL_APIKEY']
  puts 'Error: MACKEREL_APIKEY 環境変数付きで実行してください。'
  exit
end

if CSV_FILE.nil? || !File.exist?(CSV_FILE)
  puts "Error: CSVファイル #{CSV_FILE} が見つかりません。"
  exit
end

unless OUTPUT_FILE
  puts 'Error: 書き出しファイル名が指定されていません。'
  exit
end

File.open(OUTPUT_FILE, 'w') do |f|
  f.puts "x-api-key: #{ENV['MACKEREL_APIKEY']}"
  f.puts 'collector:'

  c = 1
  CSV.foreach(CSV_FILE, headers: true) do |row|
    ip = row['ip']

    # テキストの書き出し
    f.puts "- host: #{ip}"
    if IDENTIFIER_MODE == 'host-id'
      f.puts "  host-id: #{sprintf('s%010d', c)}"
    else
      f.puts "  custom-identifier: sw#{ip}"
    end
    # f.puts '  average: true'

    c += 1
  end
end

puts "#{OUTPUT_FILE} に設定を書き出しました。"
