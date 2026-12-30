package pkginspect

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// 最小 XZ 解码器：dpkg-deb 默认用 xz 压缩 control.tar，标准库没有 xz，这里只为读这几 KB 的内容实现一份。
// 支持单个 LZMA2 过滤器（xz 与 dpkg 的默认产物），不支持 BCJ / Delta 过滤器，不核对校验和。
// 输出直接充当字典：不按声明的字典大小分配内存，占用只由 limit 决定。
// 与控制台 package-inspector/xz.ts 是同一份算法。

var (
	errXZFormat = errors.New("xz 数据损坏")
	errXZLimit  = errors.New("xz 解压后过大")
	xzMagic     = []byte{0xfd, '7', 'z', 'X', 'Z', 0}
)

func decodeXZ(data []byte, limit int) ([]byte, error) {
	if len(data) < 12 || !bytes.Equal(data[:6], xzMagic) {
		return nil, errXZFormat
	}
	var checkSize int
	switch data[7] & 0x0f {
	case 0:
	case 1:
		checkSize = 4
	case 4:
		checkSize = 8
	case 10:
		checkSize = 32
	default:
		return nil, errXZFormat
	}
	d := &lzma2Decoder{in: data, limit: limit}
	p := 12
	for {
		if p >= len(data) {
			return nil, errXZFormat
		}
		if data[p] == 0 { // 索引，后面没有数据块了
			return d.out, nil
		}
		headerSize := (int(data[p]) + 1) * 4
		if p+headerSize > len(data) {
			return nil, errXZFormat
		}
		if err := checkXZBlockHeader(data[p : p+headerSize]); err != nil {
			return nil, err
		}
		start := p + headerSize
		end, err := d.decode(start)
		if err != nil {
			return nil, err
		}
		p = end + (4-(end-start)%4)%4 + checkSize
	}
}

// checkXZBlockHeader 确认数据块只用了一个 LZMA2 过滤器。
func checkXZBlockHeader(h []byte) error {
	flags := h[1]
	if flags&0x03 != 0 {
		return errors.New("不支持的 xz 过滤器")
	}
	p := 2
	for _, bit := range []byte{0x40, 0x80} { // 可选的压缩后、压缩前大小
		if flags&bit == 0 {
			continue
		}
		_, n := binary.Uvarint(h[p:])
		if n <= 0 {
			return errXZFormat
		}
		p += n
	}
	if id, n := binary.Uvarint(h[p:]); n <= 0 || id != 0x21 {
		return errors.New("不支持的 xz 过滤器")
	}
	return nil
}

const (
	lzmaStates   = 12
	lzmaProbInit = 1 << 10
)

type lzmaLenDecoder struct {
	choice, choice2 uint16
	low, mid        [16][8]uint16
	high            [256]uint16
}

type lzmaProbs struct {
	isMatch, isRep0Long              [lzmaStates][16]uint16
	isRep, isRepG0, isRepG1, isRepG2 [lzmaStates]uint16
	posSlot                          [4][64]uint16
	special                          [128]uint16
	align                            [16]uint16
	matchLen, repLen                 lzmaLenDecoder
	literal                          [0x300 << 4]uint16
}

type lzma2Decoder struct {
	in    []byte
	out   []byte
	limit int

	dictStart  int
	probs      lzmaProbs
	lc, lp, pb uint
	state      int
	rep        [4]int
	ready      bool // 已经有过带参数的状态重置

	pos, end    int // 当前 LZMA 块在 in 里的读取位置与终点
	rng, code   uint32
	corruptRead bool
}

func initProbs(p []uint16) {
	for i := range p {
		p[i] = lzmaProbInit
	}
}

func (l *lzmaLenDecoder) reset() {
	l.choice, l.choice2 = lzmaProbInit, lzmaProbInit
	for i := range l.low {
		initProbs(l.low[i][:])
		initProbs(l.mid[i][:])
	}
	initProbs(l.high[:])
}

