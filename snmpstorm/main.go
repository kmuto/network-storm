package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gosnmp/gosnmp"
	"golang.org/x/net/ipv4"
)

type AgentConfig struct {
	IfCount int
	DelayMs int
}

type HotspotOptions struct {
	Enabled            bool
	PrimaryBoostBase   int
	SecondaryBoostBase int
}

var processStartUnix = time.Now().Unix()

func main() {
	port := flag.Int("port", 1611, "UDP port to listen on")
	csvPath := flag.String("csv", "snmp_config.csv", "Path to the configuration CSV file")
	ifaceName := flag.String("iface", "snmp-dummy", "Interface name to bind to")
	flag.Parse()
	hotspotOptions := loadHotspotOptions()

	// IPをキーにしたマップで設定を保持
	configs, err := loadConfigMap(*csvPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// 1. UDPコネクション作成
	addr, _ := net.ResolveUDPAddr("udp4", fmt.Sprintf("0.0.0.0:%d", *port))
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		log.Fatalf("Listen Error: %v", err)
	}
	defer conn.Close()

	// 2. ソケットオプションの設定 (FileDescriptor経由)
	file, _ := conn.File()
	fd := int(file.Fd())

	// IP_FREEBIND: 自分のインターフェースにないIP宛のバインド/受信を許可
	syscall.SetsockoptInt(fd, syscall.IPPROTO_IP, syscall.IP_FREEBIND, 1)
	// SO_BINDTODEVICE: 特定のIFに紐付け
	syscall.SetsockoptString(fd, syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, *ifaceName)
	file.Close()

	// 3. PacketConnに変換してDst IPを取得可能にする
	pc := ipv4.NewPacketConn(conn)
	pc.SetControlMessage(ipv4.FlagDst, true)

	fmt.Printf(">> SNMP Simulator: listening on %s (Freebind enabled)\n", *ifaceName)
	log.Printf(
		"Hotspot options: enabled=%t primaryBoost=%d secondaryBoost=%d",
		hotspotOptions.Enabled,
		hotspotOptions.PrimaryBoostBase,
		hotspotOptions.SecondaryBoostBase,
	)

	buf := make([]byte, 4096)
	for {
		n, cm, srcAddr, err := pc.ReadFrom(buf)
		if err != nil {
			log.Printf("ReadFrom error: %v", err)
			continue
		}

		// 宛先IPが取れない場合は無視
		if cm == nil {
			log.Printf("DROP packet from %s: destination control message is unavailable", srcAddr)
			continue
		}
		dstIP := strings.TrimSpace(cm.Dst.String())

		cfg, ok := configs[dstIP]
		if !ok {
			log.Printf("DROP packet from %s to %s: no config for destination IP", srcAddr, dstIP)
			continue
		}

		// デコード以降の処理は前回と同じ
		packet, err := gosnmp.Default.SnmpDecodePacket(buf[:n])
		if err != nil {
			log.Printf("DROP packet from %s to %s: SNMP decode error: %v", srcAddr, dstIP, err)
			continue
		}
		if packet.PDUType == gosnmp.GetBulkRequest || packet.PDUType == gosnmp.GetNextRequest || packet.PDUType == gosnmp.GetRequest {
			// 非同期でレスポンス処理（メインループを止めないため）
			go handleRequest(pc, srcAddr, dstIP, packet, cfg, hotspotOptions)
		}
	}
}

