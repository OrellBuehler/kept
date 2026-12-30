package ch.orellbuehler.kept.ui.pension

import androidx.annotation.StringRes
import ch.orellbuehler.kept.Amounts
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.PensionAccount
import ch.orellbuehler.kept.model.PensionCanton
import ch.orellbuehler.kept.model.PensionCertificate
import ch.orellbuehler.kept.model.PensionEarly
import ch.orellbuehler.kept.model.PensionLumpSumTax
import ch.orellbuehler.kept.model.PensionPage
import ch.orellbuehler.kept.model.PensionPayout
import ch.orellbuehler.kept.model.PensionPhase
import ch.orellbuehler.kept.model.PensionProfile
import ch.orellbuehler.kept.model.PensionReading
import ch.orellbuehler.kept.ui.accounts.shareToInput
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import java.time.LocalDate
import java.time.YearMonth

const val PENSION_CURRENCY = "CHF"
private const val REFERENCE_AGE = 65
private const val EARLIEST_PENSION_AGE = 58
private const val DEFAULT_INTEREST_BPS = 125

/** As many earlier ages as there are before the reference age. */
const val MAX_EARLY_ROWS = REFERENCE_AGE - EARLIEST_PENSION_AGE

private const val DEBOUNCE_MS = 300L

/** Monthly figures are shown to 10 francs. */
private const val STEP = 1_000L

/** Half up, like the web's `Math.round`. */
private fun roundTo(
    value: Long,
    step: Long,
): Long = Math.floorDiv(value + step / 2, step) * step

fun roundToTen(value: Long): Long = roundTo(value, STEP)

/** The lump sum paid once is shown to 100 francs. */
fun roundToHundred(value: Long): Long = roundTo(value, 10 * STEP)

enum class PensionSource(
    @param:StringRes val label: Int,
) {
    AHV(R.string.pension_source_ahv),
    PENSION_FUND(R.string.pension_source_pension_fund),
    LUMP_SUM(R.string.pension_source_lump_sum),
    PILLAR_3A(R.string.pension_source_pillar3a),
}

data class PensionPart(
    val source: PensionSource,
    val amount: Long,
)

/**
 * Where a month's money comes from, rounded so that the parts add up to the rounded total; those
 * that round to nothing are left out.
 */
fun partsOf(phase: PensionPhase): List<PensionPart> {
    val exact = listOf(phase.ahv, phase.pensionFund, phase.lumpSum, phase.pillar3a)
    val steps = exact.map { it / STEP }.toMutableList()
    val left = (roundToTen(phase.total) / STEP - steps.sum()).coerceIn(0, exact.size.toLong()).toInt()
    exact.indices
        .sortedByDescending { exact[it] % STEP }
        .take(left)
        .forEach { steps[it]++ }
    return PensionSource.entries
        .zip(steps)
        .filter { it.second > 0 }
        .map { PensionPart(it.first, it.second * STEP) }
}

data class PensionRange(
    val low: Long,
    val high: Long,
)

/** Null when the lower and the higher interest lead to the same rounded figure. */
fun rangeOf(phase: PensionPhase): PensionRange? = PensionRange(roundToTen(phase.low), roundToTen(phase.high)).takeIf { it.low != it.high }

/** Shares of the bar's width, 0..1: one per part, and where the spending is marked. */
data class PensionBar(
    val widths: List<Float>,
    val marker: Float?,
)

/** The scale is the larger of income and spending, so spending above the income leaves a part empty. */
fun barOf(
    parts: List<PensionPart>,
    spending: Long?,
): PensionBar {
    val scale = maxOf(parts.sumOf { it.amount }, spending ?: 0)
    if (scale <= 0) return PensionBar(emptyList(), null)
    return PensionBar(
        widths = parts.map { (it.amount.toDouble() / scale).toFloat() },
        marker = spending?.let { (it.toDouble() / scale).toFloat() },
    )
}

enum class GapKind { MORE, LESS, SAME }

