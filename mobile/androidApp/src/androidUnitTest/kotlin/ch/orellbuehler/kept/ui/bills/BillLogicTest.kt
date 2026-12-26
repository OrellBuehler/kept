package ch.orellbuehler.kept.ui.bills

import ch.orellbuehler.kept.model.ApiJson
import ch.orellbuehler.kept.model.BillCandidate
import ch.orellbuehler.kept.model.BillDraft
import ch.orellbuehler.kept.model.BillExtraction
import ch.orellbuehler.kept.model.BillGroups
import ch.orellbuehler.kept.model.BillItem
import ch.orellbuehler.kept.model.BillSuggestion
import ch.orellbuehler.kept.model.BillsPage
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class BillLogicTest {
    private fun suggestion(fields: String) =
        ApiJson.decodeFromString<BillSuggestion>(
            """{"billId":"b","transactionId":"t","bill":{"id":"b"},"transaction":{"id":"t"},$fields}""",
        )

    @Test
    fun saysWhyASuggestionNeedsALook() {
        val otherAccount = suggestion(""""ambiguous":true,"ibanMismatch":true,"otherBills":0,"otherPayments":0""")
        assertEquals(listOf(SuggestionNote.IBAN_MISMATCH), suggestionNotes(otherAccount))
        val several = suggestion(""""ambiguous":true,"ibanMismatch":false,"otherBills":1,"otherPayments":2""")
        assertEquals(listOf(SuggestionNote.OTHER_PAYMENTS, SuggestionNote.OTHER_BILLS), suggestionNotes(several))
        // The competing pair was dismissed: nothing left to warn about.
        val dismissed = suggestion(""""ambiguous":true,"ibanMismatch":false,"otherBills":0,"otherPayments":0""")
        assertEquals(emptyList(), suggestionNotes(dismissed))
    }

    @Test
    fun anOlderServerOnlySaysThatThereAreSeveralMatches() {
        assertEquals(listOf(SuggestionNote.SEVERAL_MATCHES), suggestionNotes(suggestion(""""ambiguous":true""")))
        assertEquals(emptyList(), suggestionNotes(suggestion(""""ambiguous":false""")))
    }

    // Formatting only chunks characters, so the tests use plain letters and digits rather than IBAN-shaped values.
    private val iban = "ABCDEFGHIJKLMNOPQRSTU"
    private val ibanGrouped = "ABCD EFGH IJKL MNOP QRST U"
    private val qrr = "123456789012345678901234567"
    private val qrrGrouped = "12 34567 89012 34567 89012 34567"
    private val scor = "RFABCDEFGH"
    private val scorGrouped = "RFAB CDEF GH"

    private fun bill(
        status: String = "open",
        overdue: Boolean = false,
        dueInDays: Int? = null,
        amount: Long? = 10000,
        remaining: Long? = amount,
    ) = BillItem(
        id = "b",
        currency = "CHF",
        status = status,
        overdue = overdue,
        dueInDays = dueInDays,
        amount = amount,
        remaining = remaining,
    )

    @Test
    fun listQueryContainsOnlyWhatDiffersFromTheDefaults() {
        assertEquals(emptyMap(), billListQuery("", "all", 1))
        assertEquals(mapOf("q" to "dental", "status" to "paid", "page" to "3"), billListQuery(" dental ", "paid", 3))
        assertEquals(emptyMap(), billListQuery("   ", "all", 1))
        assertEquals(mapOf("q" to "x", "page" to "2"), candidateQuery("x", 2))
    }

    @Test
    fun dueHintFollowsTheWeb() {
        assertEquals(DueHint.Overdue(3), dueHint(bill(overdue = true, dueInDays = -3)))
        assertEquals(DueHint.Today, dueHint(bill(dueInDays = 0)))
        assertEquals(DueHint.Tomorrow, dueHint(bill(dueInDays = 1)))
        assertEquals(DueHint.InDays(12), dueHint(bill(status = "partially_paid", dueInDays = 12)))
        assertNull(dueHint(bill(status = "paid", dueInDays = 5)))
        assertNull(dueHint(bill(dueInDays = null)))
        assertNull(dueHint(bill(status = "paid", overdue = false, dueInDays = -9)))
    }

    @Test
    fun remainingIsShownForPartialPaymentsOnly() {
        assertTrue(showsRemaining(bill(status = "partially_paid", remaining = 500)))
        assertEquals(false, showsRemaining(bill()))
        assertEquals(false, showsRemaining(bill(status = "partially_paid", amount = null, remaining = null)))
    }

    @Test
    fun amountToPayIsWhatIsLeft() {
        assertEquals(35000, amountToPay(bill(status = "partially_paid", amount = 60000, remaining = 35000)))
        assertEquals(10000, amountToPay(bill()))
        assertNull(amountToPay(bill(status = "paid", remaining = 0)))
        assertNull(amountToPay(bill(amount = null, remaining = null)))
    }

    @Test
    fun pdfWarningsStayWhileMoneyIsOwed() {
        val extraction = BillExtraction("qr", listOf("Check the amount"))
        listOf("open", "partially_paid", "credit_due").forEach { status ->
            assertEquals(extraction.warnings, billWarnings(BillItem("b", status = status, extraction = extraction)))
        }
        listOf("paid", "overpaid", "cancelled").forEach { status ->
            assertTrue(billWarnings(BillItem("b", status = status, extraction = extraction)).isEmpty())
        }
    }

    @Test
    fun theSlipPickerReplacesTheSlipWarning() {
        val slips = "The PDF has 3 payment slips. Check that this bill is for the right one."
        assertEquals(listOf("Other"), warningsBesidesSlips(listOf(slips, "Other"), 3))
        assertEquals(listOf(slips), warningsBesidesSlips(listOf(slips), 0))
        assertEquals(mapOf("document" to "d", "slip" to "2"), newBillQuery("d", 2))
        assertTrue(newBillQuery(null, null).isEmpty())
    }

    @Test
    fun toPayListsEveryOpenBillOnceInUrgencyOrder() {
        val late = bill().copy(id = "late")
        val soon = bill().copy(id = "soon")
        val later = bill().copy(id = "later")
        val page =
            BillsPage(
                groups = BillGroups(overdue = listOf(late), dueSoon = listOf(soon)),
                openLater = listOf(later, soon),
            )
        assertEquals(listOf("late", "soon", "later"), billsToPay(page).map { it.id })
    }

    @Test
    fun suggestionsAreGroupedByPayment() {
        val first = suggestion(""""ambiguous":true""")
        val second = first.copy(billId = "c", bill = first.bill.copy(id = "c"))
        val other = first.copy(transactionId = "u")
        val groups = suggestionGroups(listOf(first, other, second))
        assertEquals(listOf(2, 1), groups.map { it.size })
        assertTrue(sameBillTwice(groups.first()))
        assertEquals(false, sameBillTwice(groups.last()))
    }

    @Test
    fun theNextStepDependsOnTheStatus() {
        assertEquals(FindLabel.THE_PAYMENT, findLabel(bill()))
        assertEquals(FindLabel.ANOTHER, findLabel(bill(status = "partially_paid")))
        assertEquals(FindLabel.REFUND, findLabel(bill(status = "credit_due")))
        assertEquals(FindLabel.LINK, findLabel(bill(status = "paid")))
        assertEquals(FindLabel.LINK_ANOTHER, findLabel(bill(status = "paid").copy(allocationCount = 1)))
        assertTrue(isUnsettled(bill(status = "overpaid")))
        assertEquals(false, isUnsettled(bill(status = "cancelled")))
    }

    @Test
    fun theStateOfABillFollowsTheWeb() {
        assertEquals(BillState.Unpaid(true), billState(bill(overdue = true)))
        assertEquals(BillState.PartlyPaid(500), billState(bill(status = "partially_paid", remaining = 500)))
        assertEquals(BillState.RefundWaiting(null), billState(bill(status = "credit_due")))
        assertEquals(BillState.Overpaid(200, false), billState(bill(status = "overpaid").copy(settled = 10200)))
        assertEquals(BillState.Paid("2026-03-01", false), billState(bill(status = "paid").copy(lastPaymentDate = "2026-03-01")))
    }

    @Test
    fun likelyCandidatesAreMarkedWhenTheServerSaysSo() {
        val old = ApiJson.decodeFromString<BillCandidate>("""{"id":"t"}""")
        assertEquals(emptyList(), candidateMatches(old))
        val ranked = ApiJson.decodeFromString<BillCandidate>("""{"id":"t","sameAmount":true,"sameCreditor":true}""")
        assertEquals(listOf(CandidateMatch.AMOUNT, CandidateMatch.PAYEE), candidateMatches(ranked))
    }

    @Test
    fun formatsIbansAndReferences() {
        assertEquals(ibanGrouped, formatIban(iban.lowercase()))
        assertEquals("ABCD •••• •••• •••• •RST U", maskIban(iban))
        assertEquals("•••", maskIban("abc"))
        assertEquals(qrrGrouped, formatReference(qrr))
        assertEquals(scorGrouped, formatReference(scor.lowercase()))
        assertEquals("free text", formatReference(" free text "))
        assertEquals(iban, compact(ibanGrouped.lowercase()))
    }

    @Test
    fun findsTheDocumentOfAnUploadRedirect() {
        assertEquals("abc-1", documentIdOfRedirect("/bills/new?document=abc-1"))
        assertNull(documentIdOfRedirect("/bills/xyz"))
        assertNull(documentIdOfRedirect("/bills/new"))
        assertNull(documentIdOfRedirect("/bills/new?document="))
    }

    @Test
    fun theFormSendsEveryFieldOfTheWebForm() {
        val names = BillFormValues().fields().map { it.first }
        assertEquals(
            listOf(
                "kind",
                "creditorName",
                "creditorIban",
                "amount",
                "currency",
                "issueDate",
                "dueDate",
                "reference",
                "referenceType",
                "message",
                "invoiceNumber",
                "expectedAccountId",
                "notes",
                "taxYear",
            ),
            names,
        )
        assertEquals(names.toSet(), billFormFieldNames - "documentId")
        val values = BillFormValues(creditorName = "A", amount = "12.50", taxYear = "2025")
        assertEquals(values, BillFormValues.of(values.toList()))
    }

    @Test
    fun theAddressOfTheDocumentIsSentWithItsIban() {
        val draft = BillDraft(creditorIban = iban, creditorStreet = "Samplestrasse", creditorTown = "Example", creditorCountry = "CH")
        val values = draftToFormValues(draft, "CHF")
        assertEquals(
            listOf("Samplestrasse", "", "", "Example", "CH"),
            values
                .fields()
                .filter { it.first.startsWith("creditor") }
                .drop(2)
                .map { it.second },
        )
        assertEquals(values, BillFormValues.of(values.toList()))
        assertEquals(14, values.copy(creditorIban = "").fields().size)
        assertEquals(14, draftToFormValues(draft.copy(creditorTown = null), "CHF").fields().size)
        assertEquals("Example", mergeRereadDraft(BillFormValues(), draft, "qr", hasAllocations = false).address?.town)
    }

    @Test
    fun errorsOfUnknownFieldsBecomeTheFormError() {
        assertEquals("boom", billFormError(mapOf("form" to "boom", "amount" to "x")))
        assertEquals("nope", billFormError(mapOf("amount" to "x", "id" to "nope")))
        assertNull(billFormError(mapOf("amount" to "x")))
    }

    @Test
    fun aBillFillsTheEditForm() {
        val values =
            billToFormValues(
                BillItem(
                    id = "b",
                    kind = "credit_note",
                    creditorName = "Example AG",
                    creditorIban = iban,
                    amount = 194975,
                    currency = "CHF",
                    reference = qrr,
                    referenceType = "QRR",
                    taxYear = 2025,
                    expectedAccountId = "acc",
                ),
            )
        assertEquals("credit_note", values.kind)
        assertEquals("1949.75", values.amount)
        assertEquals(ibanGrouped, values.creditorIban)
        assertEquals(qrrGrouped, values.reference)
        assertEquals("2025", values.taxYear)
        assertEquals("", values.dueDate)
        assertEquals("acc", values.expectedAccountId)
    }

    @Test
    fun aDraftFillsTheNewForm() {
        val empty = draftToFormValues(null, "EUR")
        assertEquals("EUR", empty.currency)
        assertEquals("invoice", empty.kind)
        val values =
            draftToFormValues(
                BillDraft(creditorName = "Example", amount = "10.00", currency = "CHF", creditorIban = iban),
                "EUR",
            )
        assertEquals("CHF", values.currency)
        assertEquals("10.00", values.amount)
        assertEquals(ibanGrouped, values.creditorIban)
        assertEquals("EUR", draftToFormValues(BillDraft(creditorName = "x"), "EUR").currency)
    }

    @Test
    fun aRereadOnlyReplacesWhatTheDocumentYielded() {
        val base = BillFormValues(creditorName = "Old", amount = "5.00", currency = "CHF", message = "keep", kind = "credit_note")
        val draft = BillDraft(kind = "invoice", creditorName = "New", amount = "", currency = "EUR", reference = scor.lowercase())
        val text = mergeRereadDraft(base, draft, "text", hasAllocations = false)
        assertEquals("New", text.creditorName)
        assertEquals("5.00", text.amount)
        assertEquals("keep", text.message)
        assertEquals("credit_note", text.kind)
        assertEquals("CHF", text.currency)
        assertEquals(scorGrouped, text.reference)
        assertEquals("EUR", mergeRereadDraft(base, draft, "qr", hasAllocations = false).currency)
        assertEquals("CHF", mergeRereadDraft(base, draft, "qr", hasAllocations = true).currency)
    }
}
