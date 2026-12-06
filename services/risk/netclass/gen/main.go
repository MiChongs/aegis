// gen 生成 netclass/cidr/hosting.txt：机房地址段（云主机、IDC、CDN、VPN 与代理服务的出口），判定规则见 rules.go。
//
//	go run ./services/risk/netclass/gen -asn ip2asn-combined.tsv.gz -region4 ipv4_source.txt -region6 ipv6_source.txt \
//	  -out services/risk/netclass/cidr/hosting.txt
//
// 输入：IPtoASN 的 ip2asn-combined.tsv.gz（https://iptoasn.com ，PDDL），ip2region 的原始数据 ipv4_source.txt、
// ipv6_source.txt（https://github.com/lionsoul2014/ip2region ，Apache-2.0 / MIT）。由 scripts/update-network-data.sh 下载后调用。
// 输入有任何一行格式不对就终止，不生成半份数据。
package main

import (
	"bufio"
	"compress/gzip"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"go4.org/netipx"
)

func main() {
	asnPath := flag.String("asn", "", "ip2asn-combined.tsv.gz")
	region4 := flag.String("region4", "", "ip2region ipv4_source.txt")
	region6 := flag.String("region6", "", "ip2region ipv6_source.txt")
	out := flag.String("out", "", "输出的 hosting.txt")
	flag.Parse()
	if *asnPath == "" || *region4 == "" || *region6 == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	var b netipx.IPSetBuilder
	nAS, err := addHostingAS(&b, *asnPath)
	if err != nil {
		log.Fatal(err)
	}
	n4, err := addHostingISP(&b, *region4)
	if err != nil {
		log.Fatal(err)
	}
	n6, err := addHostingISP(&b, *region6)
	if err != nil {
		log.Fatal(err)
	}
	set, err := b.IPSet()
	if err != nil {
		log.Fatal(err)
	}
	if err := write(*out, set); err != nil {
		log.Fatal(err)
	}
	log.Printf("机房地址段：按 ASN %d 段、按 ip2region 运营商名 %d + %d 段，合并后 %d 个前缀", nAS, n4, n6, len(set.Prefixes()))
}

// addHostingAS 读 IPtoASN：每行「起始地址 \t 结束地址 \t ASN \t 国家 \t 描述」，ASN 0 表示没有宣告
func addHostingAS(b *netipx.IPSetBuilder, path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, fmt.Errorf("%s：%w", path, err)
	}
	r := csv.NewReader(gz)
	r.Comma, r.LazyQuotes, r.FieldsPerRecord = '\t', true, 5
	n := 0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, fmt.Errorf("%s：%w", path, err)
		}
		asn, err := strconv.ParseInt(rec[2], 10, 64)
		if err != nil {
			return n, fmt.Errorf("%s：ASN %q：%w", path, rec[2], err)
		}
		if asn == 0 || !HostingAS(asn, rec[4]) {
			continue
		}
		rng, err := parseRange(rec[0], rec[1])
		if err != nil {
			return n, fmt.Errorf("%s：%w", path, err)
		}
		b.AddRange(rng)
		n++
	}
}

// addHostingISP 读 ip2region 原始数据：每行「起始|结束|国家|省份|城市|运营商|国家代码」
func addHostingISP(b *netipx.IPSetBuilder, path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	n := 0
	for line := 1; sc.Scan(); line++ {
		fields := strings.Split(sc.Text(), "|")
		if len(fields) != 7 {
			return n, fmt.Errorf("%s 第 %d 行有 %d 个字段", path, line, len(fields))
		}
		if !HostingISP(fields[5]) {
			continue
		}
		rng, err := parseRange(fields[0], fields[1])
		if err != nil {
			return n, fmt.Errorf("%s 第 %d 行：%w", path, line, err)
		}
		b.AddRange(rng)
		n++
	}
	return n, sc.Err()
}

func parseRange(from, to string) (netipx.IPRange, error) {
	a, err := netip.ParseAddr(from)
	if err != nil {
		return netipx.IPRange{}, err
	}
	z, err := netip.ParseAddr(to)
	if err != nil {
		return netipx.IPRange{}, err
	}
	rng := netipx.IPRangeFrom(a, z)
	if !rng.IsValid() {
		return netipx.IPRange{}, fmt.Errorf("区间 %s-%s 无效", from, to)
	}
	return rng, nil
}

func write(path string, set *netipx.IPSet) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	fmt.Fprintln(w, "# 机房地址段（云主机、IDC、CDN、VPN 与代理服务的出口），由 services/risk/netclass/gen 生成，不要手改")
	for _, p := range set.Prefixes() {
		fmt.Fprintln(w, p.String())
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