/** How far the monthly spending is from the income of the phase that begins at [fromAge]. */
data class PensionGap(
    val fromAge: Int,
    val kind: GapKind,
    val amount: Long,
)

/** The monthly spending next to the income: [amount] is what it shows, with a gap for every phase. */
data class PensionSpent(
    val amount: Long,
    val own: Boolean,
    val gaps: List<PensionGap>,
)

private fun gapOf(
    phase: PensionPhase,
    spending: Long,
): PensionGap {
    val above = roundToTen(spending) - roundToTen(phase.total)
    val kind =
        when {
            above > 0 -> GapKind.MORE
            above < 0 -> GapKind.LESS
            else -> GapKind.SAME
        }
    return PensionGap(phase.fromAge, kind, Math.abs(above))
}

/** Null without a spending, and while something is missing: a gap would say nothing about the real one. */
fun spentOf(page: PensionPage): PensionSpent? {
    val spending = page.spending?.takeIf { page.missing.isEmpty() } ?: return null
    val phases = page.projection?.phases?.takeIf { it.isNotEmpty() } ?: return null
    return PensionSpent(
        amount = if (spending.own) spending.monthly else roundToTen(spending.monthly),
        own = spending.own,
        gaps = phases.map { gapOf(it, spending.monthly) },
    )
}

@StringRes
fun spendingRes(spent: PensionSpent): Int = if (spent.own) R.string.pension_spend_own else R.string.pension_spend_average

/** With [several] phases the sentence names its age as the first argument, before the gap. */
@StringRes
fun gapRes(
    kind: GapKind,
    several: Boolean,
): Int =
    when (kind) {
        GapKind.MORE -> if (several) R.string.pension_gap_from_missing else R.string.pension_gap_missing
        GapKind.LESS -> if (several) R.string.pension_gap_from_left_over else R.string.pension_gap_left_over
        GapKind.SAME -> if (several) R.string.pension_gap_from_same else R.string.pension_gap_same
    }

/** How many percent less pension a conversion rate 0.2 points lower would give, rounded. */
fun conversionLossPercent(conversionBps: Int): Int = (4_000 + conversionBps) / (2 * conversionBps)

/** Nothing entered yet: the page asks for the certificate and nothing else. */
fun isEmptyPension(page: PensionPage): Boolean =
    page.certificates.isEmpty() && page.profile.birthMonth == null && page.profile.ahvSource == null

/** 65 is reached: there is nothing left to plan. */
fun isReached(page: PensionPage): Boolean = page.profile.birthMonth != null && page.ages.isEmpty()

enum class PensionAnswer { REACHED, ESTIMATE, MISSING, NOTHING }

/** What the result card says. A total of nothing is no result. */
fun answerOf(page: PensionPage): PensionAnswer {
    val last = page.projection?.phases?.lastOrNull()
    return when {
        isReached(page) -> PensionAnswer.REACHED
        last != null && roundToTen(last.total) > 0 -> PensionAnswer.ESTIMATE
        page.missing.any { todoRes(it) != null } -> PensionAnswer.MISSING
        else -> PensionAnswer.NOTHING
    }
}

/** The button for something that is missing; null for a kind this app does not know. */
@StringRes
fun todoRes(missing: String): Int? =
    when (missing) {
        "certificate" -> R.string.pension_add_your_certificate
        "birthMonth" -> R.string.pension_add_birth_month
        "ahv" -> R.string.pension_add_ahv
        else -> null
    }

@StringRes
fun warningRes(code: String): Int? =
    when (code) {
        "buy_in_lump_sum" -> R.string.pension_warning_buy_in_lump_sum
        "home_withdrawal_first" -> R.string.pension_warning_home_withdrawal_first
        "lump_sum_consent" -> R.string.pension_warning_lump_sum_consent
        "ahv_until_65" -> R.string.pension_warning_ahv_until_65
        "ahv_women_born_1961_1969" -> R.string.pension_warning_ahv_women
        else -> null
    }

@StringRes
fun problemRes(code: String?): Int? =
    when (code) {
        "projected_too_low" -> R.string.pension_problem_projected_too_low
        "after_retirement" -> R.string.pension_problem_after_retirement
        "early_too_high" -> R.string.pension_problem_early_too_high
        else -> null
    }

