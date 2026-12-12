package main

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// pixPayload builds a static PIX "copia e cola" (BR Code / EMV) payload.
func pixPayload(key, name, city, txid string, cents int64) string {
	f := func(id, v string) string { return fmt.Sprintf("%s%02d%s", id, len(v), v) }
	account := f("00", "br.gov.bcb.pix") + f("01", key)
	var b strings.Builder
	b.WriteString(f("00", "01"))
	b.WriteString(f("26", account))
	b.WriteString(f("52", "0000"))
	b.WriteString(f("53", "986"))
	if cents > 0 {
		b.WriteString(f("54", fmt.Sprintf("%d.%02d", cents/100, cents%100)))
	}
	b.WriteString(f("58", "BR"))
	b.WriteString(f("59", clean(name, 25)))
	b.WriteString(f("60", clean(city, 15)))
	if txid == "" {
		txid = "***"
	}
	b.WriteString(f("62", f("05", clean(txid, 25))))
	b.WriteString("6304")
	s := b.String()
	return s + fmt.Sprintf("%04X", crc16(s))
}

// clean strips accents and odd characters, uppercases and truncates.
func clean(s string, maxLen int) string {
	var out []rune
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if r < 32 || r > 126 {
			continue
		}
		out = append(out, unicode.ToUpper(r))
	}
	res := strings.TrimSpace(string(out))
	if len(res) > maxLen {
		res = res[:maxLen]
	}
	return res
}

// crc16 is CRC-16/CCITT-FALSE, as required by the BR Code spec.
func crc16(s string) uint16 {
	crc := uint16(0xFFFF)
	for i := 0; i < len(s); i++ {
		crc ^= uint16(s[i]) << 8
		for j := 0; j < 8; j++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}