func handleRequest(pc *ipv4.PacketConn, srcAddr net.Addr, dstIP string, packet *gosnmp.SnmpPacket, cfg AgentConfig, hotspotOptions HotspotOptions) {
	// 1. 障害シミュレーション
	if cfg.DelayMs < 0 {
		log.Printf("[%s] DROP Request from %s", dstIP, srcAddr)
		return
	}

	// 2. 遅延シミュレーション
	if cfg.DelayMs > 0 {
		time.Sleep(time.Duration(cfg.DelayMs) * time.Millisecond)
	}

	pduTypeName := getPDUTypeName(packet.PDUType)
	log.Printf("[%s] <<< Received %s from %s (ID: %d)", dstIP, pduTypeName, srcAddr, packet.RequestID)

	// 各変数の詳細を表示
	for i, v := range packet.Variables {
		log.Printf("    Varbind[%d]: OID=%s, Type=%v", i, v.Name, v.Type)
	}

	// 全データ（MIBツリー）を生成
	allMetrics := generateIfMetrics(cfg.IfCount, cfg.DelayMs, dstIP, hotspotOptions)

	var responseVariables []gosnmp.SnmpPDU

	switch packet.PDUType {
	case gosnmp.GetBulkRequest:
		// GetBulkの特殊パラメータ取得
		nonRepeaters := int(packet.NonRepeaters)
		maxRepetitions := int(packet.MaxRepetitions)

		// 1. Non-repeaters の処理（これはそのまま）
		for i := 0; i < nonRepeaters && i < len(packet.Variables); i++ {
			responseVariables = append(responseVariables, getNextOID(packet.Variables[i].Name, allMetrics, 1)...)
		}

		// 2. Repeaters の処理（ここを「交互」にする）
		if len(packet.Variables) > nonRepeaters {
			repeaters := packet.Variables[nonRepeaters:]
			for r := 0; r < maxRepetitions; r++ {
				for _, v := range repeaters {
					// 各リピーターの「r番目の次」を1つずつ順番に入れる
					// 注意: getNextOID(v.Name, allMetrics, r+1) の「最後の1つ」を取る工夫が必要
					nexts := getNextOID(v.Name, allMetrics, r+1)
					if len(nexts) > r {
						responseVariables = append(responseVariables, nexts[r])
					} else {
						// データがない場合は EndOfMibView
						responseVariables = append(responseVariables, gosnmp.SnmpPDU{
							Name: v.Name,
							Type: gosnmp.EndOfMibView,
						})
					}
				}
			}
		}
	case gosnmp.GetNextRequest:
		// GetNext: 各変数の「次の1つ」を返す
		for _, v := range packet.Variables {
			responseVariables = append(responseVariables, getNextOID(v.Name, allMetrics, 1)...)
		}
	case gosnmp.GetRequest:
		// GetRequest: そのものズバリ(Exact Match)を返す
		for _, v := range packet.Variables {
			found := false
			for _, m := range allMetrics {
				if m.Name == v.Name {
					responseVariables = append(responseVariables, m)
					found = true
					break
				}
			}

			// もし見つからなかった場合の処理
			if !found {
				log.Printf("[%s] GET OID not found: %s", dstIP, v.Name)
				responseVariables = append(responseVariables, gosnmp.SnmpPDU{
					Name:  v.Name,
					Type:  gosnmp.NoSuchInstance, // 「そんなインスタンスはないよ」と明示
					Value: nil,
				})
			}
		}
	default:
		log.Printf("[%s] Unsupported PDUType: %v", dstIP, packet.PDUType)
	}

	// レスポンス送信
	response := &gosnmp.SnmpPacket{
		Version:   packet.Version,
		Community: packet.Community,
		PDUType:   gosnmp.GetResponse,
		RequestID: packet.RequestID,
		Variables: responseVariables,
	}

	out, err := response.MarshalMsg()
	if err != nil {
		return
	}

	// 送信元IPを指定するためのメッセージを作成
	wcm := &ipv4.ControlMessage{
		Src: net.ParseIP(dstIP),
	}
	_, err = pc.WriteTo(out, wcm, srcAddr)
	if err == nil {
		log.Printf("[%s] SENT Response to %s (IFs: %d)", dstIP, srcAddr, cfg.IfCount)
	}
}

// PDUTypeの数値を文字列に変換するヘルパー関数
func getPDUTypeName(pduType gosnmp.PDUType) string {
	switch pduType {
	case gosnmp.GetRequest:
		return "GetRequest"
	case gosnmp.GetNextRequest:
		return "GetNextRequest"
	case gosnmp.GetBulkRequest:
		return "GetBulkRequest"
	case gosnmp.SetRequest:
		return "SetRequest"
	default:
		return fmt.Sprintf("Unknown(0x%02X)", pduType)
	}
}

// 指定されたOIDより「後ろ」にあるOIDをcount個分返す関数
func getNextOID(requestedOID string, allMetrics []gosnmp.SnmpPDU, count int) []gosnmp.SnmpPDU {
	var results []gosnmp.SnmpPDU
	foundCount := 0

	for _, m := range allMetrics {
		if compareOIDs(requestedOID, m.Name) {
			results = append(results, m)
			foundCount++
			if foundCount >= count {
				break
			}
		}
	}

	// もし次が何もなければ EndOfMibView を入れるのがマナー
	if len(results) == 0 {
		results = append(results, gosnmp.SnmpPDU{
			Name: requestedOID,
			Type: gosnmp.EndOfMibView,
		})
	}
	return results
}