fun currentCertificates(page: PensionPage): List<PensionCertificate> = page.certificates.filter { it.id in page.current }

fun earlierCertificates(page: PensionPage): List<PensionCertificate> = page.certificates.filterNot { it.id in page.current }

/** "What if" needs an estimate with a pension fund in it. */
fun showsWhatIf(page: PensionPage): Boolean = !isReached(page) && currentCertificates(page).isNotEmpty() && page.projection != null

/** Only a yearly pension can be exchanged for a lump sum. */
fun showsLumpSum(page: PensionPage): Boolean = currentCertificates(page).any { it.yearlyPension != null }

/** Numbers of a counted certificate do not fit together. */
fun hasProblem(page: PensionPage): Boolean = currentCertificates(page).any { it.problem != null }

/** A sentence that names accounts the estimate leaves out. */
data class PensionNotCounted(
    @param:StringRes val text: Int,
    val names: String,
)

fun notCounted(page: PensionPage): List<PensionNotCounted> {
    val names = page.uncounted.groupBy({ it.reason }, { it.name })

    fun sentence(
        @StringRes text: Int,
        accounts: List<String>?,
    ) = accounts?.let { PensionNotCounted(text, it.joinToString(", ")) }

    return listOfNotNull(
        sentence(
            R.string.pension_not_counted_no_certificate,
            names["no_certificate"].takeIf { currentCertificates(page).isNotEmpty() },
        ),
        sentence(R.string.pension_not_counted_empty, names["empty"]),
    )
}

/** Whether the server estimates the tax on payouts and reads certificates; one before 0.11.0 does neither. */
fun knowsTax(page: PensionPage): Boolean = page.cantons.isNotEmpty()

fun cantonOf(page: PensionPage): PensionCanton? = page.cantons.firstOrNull { it.code == page.profile.canton }

/** Something is paid out once, and the server can estimate its tax: with a canton it did. */
fun showsTax(page: PensionPage): Boolean {
    val projection = page.projection ?: return false
    if (!knowsTax(page) || isReached(page) || projection.lumpSum + projection.pillar3aCapital <= 0) return false
    return projection.lumpSumTax != null || page.profile.canton == null
}

/** The payouts of a year and their tax, to 10 francs; [left] is what the others add up to. */
data class PensionPayoutShown(
    val year: Int,
    val pensionFund: Long,
    val pillar3a: Long,
    val federalTax: Long,
    val cantonalTax: Long,
) {
    val tax: Long get() = federalTax + cantonalTax
    val left: Long get() = pensionFund + pillar3a - tax
}

data class PensionTaxShown(
    val payouts: List<PensionPayoutShown>,
    val savedApart: Long,
) {
    val tax: Long get() = payouts.sumOf { it.tax }
    val left: Long get() = payouts.sumOf { it.left }
}

private fun shown(payout: PensionPayout) =
    PensionPayoutShown(
        year = payout.year,
        pensionFund = roundToTen(payout.pensionFund),
        pillar3a = roundToTen(payout.pillar3a),
        federalTax = roundToTen(payout.federalTax),
        cantonalTax = roundToTen(payout.cantonalTax),
    )

fun taxOf(tax: PensionLumpSumTax): PensionTaxShown = PensionTaxShown(tax.payouts.map(::shown), roundToTen(tax.savedApart))

/** What is paid into pillar 3a a year, as the assumptions show it; null when nothing is. */
fun pillar3aAssumed(page: PensionPage): Long? =
    page.pillar3a.yearly
        .takeIf { it > 0 }
        ?.let(::roundToTen)

/**
 * Whether the pension could still start before 65, like `earlierAgeAhead` in src/lib/pension.ts:
 * it starts the month after the birthday, and a day after the 15th counts as the next month.
 */
