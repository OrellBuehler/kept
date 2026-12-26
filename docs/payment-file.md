# Payment file

Kept can turn open bills into one payment file (ISO 20022 `pain.001`, following the Swiss
Payment Standards). You choose the bills and the account to pay from, download the file and
upload it in your e-banking. Kept never sends anything to a bank itself, and nothing is paid
until you upload the file and release it there.

The page is under Bills, Pay bills, on the web and in the apps. An app opens the share sheet with the
file, so you can save it, send it to your computer or open it in your bank's app if that takes such files.

## Which bills work

Unpaid invoices with something left to pay, where Kept knows:

- who the bill is from, with town and country (banks require a structured address),
- the IBAN to pay to,
- the amount,
- for a QR-IBAN, the QR reference.

Supported payments:

- CHF or EUR to a Swiss or Liechtenstein IBAN,
- EUR to an IBAN of another SEPA country.

Credit notes, other currencies and other countries are not supported.

Addresses come from the QR code when a bill is read from a PDF. For older bills Kept can
read them from the stored PDF again, or you type them in.

## What your bank needs

- Your e-banking has to accept `pain.001` uploads (version `pain.001.001.09`). Some banks
  require you to activate this first.
- The account you pay from needs a Swiss or Liechtenstein IBAN that is not a QR-IBAN.
- If you add the BIC to the account's bank or provider, it goes into the file. Without it, the
  bank is identified by the clearing number in the IBAN.

## Dates

Each bill can be paid on its due date, or all on one date you choose. Overdue bills are paid
today. Saturdays and Sundays move to the following Monday; bank holidays are left to your bank.
The date can be at most a year ahead.

## Paying twice

The file is not stored and cannot be downloaded again. Kept remembers which bills were in a
file and warns you when you pick one again. If you did not upload a file, discard it. A bill
counts as paid only once its payment is imported and linked to it.

Each bill is booked on its own, so Kept can match every payment to its bill.
