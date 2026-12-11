import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { formatIban } from "../../src/lib/iban";
import { REVIEW_STATEMENT_IBAN } from "../../src/lib/testing/fixtures/review-files";

const SUPPORT_PAGE = fileURLToPath(
  new URL("../../docs/support.html", import.meta.url),
);

const TITLE = "Files for App Review";
const DESCRIPTION =
  "Fictional sample files for testing Kept: a Swiss QR-bill and two bank statements.";

function body(today: string): string {
  return `<main class="doc" id="content">
      <span class="kicker">Kept apps</span>
      <h1>${TITLE}</h1>
      <p class="meta">
        Sample files for the two things that need a file: adding a bill and
        importing a bank statement. Everything in them is fictional (names,
        accounts and amounts), and the dates follow the day this page was built
        (${today}). Open the files on the phone, save them to Files or Photos,
        and choose them in the app.
      </p>

      <h2>Add a bill</h2>
      <p>
        In the app open <strong>Bills</strong>, tap <strong>+</strong> and
        choose a file or scan. The bill is an invoice from "Example Utilities
        AG" with a Swiss QR-bill payment part; Kept reads the creditor, account,
        amount, reference and due date from the QR code.
      </p>
      <ul>
        <li>
          <a href="qr-bill.pdf">qr-bill.pdf</a>: the whole invoice as a PDF.
          Choose it from Files with <strong>Choose file</strong>.
        </li>
        <li>
          <a href="qr-bill.png">qr-bill.png</a>: the payment part as an image.
          Save it to Photos and choose it from there, or show it on a second
          screen and point the camera at it with <strong>Scan</strong>.
        </li>
      </ul>

      <h2>Import a statement</h2>
      <p>
        First create an account, for example "Review test" in CHF, with the
        account number <code>${formatIban(REVIEW_STATEMENT_IBAN)}</code> so the
        statement finds it. Then open <strong>Import</strong>, choose that
        account and the file. Thirteen bookings from the last 30 days are
        previewed before anything is saved.
      </p>
      <ul>
        <li>
          <a href="statement-camt053.xml">statement-camt053.xml</a>: a bank
          statement in the camt.053 format. Opening and closing balances are
          included, and the columns need no setup.
        </li>
        <li>
          <a href="statement.csv">statement.csv</a>: the same bookings as a
          CSV export (semicolons, dd.mm.yyyy dates, separate debit and credit
          columns). Kept shows the column mapping screen: map the booking date,
          the text, debit and credit, and the balance, and set the date format
          to dd.mm.yyyy and the currency to CHF.
        </li>
      </ul>
      <p>
        Importing the same file twice does not duplicate bookings, so the
        statements can be tried again after undoing an import.
      </p>
    </main>`;
}

/**
 * The page, made from the support page's frame (navigation, footer, theme switch) so it follows the
 * other pages. It sits one folder below them, so their relative links get a step up.
 */
export async function buildIndexHtml(today: string): Promise<string> {
  const frame = await readFile(SUPPORT_PAGE, "utf8");
  const needs = [
    "<main",
    "</main>",
    "<title>",
    'name="description"',
    'aria-current="page"',
  ];
  for (const marker of needs) {
    if (!frame.includes(marker)) {
      throw new Error(`docs/support.html no longer has ${marker}`);
    }
  }
  const marker = "<!-- page body -->";
  return frame
    .replace(/<main[\s\S]*<\/main>/, marker)
    .replace(/<title>[^<]*<\/title>/, () => `<title>${TITLE} · Kept</title>`)
    .replace(
      /(<meta\s+name="description"\s+content=")[^"]*(")/,
      (_, open: string, close: string) => `${open}${DESCRIPTION}${close}`,
    )
    .replace(
      /(<meta name="viewport"[^>]*>)/,
      (tag) => `${tag}\n    <meta name="robots" content="noindex" />`,
    )
    .replace(/ aria-current="page"/g, "")
    .replace(
      /\b(href|src)="(?!https?:|#|mailto:)([^"]*)"/g,
      (_, attr: string, url: string) =>
        url === "./" ? `${attr}="../"` : `${attr}="../${url}"`,
    )
    .replace(marker, () => body(today));
}