fun earlierAgeAhead(
    birthMonth: String,
    today: String,
): Boolean {
    val start = YearMonth.parse(birthMonth).plusYears(REFERENCE_AGE - 1L).plusMonths(1)
    val date = LocalDate.parse(today)
    val now = YearMonth.from(date).plusMonths(if (date.dayOfMonth > 15) 1 else 0)
    return start > now
}

/** Why no age but 65 can be tried, when the certificates are the reason. */
@StringRes
fun earlyNoteRes(page: PensionPage): Int? {
    val current = currentCertificates(page)
    val birthMonth = page.profile.birthMonth
    return when {
        page.ages.size != 1 || current.all { it.early.isNotEmpty() } -> null
        birthMonth == null || !earlierAgeAhead(birthMonth, page.today) -> null
        current.size == 1 -> R.string.pension_early_note_one
        else -> R.string.pension_early_note_several
    }
}

/** What the user has changed under "What if"; the rest follows the page. */
data class PensionPicked(
    val age: Int? = null,
    val lumpBps: Int? = null,
    val buyIn: String? = null,
)

val DEFAULT_PICK = PensionPicked(age = REFERENCE_AGE, lumpBps = 0, buyIn = "")

/** What the controls show. */
data class PensionChoice(
    val age: Int,
    val lumpBps: Int,
    val buyIn: String,
)

fun choiceOf(
    picked: PensionPicked,
    page: PensionPage,
): PensionChoice {
    val scenario = page.scenario
    return PensionChoice(
        age = picked.age?.takeIf { it in page.ages } ?: scenario.age,
        lumpBps = picked.lumpBps ?: scenario.lumpBps,
        buyIn = picked.buyIn ?: if (scenario.buyIn > 0) Amounts.toInput(scenario.buyIn, PENSION_CURRENCY) else "",
    )
}

fun isChanged(choice: PensionChoice): Boolean =
    choice.age != DEFAULT_PICK.age || choice.lumpBps != DEFAULT_PICK.lumpBps || choice.buyIn.trim() != DEFAULT_PICK.buyIn

/** The typed buy-in, never above the certificate's maximum; [error] says why the text does not count. */
data class PensionBuyIn(
    val value: Long = 0,
    @param:StringRes val error: Int? = null,
    val capped: Boolean = false,
)

fun parseBuyIn(
    text: String,
    max: Long?,
): PensionBuyIn {
    if (max == null || text.isBlank()) return PensionBuyIn()
    val value = Amounts.parse(text, PENSION_CURRENCY)
    return when {
        value == null -> PensionBuyIn(error = R.string.pension_buy_in_invalid)
        value < 0 -> PensionBuyIn(error = R.string.pension_buy_in_negative)
        value > max -> PensionBuyIn(value = max, capped = true)
        else -> PensionBuyIn(value = value)
    }
}

/** The query of the page for a choice; what is the default is not sent. */
fun pensionQuery(
    picked: PensionPicked,
    maxBuyIn: Long?,
): Map<String, String> =
    buildMap {
        picked.age?.takeIf { it != REFERENCE_AGE }?.let { put("age", it.toString()) }
        picked.lumpBps?.takeIf { it > 0 }?.let { put("lump", shareToInput(it)) }
        val buyIn = picked.buyIn?.let { parseBuyIn(it, maxBuyIn).value } ?: 0
        if (buyIn > 0) put("buyIn", Amounts.toInput(buyIn, PENSION_CURRENCY))
    }

/** Quarters, and whatever else the server answered with. */
fun lumpOptions(current: Int): List<Int> = (listOf(0, 2_500, 5_000, 7_500, 10_000) + current).distinct().sorted()

/**
 * Which choice to load. A changed one waits a moment, so that typing does not send a request per key;
 * cancelling the load drops its answer.
 */
class PensionRequest {
    var query: Map<String, String> = emptyMap()
    private var loaded: Map<String, String> = emptyMap()

    suspend fun <T> load(fetch: suspend (Map<String, String>) -> T): T {
        val wanted = query
        if (wanted != loaded) delay(DEBOUNCE_MS)
        val answer = fetch(wanted)
        currentCoroutineContext().ensureActive()
        loaded = wanted
        return answer
    }
}