func (d *lzma2Decoder) resetState() {
	p := &d.probs
	for i := range lzmaStates {
		initProbs(p.isMatch[i][:])
		initProbs(p.isRep0Long[i][:])
	}
	for _, list := range [][]uint16{p.isRep[:], p.isRepG0[:], p.isRepG1[:], p.isRepG2[:], p.special[:], p.align[:], p.literal[:]} {
		initProbs(list)
	}
	for i := range p.posSlot {
		initProbs(p.posSlot[i][:])
	}
	p.matchLen.reset()
	p.repLen.reset()
	d.state = 0
	d.rep = [4]int{}
}

// decode 从 p 起解一段 LZMA2 数据，返回结束标记之后的位置。
func (d *lzma2Decoder) decode(p int) (int, error) {
	in := d.in
	for {
		if p >= len(in) {
			return 0, errXZFormat
		}
		control := in[p]
		if control == 0 {
			return p + 1, nil
		}
		if control < 0x80 { // 未压缩块
			if control > 2 || p+3 > len(in) {
				return 0, errXZFormat
			}
			size := int(binary.BigEndian.Uint16(in[p+1:])) + 1
			p += 3
			if p+size > len(in) {
				return 0, errXZFormat
			}
			if len(d.out)+size > d.limit {
				return 0, errXZLimit
			}
			if control == 1 {
				d.dictStart = len(d.out)
			}
			d.out = append(d.out, in[p:p+size]...)
			p += size
			continue
		}
		if p+6 > len(in) {
			return 0, errXZFormat
		}
		unpacked := int(control&0x1f)<<16 + int(binary.BigEndian.Uint16(in[p+1:])) + 1
		packed := int(binary.BigEndian.Uint16(in[p+3:])) + 1
		p += 5
		reset := control >> 5 & 3
		if reset == 3 {
			d.dictStart = len(d.out)
		}
		if reset >= 2 {
			props := uint(in[p])
			p++
			if props >= 9*5*5 {
				return 0, errXZFormat
			}
			d.lc, d.lp, d.pb = props%9, props/9%5, props/45
			if d.lc+d.lp > 4 {
				return 0, errXZFormat
			}
			d.ready = true
		}
		if !d.ready || p+packed > len(in) {
			return 0, errXZFormat
		}
		if reset >= 1 {
			d.resetState()
		}
		if len(d.out)+unpacked > d.limit {
			return 0, errXZLimit
		}
		d.pos, d.end = p, p+packed
		if err := d.decodeChunk(len(d.out) + unpacked); err != nil {
			return 0, err
		}
		p += packed
	}
}

func (d *lzma2Decoder) readByte() uint32 {
	if d.pos >= d.end {
		d.corruptRead = true
		return 0
	}
	b := d.in[d.pos]
	d.pos++
	return uint32(b)
}

func (d *lzma2Decoder) bit(prob *uint16) int {
	bound := (d.rng >> 11) * uint32(*prob)
	bit := 0
	if d.code < bound {
		d.rng = bound
		*prob += (2048 - *prob) >> 5
	} else {
		d.rng -= bound
		d.code -= bound
		*prob -= *prob >> 5
		bit = 1
	}
	if d.rng < 1<<24 {
		d.rng <<= 8
		d.code = d.code<<8 | d.readByte()
	}
	return bit
}

func (d *lzma2Decoder) tree(probs []uint16, bits int) int {
	m := 1
	for range bits {
		m = m<<1 | d.bit(&probs[m])
	}
	return m - 1<<bits
}

// reverseTree 低位在前的比特树，probs[1] 是树根。
func (d *lzma2Decoder) reverseTree(probs []uint16, bits int) int {
	m, value := 1, 0
	for i := range bits {
		b := d.bit(&probs[m])
		m = m<<1 | b
		value |= b << i
	}
	return value
}

func (d *lzma2Decoder) length(l *lzmaLenDecoder, posState int) int {
	if d.bit(&l.choice) == 0 {
		return 2 + d.tree(l.low[posState][:], 3)
	}
	if d.bit(&l.choice2) == 0 {
		return 10 + d.tree(l.mid[posState][:], 3)
	}
	return 18 + d.tree(l.high[:], 8)
}