func loadConfigMap(path string) (map[string]AgentConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	reader := csv.NewReader(f)
	records, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}

	configs := make(map[string]AgentConfig)
	for i, r := range records {
		if i == 0 || len(r) < 3 {
			continue
		}
		ifCnt, _ := strconv.Atoi(r[1])
		delay, _ := strconv.Atoi(r[2])
		configs[r[0]] = AgentConfig{IfCount: ifCnt, DelayMs: delay}
	}
	return configs, nil
}

func generateIfMetrics(count int, delayMs int, hostKey string, hotspotOptions HotspotOptions) []gosnmp.SnmpPDU {
	var pduList []gosnmp.SnmpPDU
	elapsedSec := time.Now().Unix() - processStartUnix
	if elapsedSec < 1 {
		elapsedSec = 1
	}
	elapsedMinuteStep := uint64(elapsedSec / 60)
	qualityPenalty := 0
	if delayMs > 0 {
		qualityPenalty = delayMs / 50
		if qualityPenalty > 24 {
			qualityPenalty = 24
		}
	}
	throughputWeight := 100 - qualityPenalty*3
	if throughputWeight < 25 {
		throughputWeight = 25
	}
	primaryHotPort := 1
	secondaryHotPort := 1
	if count > 0 && hotspotOptions.Enabled {
		hostHash := stableHostHash(hostKey)
		primaryHotPort = 1 + (hostHash+qualityPenalty)%count
		secondaryHotPort = 1 + (hostHash*3+qualityPenalty*2+1)%count
		if secondaryHotPort == primaryHotPort && count > 1 {
			secondaryHotPort = (secondaryHotPort % count) + 1
		}
	} else {
		primaryHotPort = 0
		secondaryHotPort = 0
	}

	// 1. ifNumber (.1.3.6.1.2.1.2.1.0): インターフェースの総数
	pduList = append(pduList, gosnmp.SnmpPDU{
		Name:  ".1.3.6.1.2.1.2.1.0",
		Type:  gosnmp.Integer,
		Value: count,
	})

	// 2. ifTable (.1.3.6.1.2.1.2.2.1.x.y)
	for i := 1; i <= count; i++ {
		seed := uint64(i*7919 + 104729)
		inHCBytes, outHCBytes := trafficCounters(hostKey, i, count, elapsedSec, throughputWeight)
		inOctets := uint32(inHCBytes & 0xFFFFFFFF)
		outOctets := uint32(outHCBytes & 0xFFFFFFFF)
		inDiscardRate := uint64(qualityPenalty / 24)
		outDiscardRate := uint64(qualityPenalty / 24)
		inErrorRate := uint64(qualityPenalty / 32)
		outErrorRate := uint64(qualityPenalty / 36)
		if i == primaryHotPort {
			inDiscardRate += uint64(1 + hotspotOptions.PrimaryBoostBase/120 + qualityPenalty/24)
			outDiscardRate += uint64(1 + hotspotOptions.PrimaryBoostBase/110 + qualityPenalty/24)
			inErrorRate += uint64(1 + hotspotOptions.PrimaryBoostBase/180 + qualityPenalty/30)
			outErrorRate += uint64(1 + hotspotOptions.PrimaryBoostBase/170 + qualityPenalty/30)
		} else if i == secondaryHotPort {
			inDiscardRate += uint64(1 + hotspotOptions.SecondaryBoostBase/120 + qualityPenalty/32)
			outDiscardRate += uint64(1 + hotspotOptions.SecondaryBoostBase/110 + qualityPenalty/32)
			inErrorRate += uint64(hotspotOptions.SecondaryBoostBase / 220)
			outErrorRate += uint64(hotspotOptions.SecondaryBoostBase / 200)
		}
		inDiscards := uint32(((seed % 120) + elapsedMinuteStep*inDiscardRate) & 0xFFFFFFFF)
		outDiscards := uint32(((seed % 140) + elapsedMinuteStep*outDiscardRate) & 0xFFFFFFFF)
		inErrors := uint32(((seed % 40) + elapsedMinuteStep*inErrorRate) & 0xFFFFFFFF)
		outErrors := uint32(((seed % 48) + elapsedMinuteStep*outErrorRate) & 0xFFFFFFFF)

		// ifIndex
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.2.2.1.1.%d", i),
			Type:  gosnmp.Integer,
			Value: i,
		})
		// ifDescr
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.2.2.1.2.%d", i),
			Type:  gosnmp.OctetString,
			Value: []byte(fmt.Sprintf("eth%d", i)),
		})
		// ifInOctets
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.2.2.1.10.%d", i),
			Type:  gosnmp.Counter32,
			Value: inOctets,
		})
		// ifInDiscards
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.2.2.1.13.%d", i),
			Type:  gosnmp.Counter32,
			Value: inDiscards,
		})
		// ifInErrors
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.2.2.1.14.%d", i),
			Type:  gosnmp.Counter32,
			Value: inErrors,
		})
		// ifOutOctets
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.2.2.1.16.%d", i),
			Type:  gosnmp.Counter32,
			Value: outOctets,
		})
		// ifOutDiscards
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.2.2.1.19.%d", i),
			Type:  gosnmp.Counter32,
			Value: outDiscards,
		})
		// ifOutErrors
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.2.2.1.20.%d", i),
			Type:  gosnmp.Counter32,
			Value: outErrors,
		})
	}

	// 3. ifXTable (.1.3.6.1.2.1.31.1.1.1.x.y)
	for i := 1; i <= count; i++ {
		hcInOctets, hcOutOctets := trafficCounters(hostKey, i, count, elapsedSec, throughputWeight)

		// ifName
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.1.%d", i),
			Type:  gosnmp.OctetString,
			Value: []byte(fmt.Sprintf("eth%d", i)),
		})
		// ifHCInOctets
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.6.%d", i),
			Type:  gosnmp.Counter64,
			Value: hcInOctets,
		})
		// ifHCOutOctets
		pduList = append(pduList, gosnmp.SnmpPDU{
			Name:  fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.10.%d", i),
			Type:  gosnmp.Counter64,
			Value: hcOutOctets,
		})
	}

	// OID順にソートする
	sort.Slice(pduList, func(i, j int) bool {
		return compareOIDs(pduList[i].Name, pduList[j].Name)
	})

	return pduList
}

