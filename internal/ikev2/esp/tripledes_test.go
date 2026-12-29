package esp

import (
	"bytes"
	"testing"
)

func TestTripleDESRoundTrip(t *testing.T) {
	tr := Transform{EncrID: 3, EncrKeyLn: 192, IntegID: 2,
		EncKey: []byte("abcdefgh12345678ABCDEFGH"), IntegKey: bytes.Repeat([]byte{7}, 20)}
	out := &SA{SPIOut: 5, SPIIn: 5, Out: tr, In: tr}
	in := &SA{SPIOut: 5, SPIIn: 5, Out: tr, In: tr}
	for _, size := range []int{1, 6, 7, 8, 9, 1280} {
		data := bytes.Repeat([]byte{byte(size)}, size)
		pkt, err := out.Encapsulate(data, 17)
		if err != nil {
			t.Fatal(size, err)
		}
		got, nh, err := in.Decapsulate(pkt)
		if err != nil || nh != 17 || !bytes.Equal(got, data) {
			t.Fatal(size, nh, err)
		}
	}
}
