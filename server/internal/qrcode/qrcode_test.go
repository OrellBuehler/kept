package qrcode

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

// The expected symbols were produced by another encoder, byte mode, level M.
func TestEncode(t *testing.T) {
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
		g, err := encode(c.text, -1)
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
	url, err := DataURL(uri)
	if err != nil || !strings.HasPrefix(url, "data:image/png;base64,") {
		t.Fatal(url, err)
	}
}

// The expected drawings were produced by another encoder.
func TestSVG(t *testing.T) {
	for bytes, sum := range map[int]string{
		300:  "4891e5afa0b3633a135678eddd7a4256c9fad71fdf35aec95810beb06f67e6e6",
		420:  "bdc232d7f96fa7aa51c39d24ab998cf79f2069cd85c391ff00f0fb7819b6ea81",
		600:  "4e73505f1cacf96bf3af72b48463bfab8f4ab035ce725a7e99afe9b1738ec8bd",
		997:  "2aec4a91ceb64338ad869677d6dc39f03af241fb9b4b2412cacd93bba908c83d",
		1300: "737a78ea8464bd03becd100d4032ecc8d43060c518d5524ce0e4dcc5af6fdcba",
		1800: "f8085487b24bafbb4dec09773dc2d74c22f50cc986ae3525913acdc4e070cb98",
		2331: "ce8e01f4da74d6e759996654f941db1644b3cc44cce8f2da142900eded65350a",
	} {
		got, err := SVG(strings.Repeat("Zürich ", 400)[:bytes])
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256([]byte(got))) != sum {
			t.Errorf("%d bytes: the drawing differs", bytes)
		}
	}
	if _, err := SVG(strings.Repeat("x", 2332)); err == nil {
		t.Error("a text over the limit made a code")
	}
}
