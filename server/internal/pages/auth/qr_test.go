package authpages

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

// The expected symbols were produced by another encoder, byte mode, level M.
func TestQREncode(t *testing.T) {
	uri := "otpauth://totp/Kept:alex?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&issuer=Kept&algorithm=SHA1&digits=6&period=30"
	for _, c := range []struct {
		text string
		size int
		sum  string
	}{
		{"a", 21, "2e7add7dfd3288d4ed23295399f43abf38be57f9a3df265ce870eb6fa468237e"},
		{uri, 45, "aa4ee8c64331589657b137f8086493ae51d1f65e1904d16c5706acb5f587318a"},
		{strings.Repeat("x", 84), 37, "828d6d94d58d40c1ae8210987a7a1ab106fefb7b2a24eb144fd59c5d6fdad37b"},
		{strings.Repeat("y", 85), 41, "10a09bcd5abaa76d93985b118ef124d7ad0311dc005dd05ffb028f59fdcc525e"},
		{strings.Repeat("z", 150), 49, "a3be48e2ab70578d35a62a6a2643d492c4a81239bf1eacde7280e7e949efc443"},
		{strings.Repeat("w", 213), 57, "9c56a2517e81796108b8d89686483aa7f910516788a7779112e1b7d428df4465"},
	} {
		g, err := qrEncode(c.text, -1)
		if err != nil {
			t.Fatal(err)
		}
		var bits strings.Builder
		for _, dark := range g.dark {
			if dark {
				bits.WriteByte('1')
			} else {
				bits.WriteByte('0')
			}
		}
		if got := fmt.Sprintf("%x", sha256.Sum256([]byte(bits.String()))); g.size != c.size || got != c.sum {
			t.Errorf("%d bytes: size %d, symbol differs", len(c.text), g.size)
		}
	}
	url, err := qrDataURL(uri)
	if err != nil || !strings.HasPrefix(url, "data:image/png;base64,") {
		t.Fatal(url, err)
	}
}