func trafficCounters(hostKey string, ifIndex int, ifCount int, elapsedSec int64, throughputWeight int) (uint64, uint64) {
	inSeed := stableHostHash(fmt.Sprintf("%s:in:%d", hostKey, ifIndex))
	outSeed := stableHostHash(fmt.Sprintf("%s:out:%d", hostKey, ifIndex))

	inBaseRate, inAlwaysBusy, inCeiling := baseTrafficProfile(inSeed, throughputWeight)
	outBaseRate, outAlwaysBusy, outCeiling := baseTrafficProfile(outSeed, throughputWeight)
	if ifCount > 0 {
		forcedInCeilingIf := 1 + stableHostHash(hostKey+":ceiling-in")%ifCount
		forcedOutCeilingIf := 1 + stableHostHash(hostKey+":ceiling-out")%ifCount
		if ifIndex == forcedInCeilingIf {
			inCeiling = true
			inAlwaysBusy = true
		}
		if ifIndex == forcedOutCeilingIf {
			outCeiling = true
			outAlwaysBusy = true
		}
	}

	inTraffic := cumulativeTrafficBytes(elapsedSec, inBaseRate, inSeed, inAlwaysBusy, inCeiling)
	outTraffic := cumulativeTrafficBytes(elapsedSec, outBaseRate, outSeed, outAlwaysBusy, outCeiling)

	return inTraffic, outTraffic
}

func baseTrafficProfile(seed int, throughputWeight int) (uint64, bool, bool) {
	class := seed % 100
	alwaysBusy := false
	ceilingPort := false
	var rate uint64
	switch {
	case class < 12:
		// 天井張り付きになりやすいポート（約55〜75MB/s）
		rate = uint64(55_000_000 + (seed % 20_000_000))
		alwaysBusy = true
		ceilingPort = true
	case class < 35:
		// 太め（約35〜70MB/s）
		rate = uint64(35_000_000 + (seed % 35_000_000))
		alwaysBusy = true
	case class < 75:
		// 中程度（約18〜70MB/s）
		rate = uint64(18_000_000 + (seed % 52_000_000))
	default:
		// 細め（約4〜25MB/s）
		rate = uint64(4_000_000 + (seed % 21_000_000))
	}
	weighted := (rate * uint64(throughputWeight)) / 100
	if weighted < 1_000_000 {
		return 1_000_000, alwaysBusy, ceilingPort
	}
	return weighted, alwaysBusy, ceilingPort
}