// distance 返回匹配距离减一。
func (d *lzma2Decoder) distance(length int) int {
	slot := d.tree(d.probs.posSlot[min(length-2, 3)][:], 6)
	if slot < 4 {
		return slot
	}
	direct := slot>>1 - 1
	dist := (2 | slot&1) << direct
	if slot < 14 {
		// 各 slot 的比特树首尾相接，树根下标 1 落在 dist-slot+1
		return dist + d.reverseTree(d.probs.special[dist-slot:], direct)
	}
	high := 0
	for range direct - 4 {
		d.rng >>= 1
		b := 0
		if d.code >= d.rng {
			d.code -= d.rng
			b = 1
		}
		high = high<<1 | b
		if d.rng < 1<<24 {
			d.rng <<= 8
			d.code = d.code<<8 | d.readByte()
		}
	}
	return dist + high<<4 + d.reverseTree(d.probs.align[:], 4)
}

func (d *lzma2Decoder) decodeChunk(target int) error {
	d.readByte()
	d.rng, d.code = 0xffffffff, 0
	for range 4 {
		d.code = d.code<<8 | d.readByte()
	}
	p := &d.probs
	for len(d.out) < target {
		if d.corruptRead {
			return errXZFormat
		}
		pos := len(d.out) - d.dictStart
		posState := pos & (1<<d.pb - 1)
		if d.bit(&p.isMatch[d.state][posState]) == 0 {
			if err := d.literalByte(pos); err != nil {
				return err
			}
			continue
		}
		var length int
		if d.bit(&p.isRep[d.state]) == 0 {
			length = d.length(&p.matchLen, posState)
			d.rep = [4]int{d.distance(length), d.rep[0], d.rep[1], d.rep[2]}
			d.state = nextState(d.state, 7, 10)
		} else {
			if d.bit(&p.isRepG0[d.state]) == 0 {
				if d.bit(&p.isRep0Long[d.state][posState]) == 0 {
					if d.rep[0] >= pos {
						return errXZFormat
					}
					d.state = nextState(d.state, 9, 11)
					d.out = append(d.out, d.out[len(d.out)-d.rep[0]-1])
					continue
				}
			} else if d.bit(&p.isRepG1[d.state]) == 0 {
				d.rep = [4]int{d.rep[1], d.rep[0], d.rep[2], d.rep[3]}
			} else if d.bit(&p.isRepG2[d.state]) == 0 {
				d.rep = [4]int{d.rep[2], d.rep[0], d.rep[1], d.rep[3]}
			} else {
				d.rep = [4]int{d.rep[3], d.rep[0], d.rep[1], d.rep[2]}
			}
			length = d.length(&p.repLen, posState)
			d.state = nextState(d.state, 8, 11)
		}
		if d.rep[0] >= pos || len(d.out)+length > target {
			return errXZFormat
		}
		for range length {
			d.out = append(d.out, d.out[len(d.out)-d.rep[0]-1])
		}
	}
	if d.corruptRead {
		return errXZFormat
	}
	return nil
}

func nextState(state, afterLiteral, afterMatch int) int {
	if state < 7 {
		return afterLiteral
	}
	return afterMatch
}

func (d *lzma2Decoder) literalByte(pos int) error {
	prev := 0
	if pos > 0 {
		prev = int(d.out[len(d.out)-1])
	}
	context := (pos&(1<<d.lp-1))<<d.lc + prev>>(8-d.lc)
	probs := d.probs.literal[0x300*context:]
	symbol := 1
	if d.state >= 7 { // 紧跟在匹配之后：用上一个距离处的字节作上下文
		if d.rep[0] >= pos {
			return errXZFormat
		}
		match := int(d.out[len(d.out)-d.rep[0]-1])
		for symbol < 0x100 {
			matchBit := match >> 7 & 1
			match <<= 1
			b := d.bit(&probs[(1+matchBit)<<8+symbol])
			symbol = symbol<<1 | b
			if matchBit != b {
				break
			}
		}
	}
	for symbol < 0x100 {
		symbol = symbol<<1 | d.bit(&probs[symbol])
	}
	d.out = append(d.out, byte(symbol))
	switch {
	case d.state < 4:
		d.state = 0
	case d.state < 10:
		d.state -= 3
	default:
		d.state -= 6
	}
	return nil
}