/** One line under "Retiring earlier", as typed. */
data class PensionEarlyRow(
    val age: String = "",
    val capital: String = "",
    val pension: String = "",
)

/** The accounts a certificate can belong to: the archived one only while it is the certificate's. */
fun accountChoices(
    accounts: List<PensionAccount>,
    ownAccountId: String?,
): List<PensionAccount> = accounts.filter { !it.archived || it.id == ownAccountId }

private fun amountText(value: Long?): String = value?.let { Amounts.toInput(it, PENSION_CURRENCY) }.orEmpty()

private fun rowOf(early: PensionEarly) = PensionEarlyRow(early.age.toString(), amountText(early.capital), amountText(early.yearlyPension))

/** The numbers of a certificate the document did not say, as the form calls them. */
fun notFound(reading: PensionReading): List<Int> =
    listOfNotNull(
        R.string.pension_missing_as_of.takeIf { reading.asOf == null },
        R.string.pension_missing_savings.takeIf { reading.savings == null },
        R.string.pension_missing_projected.takeIf { reading.projected == null },
        R.string.pension_missing_interest.takeIf { reading.interestBps == null },
        R.string.pension_missing_yearly_pension.takeIf { reading.yearlyPension == null },
        R.string.pension_missing_max_buy_in.takeIf { reading.maxBuyIn == null },
        R.string.pension_missing_early.takeIf { reading.early.isEmpty() },
    )

/** The certificate form as typed. [id] is empty for a new one. */
data class CertificateFormValues(
    val id: String = "",
    val accountId: String = "",
    /** Names the pension account to create for a new fund. */
    val accountName: String = "",
    val asOf: String = "",
    val savings: String = "",
    val projected: String = "",
    val interest: String = shareToInput(DEFAULT_INTEREST_BPS),
    val yearlyPension: String = "",
    val maxBuyIn: String = "",
    val homeWithdrawal: String = "",
    val early: List<PensionEarlyRow> = emptyList(),
) {
    /** No account is chosen: the certificate gets a new one, named [accountName]. */
    val newFund: Boolean get() = accountId.isEmpty()

    /** A refused account shows at the name while a new fund is being named, else at the choice. */
    fun accountError(errors: Map<String, String>): String? = errors["accountId"].takeUnless { newFund }

    fun fundNameError(errors: Map<String, String>): String? = errors["accountName"] ?: errors["accountId"].takeIf { newFund }

    /** An update replaces the whole certificate, so every field is sent; the rows repeat their three names. */
    fun fields(): List<Pair<String, String>> =
        listOf(
            "id" to id,
            "accountId" to accountId,
            "accountName" to if (newFund) accountName.trim() else "",
            "asOf" to asOf,
            "savings" to savings.trim(),
            "projected" to projected.trim(),
            "interest" to interest.trim(),
            "yearlyPension" to yearlyPension.trim(),
            "maxBuyIn" to maxBuyIn.trim(),
            "homeWithdrawal" to homeWithdrawal.trim(),
        ) +
            early.flatMap {
                listOf("earlyAge" to it.age.trim(), "earlyCapital" to it.capital.trim(), "earlyPension" to it.pension.trim())
            }

    /** With the numbers of [reading]; what it did not find stays, but not the ages of a document read [before] it. */
    fun filledIn(
        reading: PensionReading,
        before: PensionReading? = null,
    ): CertificateFormValues =
        copy(
            asOf = reading.asOf ?: asOf,
            savings = reading.savings?.let(::amountText) ?: savings,
            projected = reading.projected?.let(::amountText) ?: projected,
            interest = reading.interestBps?.let(::shareToInput) ?: interest,
            yearlyPension = reading.yearlyPension?.let(::amountText) ?: yearlyPension,
            maxBuyIn = reading.maxBuyIn?.let(::amountText) ?: maxBuyIn,
            homeWithdrawal = reading.homeWithdrawal?.let(::amountText) ?: homeWithdrawal,
            early = reading.early.map(::rowOf).ifEmpty { early.takeIf { it != before?.early?.map(::rowOf) }.orEmpty() },
        )

    companion object {
        /** A new certificate goes to the account of the first current one; [newAccountName] is used without an account. */
        fun of(
            certificate: PensionCertificate?,
            page: PensionPage,
            newAccountName: String,
        ): CertificateFormValues {
            val choices = accountChoices(page.accounts, certificate?.accountId)
            val accountId =
                certificate?.accountId
                    ?: currentCertificates(page).firstOrNull()?.accountId
                    ?: choices.firstOrNull()?.id.orEmpty()
            val blank = CertificateFormValues(accountId = accountId, accountName = if (choices.isEmpty()) newAccountName else "")
            if (certificate == null) return blank
            return blank.copy(
                id = certificate.id,
                asOf = certificate.asOf,
                savings = amountText(certificate.savings),
                projected = amountText(certificate.projected),
                interest = shareToInput(certificate.interestBps),
                yearlyPension = amountText(certificate.yearlyPension),
                maxBuyIn = amountText(certificate.maxBuyIn),
                homeWithdrawal = amountText(certificate.homeWithdrawal),
                early = certificate.early.map(::rowOf),
            )
        }
    }
}

