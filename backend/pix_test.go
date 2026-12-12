package main

import (
	"strings"
	"testing"
)

func TestCRC16(t *testing.T) {
	if got := crc16("123456789"); got != 0x29B1 {
		t.Fatalf("crc16 = %04X, want 29B1", got)
	}
	// Example payload from the Banco Central BR Code manual.
	ex := "00020126580014br.gov.bcb.pix0136123e4567-e12b-12d1-a456-4266554400005204000053039865802BR5913Fulano de Tal6008BRASILIA62070503***6304"
	if got := crc16(ex); got != 0x1D3D {
		t.Fatalf("crc16(example) = %04X, want 1D3D", got)
	}
}

func TestPixPayload(t *testing.T) {
	got := pixPayload("24556947634", "Bolão Família", "São Paulo", "MVABC123", 1200)
	want := "00020126330014br.gov.bcb.pix0111245569476345204000053039865405" +
		"12.005802BR5913BOLAO FAMILIA6009SAO PAULO62120508MVABC1236304"
	if !strings.HasPrefix(got, want) {
		t.Fatalf("payload\n got %s\nwant %s....", got, want)
	}
	if len(got) != len(want)+4 {
		t.Fatalf("bad length %d", len(got))
	}
}
