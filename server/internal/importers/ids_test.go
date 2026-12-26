package importers

import (
	"archive/zip"
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/example"
)

// The ids are stored in existing databases: these values must never change.

func ids(transactions []NormalizedTransaction) []string {
	var out []string
	for _, t := range transactions {
		out = append(out, strings.Join(append([]string{t.ExternalID}, t.LegacyExternalIDs...), " "))
	}
	return out
}

func check(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("ids changed:\n%q\nwant\n%q", got, want)
	}
}

func camtEntry(refs, extra string) string {
	return `<Ntry><Amt Ccy="CHF">12.50</Amt><CdtDbtInd>DBIT</CdtDbtInd><Sts>BOOK</Sts>` +
		`<BookgDt><Dt>2026-03-02</Dt></BookgDt><ValDt><Dt>2026-03-02</Dt></ValDt>` + extra +
		`<NtryDtls><TxDtls>` + refs + `<RltdPties><Cdtr><Nm>Example  Shop 😀</Nm></Cdtr></RltdPties>` +
		`<RmtInf><Ustrd>Coffee &amp; "cake" &lt;x&gt;</Ustrd></RmtInf></TxDtls></NtryDtls></Ntry>`
}

func TestCamtIDs(t *testing.T) {
	body := `<Acct><Id><IBAN>` + example.Value("IBAN_CH_SPACED") + `</IBAN></Id><Ccy>CHF</Ccy></Acct>` +
		camtEntry("", "") + camtEntry("", "") +
		camtEntry("<Refs><EndToEndId>E-1</EndToEndId></Refs>", "") +
		camtEntry("<Refs><TxId>T-1</TxId></Refs>", "<NtryRef>7</NtryRef>") +
		camtEntry("", "<AcctSvcrRef>A-1</AcctSvcrRef>")
	const hash = "hash:37148bff4e31e3ee3aa05eb5388f98414b52393120ad526302d433c83f1fdbc6"
	const legacy = "hash:e8783ba7045d77a3ee2d7f85867ca61406d79ff87fe8f68be0312c8afed15007"
	want := []string{
		hash + " " + legacy,
		hash + "#2 " + legacy + "#2",
		"e2e:E-1:2026-03-02:-1250:n-5746645ab64b66c9 " + legacy + "#3",
		"txid:T-1:2026-03-02:-1250:n-5746645ab64b66c9 ntry:7:2026-03-02:-1250",
		"acsr:A-1",
	}
	s, err := ParseCamt053("<Document><BkToCstmrStmt><Stmt>" + body + "</Stmt></BkToCstmrStmt></Document>")
	if err != nil {
		t.Fatal(err)
	}
	check(t, ids(s[0].Transactions), want)
	s, err = ParseCamt054("<Document><BkToCstmrDbtCdtNtfctn><Ntfctn>" + body + "</Ntfctn></BkToCstmrDbtCdtNtfctn></Document>")
	if err != nil {
		t.Fatal(err)
	}
	check(t, ids(s[0].Transactions), want)
}

func TestMt940IDs(t *testing.T) {
	s, err := ParseMt940(strings.Join([]string{
		":20:X", ":25:" + example.Value("IBAN_CH"), ":60F:C260301CHF100,00",
		":61:2603020302D12,50NMSCNONREF", ":86:Coffee  and cake",
		":61:2603020302D12,50NMSCNONREF", ":86:Coffee  and cake",
		":61:2603030303C5,00NTRFCUST-1", ":61:2603040304D1,00NTRFNONREF//BANK-1",
		":61:2603050305D2,00NTRFNONREF", ":86:177?00Zahlung?20EREF+E-9?21SVWZ+Rent?32Example AG",
		":62F:C260305CHF89,50", "-",
	}, "\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	const hash = "hash:bf4a30af78b664d7a026fd29ae90c5a7cbe93083d06a1765f9cefef888b606d2"
	check(t, ids(s[0].Transactions), []string{
		hash, hash + "#2", "cref:CUST-1:2026-03-03:500", "mt940:BANK-1:2026-03-04:-100",
		"e2e:E-9:2026-03-05:-200:n-427624d8137136b4",
	})
}

func TestTabularIDs(t *testing.T) {
	rows := [][]string{
		{"Date", "Name", "Amount", "Id"},
		{"02.03.2026", " Example   Shop ", "-1'234.50", ""},
		{"02.03.2026", " Example   Shop ", "-1'234.50", ""},
		{"03.03.2026", `Ünï 😀 "q" <&>`, "7", "A#1%"},
		{"03.03.2026", "", "7", "A#1%"},
	}
	profile, err := ParseMappingProfile([]byte(`{"dateFormat":"DD.MM.YYYY","thousandsSeparator":"'","amountMode":"single",
		"defaultCurrency":"CHF","columns":{"bookingDate":"Date","amount":"Amount","counterpartyName":"Name","externalId":"Id"}}`))
	if err != nil {
		t.Fatal(err)
	}
	const hash = "hash:911355511e037f843296d0bda0160e8b1f03c2f9715e22eebb688e102e9f7474"
	want := []string{hash + "#1", hash + "#2", "ref:A%231%25", "ref:A%231%25#2"}
	csv, err := ParseTabular(rows, profile)
	if err != nil {
		t.Fatal(err)
	}
	check(t, ids(csv.Transactions), want)

	var sheet strings.Builder
	sheet.WriteString("<worksheet><sheetData>")
	escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", `"`, "&quot;")
	for _, r := range rows {
		sheet.WriteString("<row>")
		for _, c := range r {
			sheet.WriteString(`<c t="inlineStr"><is><t xml:space="preserve">` + escape.Replace(c) + "</t></is></c>")
		}
		sheet.WriteString("</row>")
	}
	sheet.WriteString("</sheetData></worksheet>")
	var file bytes.Buffer
	z := zip.NewWriter(&file)
	for name, content := range map[string]string{"xl/workbook.xml": "<workbook/>", "xl/worksheets/sheet1.xml": sheet.String()} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	xlsx, err := ParseXlsxFile(file.Bytes(), profile)
	if err != nil {
		t.Fatal(err)
	}
	check(t, ids(xlsx.Transactions), want)
}
