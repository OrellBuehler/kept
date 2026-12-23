package ch.orellbuehler.kept.ui.common

import ch.orellbuehler.kept.Amounts
import java.math.BigDecimal
import java.math.RoundingMode
import java.text.NumberFormat
import java.time.LocalDate
import java.time.YearMonth
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException
import java.time.format.FormatStyle
import java.util.Currency
import java.util.Locale

/**
 * Amounts, dates and numbers in the format the user chose in Kept's preferences (a BCP 47 tag such as "de-CH").
 * With [hideAmounts] ("blur amounts") every amount comes out as dots, so no screen can show one by mistake.
 */
class Formats(
    localeTag: String,
    val hideAmounts: Boolean = false,
) {
    val locale: Locale = Locale.forLanguageTag(localeTag)

    private val mediumDate = DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale)
    private val shortDate = DateTimeFormatter.ofLocalizedDate(FormatStyle.SHORT).withLocale(locale)
    private val monthYear = DateTimeFormatter.ofPattern("LLLL yyyy", locale)

    /**
     * "CHF 1’234.50" for 123450 minor units, "CHF •••" when amounts are hidden.
     * [whole] leaves out the decimals, for rounded figures.
     */
    fun money(
        minor: Long,
        currency: String,
        whole: Boolean = false,
    ): String {
        if (hideAmounts) return "${currency.uppercase()} •••"
        val exponent = Amounts.exponent(currency)
        val value = BigDecimal.valueOf(minor, exponent)
        val digits = if (whole) 0 else exponent
        val format = NumberFormat.getCurrencyInstance(locale)
        try {
            format.currency = Currency.getInstance(currency.uppercase())
        } catch (e: IllegalArgumentException) {
            return "${currency.uppercase()} ${plain(value, digits)}"
        }
        format.minimumFractionDigits = digits
        format.maximumFractionDigits = digits
        format.roundingMode = RoundingMode.HALF_UP
        return format.format(value)
    }

    /** Like [money] with an explicit plus for positive amounts, for changes and transactions. */
    fun signedMoney(
        minor: Long,
        currency: String,
    ): String = (if (minor > 0 && !hideAmounts) "+" else "") + money(minor, currency)

    private fun plain(
        value: BigDecimal,
        decimals: Int,
    ): String {
        val format = NumberFormat.getNumberInstance(locale)
        format.minimumFractionDigits = decimals
        format.maximumFractionDigits = decimals
        return format.format(value)
    }

    /** A plain number with up to [maxDecimals] decimals (quantities, prices, percentages). */
    fun number(
        value: Double,
        maxDecimals: Int = 2,
        minDecimals: Int = 0,
    ): String {
        val format = NumberFormat.getNumberInstance(locale)
        format.minimumFractionDigits = minDecimals
        format.maximumFractionDigits = maxDecimals
        return format.format(value)
    }

    fun percent(
        fraction: Double,
        decimals: Int = 1,
    ): String {
        val format = NumberFormat.getPercentInstance(locale)
        format.minimumFractionDigits = decimals
        format.maximumFractionDigits = decimals
        return format.format(fraction)
    }

    /** Hundredths of a percent as a signed percentage with two decimals: 425 is "+4.25%". */
    fun signedPercent(basisPoints: Int): String {
        val format = NumberFormat.getPercentInstance(locale)
        format.minimumFractionDigits = 2
        format.maximumFractionDigits = 2
        return (if (basisPoints > 0) "+" else "") + format.format(BigDecimal.valueOf(basisPoints.toLong(), 4))
    }

    /** "12 Mar 2026" for "2026-03-12"; the input unchanged when it is not a date. */
    fun date(iso: String?): String = parseDate(iso)?.format(mediumDate) ?: iso.orEmpty()

    /** "12.03.26": for tight rows. */
    fun shortDate(iso: String?): String = parseDate(iso)?.format(shortDate) ?: iso.orEmpty()

    /** "March 2026" for "2026-03". */
    fun month(isoMonth: String?): String =
        try {
            YearMonth.parse(isoMonth.orEmpty()).format(monthYear)
        } catch (e: DateTimeParseException) {
            isoMonth.orEmpty()
        }

    /** The date part of an ISO 8601 instant ("2026-03-12T08:15:00.000Z") in the device's zone. */
    fun instant(iso: String?): String =
        try {
            java.time.Instant
                .parse(iso.orEmpty())
                .atZone(java.time.ZoneId.systemDefault())
                .toLocalDate()
                .format(mediumDate)
        } catch (e: DateTimeParseException) {
            iso.orEmpty()
        }

    companion object {
        fun parseDate(iso: String?): LocalDate? =
            try {
                iso?.let { LocalDate.parse(it.take(10)) }
            } catch (e: DateTimeParseException) {
                null
            }
    }
}
