package main

import "testing"

func TestHostingAS(t *testing.T) {
	cases := []struct {
		asn  int64
		name string
		want bool
	}{
		// 运营商自己的 IDC 与云
		{23724, "CHINANET-IDC-BJ-AP - IDC, China Telecommunications Corporation", true},
		{140292, "ChinaNet-Jiangsu-Changzhou-Liyang-IDC - ChinaNet Jiangsu Changzhou Liyang IDC network", true},
		{0, "UNICOM-JSWX-IDC - UNICOM JiangSu WuXi IDC network", true},
		{0, "ShanXiMCC-IDC - IDC ShanXi China Mobile communications corporation", true},
		{0, "CUZW-CN - China Unicom Zhongwei Cloud", true},
		{0, "CT-eSurfingCloud-CDN - China Telecom", true},
		// 云厂商
		{37963, "ALIBABA-CN-NET - Hangzhou Alibaba Advertising Co.,Ltd.", true},
		{0, "HWCSNET - Huawei Cloud Service data center", true},
		{0, "VOLCANO-ENGINE - Beijing Volcano Engine Technology Co., Ltd.", true},
		{0, "AMAZON-02 - Amazon.com, Inc.", true},
		// 接入网：运营商骨干、省网、移动、教育网、广电
		{4134, "CHINANET-BACKBONE - No.31,Jin-rong Street", false},
		{4837, "CHINA169-Backbone - CHINA UNICOM China169 Backbone", false},
		{24444, "CMNET-V4shandong-AS-AP - Shandong Mobile Communication Company Limited", false},
		{9808, "CHINAMOBILE-CN - China Mobile Communications Group Co., Ltd.", false},
		{140553, "CHINATELECOM-XINJIANG-SHENGJI-5G-NETWORK - CHINATELECOM XINJIANG province Shengji 5G network", false},
		{4538, "ERX-CERNET-BKB - China Education and Research Network Center", false},
		{9812, "CNNIC-CN-COLNET - Oriental Cable Network Co., Ltd.", false},
		{0, "GOOGLE-FIBER - Google Fiber Inc.", false},
		{0, "CIDCO-AS Cidco Communications", false}, // idc 只按整词认
	}
	for _, c := range cases {
		if got := HostingAS(c.asn, c.name); got != c.want {
			t.Errorf("HostingAS(%d, %q) = %v，应为 %v", c.asn, c.name, got, c.want)
		}
	}
}

func TestHostingISP(t *testing.T) {
	for isp, want := range map[string]bool{"阿里": true, "腾讯": true, "金山云": true, "Cloudflare": true, "移动": false, "电信": false, "中国广电": false, "0": false} {
		if got := HostingISP(isp); got != want {
			t.Errorf("HostingISP(%q) = %v，应为 %v", isp, got, want)
		}
	}
}
