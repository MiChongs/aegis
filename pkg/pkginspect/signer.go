package pkginspect

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"unicode/utf16"
)

// APK 签名块（APK Signature Scheme v2 / v3 / v3.1）只取第一个签名者的第一张证书，用于展示与核对，不做验签。
//
// 宽松许可的 Go 库里没有能读 v2/v3 签名块的实现（avast/apkverifier 是 LGPL-3.0），
// 这里按 https://source.android.com/docs/security/features/apksigning/v2 的块结构读取，
// 与控制台浏览器端的 readApkSigner（aegis-console/src/lib/package-inspector/formats.ts）逐步对应；
// 证书本身用 crypto/x509 解析。

const (
	sigBlockMagic = "APK Sig Block 42"
	schemeV2      = 0x7109871a
	schemeV3      = 0xf05368c0
	schemeV31     = 0x1b93ad61

	eocdSignature   = 0x06054b50
	eocdMinSize     = 22
	eocdMaxComment  = 0xffff
	sigBlockMaxSize = 64 << 20
)

var errMalformedBlock = errors.New("签名块结构异常")

// centralDirectoryOffset 从文件末尾的 EOCD 记录读中央目录的起点。
func centralDirectoryOffset(r io.ReaderAt, size int64) (int64, error) {
	tail := int64(eocdMinSize + eocdMaxComment)
	if tail > size {
		tail = size
	}
	buf := make([]byte, tail)
	if _, err := r.ReadAt(buf, size-tail); err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	for i := len(buf) - eocdMinSize; i >= 0; i-- {
		if binary.LittleEndian.Uint32(buf[i:]) != eocdSignature {
			continue
		}
		commentLen := int(binary.LittleEndian.Uint16(buf[i+20:]))
		if i+eocdMinSize+commentLen != len(buf) {
			continue
		}
		offset := binary.LittleEndian.Uint32(buf[i+16:])
		if offset == 0xffffffff {
			return 0, errors.New("ZIP64 安装包暂不读取签名块")
		}
		return int64(offset), nil
	}
	return 0, errors.New("没有找到 ZIP 目录结尾记录")
}

// ReadAPKSigner 读签名块里第一个签名者的第一张证书。没有 v2/v3 签名（只有 v1 或未签名）时返回 nil, nil。
func ReadAPKSigner(r io.ReaderAt, size int64) (*Signer, error) {
	cdOffset, err := centralDirectoryOffset(r, size)
	if err != nil {
		return nil, err
	}
	if cdOffset < 32 {
		return nil, nil
	}
	footer := make([]byte, 24)
	if _, err := r.ReadAt(footer, cdOffset-24); err != nil {
		return nil, err
	}
	if string(footer[8:24]) != sigBlockMagic {
		return nil, nil
	}
	blockSize := binary.LittleEndian.Uint64(footer[0:8])
	if blockSize > sigBlockMaxSize || int64(blockSize)+8 > cdOffset {
		return nil, errMalformedBlock
	}
	block := make([]byte, blockSize+8)
	if _, err := r.ReadAt(block, cdOffset-int64(blockSize)-8); err != nil {
		return nil, err
	}

	// 块：size(u64) | 若干 [len(u64) | id(u32) | value] | size(u64) | magic(16)
	schemes := map[uint32][]byte{}
	end := len(block) - 24
	for p := 8; p+12 <= end; {
		n := binary.LittleEndian.Uint64(block[p:])
		if n < 4 || n > uint64(end-p-8) {
			return nil, errMalformedBlock
		}
		id := binary.LittleEndian.Uint32(block[p+8:])
		schemes[id] = block[p+12 : p+8+int(n)]
		p += 8 + int(n)
	}
	for _, scheme := range []struct {
		id    uint32
		label string
	}{{schemeV31, "v3.1"}, {schemeV3, "v3"}, {schemeV2, "v2"}} {
		value, ok := schemes[scheme.id]
		if !ok {
			continue
		}
		der, err := firstCertificate(value)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(der)
		signer := &Signer{Scheme: scheme.label, SHA256: hex.EncodeToString(sum[:])}
		if cert, err := x509.ParseCertificate(der); err == nil {
			signer.Subject = describeName(cert.RawSubject)
			signer.Issuer = describeName(cert.RawIssuer)
			signer.NotAfter = cert.NotAfter.UTC().Format("2006-01-02")
		}
		return signer, nil
	}
	return nil, nil
}

// lengthPrefixed 读一个 u32 长度前缀的片段，返回片段与其后的剩余部分。
func lengthPrefixed(data []byte) (item, rest []byte, err error) {
	if len(data) < 4 {
		return nil, nil, errMalformedBlock
	}
	n := binary.LittleEndian.Uint32(data)
	if uint64(n) > uint64(len(data)-4) {
		return nil, nil, errMalformedBlock
	}
	return data[4 : 4+n], data[4+n:], nil
}

// firstCertificate signers → 第一个 signer → signed data → digests、certificates → 第一张证书。
func firstCertificate(value []byte) ([]byte, error) {
	signers, _, err := lengthPrefixed(value)
	if err != nil {
		return nil, err
	}
	signer, _, err := lengthPrefixed(signers)
	if err != nil {
		return nil, err
	}
	signed, _, err := lengthPrefixed(signer)
	if err != nil {
		return nil, err
	}
	_, afterDigests, err := lengthPrefixed(signed)
	if err != nil {
		return nil, err
	}
	certs, _, err := lengthPrefixed(afterDigests)
	if err != nil {
		return nil, err
	}
	cert, _, err := lengthPrefixed(certs)
	if err != nil {
		return nil, err
	}
	if len(cert) == 0 {
		return nil, errMalformedBlock
	}
	return cert, nil
}

var nameOIDs = map[string]string{
	"2.5.4.3": "CN", "2.5.4.10": "O", "2.5.4.11": "OU", "2.5.4.7": "L", "2.5.4.8": "ST", "2.5.4.6": "C",
}

// describeName 按证书里的原始顺序写成「CN=…, O=…」，与控制台的显示一致
// （pkix.Name.String 会倒序并转义，不便与浏览器端结果对照）。
func describeName(raw []byte) string {
	var rdns []asn1.RawValue
	var seq asn1.RawValue
	if _, err := asn1.Unmarshal(raw, &seq); err != nil {
		return ""
	}
	rest := seq.Bytes
	for len(rest) > 0 {
		var set asn1.RawValue
		var err error
		if rest, err = asn1.Unmarshal(rest, &set); err != nil {
			return ""
		}
		rdns = append(rdns, set)
	}
	var parts []string
	for _, set := range rdns {
		inner := set.Bytes
		for len(inner) > 0 {
			var attr struct {
				Type  asn1.ObjectIdentifier
				Value asn1.RawValue
			}
			var err error
			if inner, err = asn1.Unmarshal(inner, &attr); err != nil {
				break
			}
			key, ok := nameOIDs[attr.Type.String()]
			if !ok {
				continue
			}
			parts = append(parts, key+"="+decodeDirectoryString(attr.Value))
		}
	}
	return strings.Join(parts, ", ")
}

func decodeDirectoryString(v asn1.RawValue) string {
	if v.Tag == asn1.TagBMPString {
		if len(v.Bytes)%2 != 0 {
			return ""
		}
		units := make([]uint16, len(v.Bytes)/2)
		for i := range units {
			units[i] = binary.BigEndian.Uint16(v.Bytes[2*i:])
		}
		return string(utf16.Decode(units))
	}
	return string(bytes.ToValidUTF8(v.Bytes, []byte("\uFFFD")))
}
