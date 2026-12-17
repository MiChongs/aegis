# 数据来源与许可

本目录的数据由 `scripts/update-network-data.sh` 下载，随代码嵌入 `netgeo`。

| 文件 | 内容 | 来源 | 许可 |
| --- | --- | --- | --- |
| `ip2region_v4.xdb` `ip2region_v6.xdb` | 属地：国家、省份、城市、运营商（国内为中文） | [lionsoul2014/ip2region](https://github.com/lionsoul2014/ip2region) | Apache-2.0 或 MIT，全文见 `LICENSE-ip2region.md` |
| `ip2asn-combined.tsv.gz` | 地址段到 ASN、国家与机构名（IPv4 + IPv6） | [IPtoASN](https://iptoasn.com)（按 BGP 每小时更新） | Open Data Commons PDDL 1.0（公有领域） |
| `coords.tsv.gz` | ip2region 每个属地的代表坐标与精度（城市 / 省份 / 国家），由 `netgeo/gen` 生成 | 地名与坐标来自 [GeoNames](https://www.geonames.org)（`cities1000`、`CN` 的一到三级行政区、`admin1CodesASCII`、`countryInfo`） | GeoNames 数据按 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) 使用，署名：GeoNames（www.geonames.org） |