func cumulativeTrafficBytes(elapsedSec int64, baseRate uint64, seed int, alwaysBusy bool, ceilingPort bool) uint64 {
	// ポートごとに周期と位相をずらし、同タイミングで並行しないギザギザを作る。
	slotSec := int64(8 + (seed % 17))       // 8〜24秒
	patternLen := int64(11 + (seed/17)%13)  // 11〜23スロット
	phaseOffset := int64(seed % 121)         // 0〜120秒
	effectiveSec := elapsedSec + phaseOffset

	fullSlots := effectiveSec / slotSec
	restSec := effectiveSec % slotSec
	fullCycles := fullSlots / patternLen
	remSlots := fullSlots % patternLen

	steadyPct := int64(seed % 14) // 0〜13%
	if alwaysBusy {
		steadyPct += 22 // 常時高め
	}
	if ceilingPort {
		steadyPct += 14 // 天井張り付きポートは常時高水準
	}

	patternPct := func(slot int64) int64 {
		v := int64(slotHashPercent(seed, slot))
		if ceilingPort {
			switch {
			case v < 45:
				return 30
			case v < 82:
				return 50
			case v < 95:
				return 70
			default:
				return 90
			}
		}
		if alwaysBusy {
			switch {
			case v < 20:
				return 10
			case v < 48:
				return 30
			case v < 74:
				return 60
			case v < 90:
				return 95
			default:
				return 130
			}
		}
		switch {
		case v < 30:
			return 0
		case v < 55:
			return 12
		case v < 75:
			return 35
		case v < 88:
			return 75
		case v < 96:
			return 120
		default:
			return 200
		}
	}

	sumPatternPct := int64(0)
	for i := int64(0); i < patternLen; i++ {
		sumPatternPct += patternPct(i)
	}

	extraWeightedSec := elapsedSec * steadyPct
	extraWeightedSec += fullCycles * slotSec * sumPatternPct
	for i := int64(0); i < remSlots; i++ {
		extraWeightedSec += slotSec * patternPct(i)
	}
	extraWeightedSec += restSec * patternPct(remSlots)
	if ceilingPort {
		maxCeilingExtra := elapsedSec * 60 // 平均で+60%まで（おおむね1Gbps近辺に収める）
		if extraWeightedSec > maxCeilingExtra {
			extraWeightedSec = maxCeilingExtra
		}
	}

	baseBytes := baseRate * uint64(elapsedSec)
	extraBytes := (baseRate * uint64(extraWeightedSec)) / 100
	return baseBytes + extraBytes
}

func slotHashPercent(seed int, slot int64) int {
	x := uint64(uint32(seed)) ^ (uint64(slot) * 0x9e3779b97f4a7c15)
	x ^= x >> 33
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	x *= 0xc4ceb9fe1a85ec53
	x ^= x >> 33
	return int(x % 100)
}

// OIDを正しく比較するためのヘルパー関数
func compareOIDs(oid1, oid2 string) bool {
	parts1 := strings.Split(strings.Trim(oid1, "."), ".")
	parts2 := strings.Split(strings.Trim(oid2, "."), ".")

	for i := 0; i < len(parts1) && i < len(parts2); i++ {
		n1, _ := strconv.Atoi(parts1[i])
		n2, _ := strconv.Atoi(parts2[i])
		if n1 != n2 {
			return n1 < n2
		}
	}
	return len(parts1) < len(parts2)
}

func loadHotspotOptions() HotspotOptions {
	return HotspotOptions{
		Enabled:            envBool("SNMPSTORM_HOTSPOT_ENABLED", true),
		PrimaryBoostBase:   envInt("SNMPSTORM_HOTSPOT_PRIMARY_BOOST", 80),
		SecondaryBoostBase: envInt("SNMPSTORM_HOTSPOT_SECONDARY_BOOST", 30),
	}
}

func stableHostHash(hostKey string) int {
	hash := 0
	for _, ch := range hostKey {
		hash = (hash*31 + int(ch)) & 0x7fffffff
	}
	return hash
}

func envInt(name string, defaultValue int) int {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return defaultValue
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		log.Printf("Invalid %s=%q; fallback to %d", name, value, defaultValue)
		return defaultValue
	}
	return parsed
}

func envBool(name string, defaultValue bool) bool {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return defaultValue
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		log.Printf("Invalid %s=%q; fallback to %t", name, value, defaultValue)
		return defaultValue
	}
	return parsed
}