/** The fields under "More": it opens when one of them holds a value or is refused. */
val MORE_FIELDS = listOf("homeWithdrawal", "earlyAge", "earlyCapital", "earlyPension")

/** The "You" form as typed; the birth month is picked as a month ("05") and a typed year. */
data class ProfileFormValues(
    val month: String = "",
    val year: String = "",
    val ahvSource: String = "",
    val ahvMonthly: String = "",
    val ahvIncome: String = "",
    val ahvMissingYears: String = "",
    val monthlySpending: String = "",
    val canton: String = "",
    /** Null until answered. */
    val married: Boolean? = null,
) {
    /** Half a birth month is sent as it is, so that the server asks for the rest. */
    private val birthMonth: String get() = if (year.isBlank() && month.isBlank()) "" else "${year.trim()}-$month"

    /**
     * It replaces the whole profile; the server drops what belongs to another way of filling in the AHV.
     * Where the form does not ask for the canton ([withTax] is false), it is not sent either.
     */
    fun fields(withTax: Boolean): List<Pair<String, String>> =
        listOf(
            "birthMonth" to birthMonth,
            "ahvSource" to ahvSource,
            "ahvMonthly" to ahvMonthly.trim(),
            "ahvIncome" to ahvIncome.trim(),
            "ahvMissingYears" to ahvMissingYears.trim(),
            "monthlySpending" to monthlySpending.trim(),
        ) + if (withTax) listOf("canton" to canton, "married" to marriedText) else emptyList()

    /** An unanswered question stays unanswered. */
    private val marriedText: String
        get() =
            when (married) {
                true -> "yes"
                false -> "no"
                null -> ""
            }

    companion object {
        fun of(profile: PensionProfile): ProfileFormValues =
            ProfileFormValues(
                month = profile.birthMonth?.substringAfter('-', "").orEmpty(),
                year = profile.birthMonth?.substringBefore('-').orEmpty(),
                ahvSource = profile.ahvSource.orEmpty(),
                ahvMonthly = amountText(profile.ahvMonthly),
                ahvIncome = amountText(profile.ahvIncome),
                ahvMissingYears = profile.ahvMissingYears.toString(),
                monthlySpending = amountText(profile.monthlySpending),
                canton = profile.canton.orEmpty(),
                married = profile.married,
            )
    }
}

/** The own average as the placeholder of the spending field; nothing while amounts are hidden. */
fun spendingPlaceholder(
    page: PensionPage,
    hideAmounts: Boolean,
): String? = page.spending?.takeIf { !it.own && !hideAmounts }?.let { amountText(roundToTen(it.monthly)) }

/** The error of the form's own line: one that belongs to no field, else the first, as Save is far below the fields. */
fun formError(errors: Map<String, String>): String? = errors["form"] ?: errors.values.firstOrNull()
