package ch.orellbuehler.kept.ui.imports

import ch.orellbuehler.kept.model.ImportAccount
import ch.orellbuehler.kept.model.ImportCounts
import ch.orellbuehler.kept.model.ImportManualMatch
import ch.orellbuehler.kept.model.ImportPage
import ch.orellbuehler.kept.model.ImportPendingPage
import ch.orellbuehler.kept.model.ImportPendingRow
import ch.orellbuehler.kept.model.ImportTx
import ch.orellbuehler.kept.ui.common.Formats
import ch.orellbuehler.kept.ui.components.Choice
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

/**
 * The server accepts statements up to 20 MB (`MAX_UPLOAD_BYTES`), but the file travels base64 encoded in a JSON body that
 * the server's body limit (25 MB) caps, so the largest file the app can send is a little under 19 MB.
 */
const val MAX_IMPORT_BYTES = 18L * 1024 * 1024

/** What the server's own limit is, for the message that explains why a larger file is refused. */
const val SERVER_IMPORT_LIMIT_MB = 20

const val MAPPING_REQUIRED = "mapping_required"

/** The kinds of status a row of the preview has. */
enum class ImportRowStatus {
    NEW,
    REPLACES_MIRROR,
    DUPLICATE,
    DUPLICATE_IN_FILE,
    REPLACES_MANUAL,
    UNKNOWN,
    ;

    companion object {
        fun fromApi(value: String): ImportRowStatus =
            when (value) {
                "replaces_mirror" -> REPLACES_MIRROR
                "duplicate" -> DUPLICATE
                "duplicate_in_file" -> DUPLICATE_IN_FILE
                "replaces_manual" -> REPLACES_MANUAL
                "new" -> NEW
                else -> UNKNOWN
            }
    }
}

/** "Example Checking (CHF) · Example Bank" */
fun accountLabel(account: ImportAccount): String =
    buildString {
        append(account.name)
        if (account.currency.isNotEmpty()) append(" (${account.currency})")
        if (!account.institutionName.isNullOrBlank()) append(" · ${account.institutionName}")
    }

fun accountChoices(accounts: List<ImportAccount>): List<Choice> = accounts.map { Choice(it.id, accountLabel(it)) }

/** The account to start with: the one the page preselects, or the only one there is. */
fun initialAccountId(
    accounts: List<ImportAccount>,
    selected: String?,
): String = accounts.firstOrNull { it.id == selected }?.id ?: accounts.singleOrNull()?.id.orEmpty()

/** The name of a file format as the web shows it. */
fun formatName(format: String): String =
    when (format) {
        "camt053" -> "camt.053"
        "camt054" -> "camt.054"
        "mt940" -> "MT940"
        "csv" -> "CSV"
        "xlsx" -> "Excel"
        else -> format.uppercase(Locale.ROOT)
    }

/** True for the formats that need a column mapping (CSV and Excel). */
fun isTabular(format: String): Boolean = format == "csv" || format == "xlsx"

/** "812 B", "3.4 KB", "1.5 MB": the size of a file, the same in every locale. */
fun formatBytes(bytes: Long): String =
    when {
        bytes < 1024 -> "$bytes B"
        bytes < 1024 * 1024 -> String.format(Locale.ROOT, "%.1f KB", bytes / 1024.0)
        else -> String.format(Locale.ROOT, "%.1f MB", bytes / (1024.0 * 1024.0))
    }

/** "12 Mar 2026 – 19 Mar 2026", a single date when both ends are the same, null when the file declares no period. */
fun formatPeriod(
    from: String?,
    to: String?,
    formats: Formats,
): String? =
    when {
        !from.isNullOrEmpty() && !to.isNullOrEmpty() ->
            if (from ==
                to
            ) {
                formats.date(from)
            } else {
                "${formats.date(from)} – ${formats.date(to)}"
            }
        !from.isNullOrEmpty() -> formats.date(from)
        !to.isNullOrEmpty() -> formats.date(to)
        else -> null
    }

/** An instant in epoch milliseconds as date and time of the user's locale and the device's zone. */
fun formatDateTime(
    millis: Long,
    locale: Locale,
    zone: ZoneId = ZoneId.systemDefault(),
): String =
    DateTimeFormatter
        .ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)
        .withLocale(locale)
        .format(Instant.ofEpochMilli(millis).atZone(zone))

/** What names a row: the counterparty, else the description. */
fun rowTitle(tx: ImportTx): String = tx.counterpartyName?.takeIf { it.isNotBlank() } ?: tx.description?.takeIf { it.isNotBlank() } ?: "—"

/** The description under the title, only when there is a counterparty to tell it apart from. */
fun rowSubtitle(tx: ImportTx): String? = tx.description?.takeIf { it.isNotBlank() && !tx.counterpartyName.isNullOrBlank() }

/** One tab of the filter above the rows: the value the page takes in `filter` and the count it shows. */
data class ImportFilter(
    val value: String,
    val count: Int,
)

/** Rows that will be imported without replacing a mirror. */
fun brandNew(counts: ImportCounts): Int = counts.new - counts.replacesMirror

fun importFilters(counts: ImportCounts): List<ImportFilter> =
    buildList {
        add(ImportFilter("all", counts.total))
        add(ImportFilter("new", brandNew(counts)))
        if (counts.replacesMirror > 0) add(ImportFilter("replaces_mirror", counts.replacesMirror))
        add(ImportFilter("duplicate", counts.duplicate))
    }

/** The query the preview page reads: the filter and the page number, left out when they are the defaults. */
fun pendingQuery(
    filter: String,
    page: Int,
): Map<String, String> =
    buildMap {
        if (filter != "all") put("filter", filter)
        if (page > 1) put("page", page.toString())
    }

/** The problems of the file apart from the missing mapping, which has its own button. */
fun otherErrors(errors: List<String>): List<String> = errors.filter { it != MAPPING_REQUIRED }

/** What the main button of the preview does. */
sealed interface PreviewStep {
    /** Imports [count] payments. */
    data class Import(
        val count: Int,
    ) : PreviewStep

    /** Everything in the file is already in the account: leave. */
    data object Done : PreviewStep

    /** The file cannot be imported: leave and pick another one. */
    data object AnotherFile : PreviewStep

    /** A spreadsheet whose columns are not set up yet. */
    data object SetUpColumns : PreviewStep

    /** A spreadsheet whose rows cannot be read: its column setup may be out of date. */
    data object CheckColumns : PreviewStep
}

/** A file that cannot be opened at all is not something the column setup can mend. */
private val UNREADABLE = Regex("^(Unterminated quoted|XLSX |File is (empty|a legacy|not an XLSX))")

fun previewStep(page: ImportPendingPage): PreviewStep =
    when {
        page.needsMapping -> PreviewStep.SetUpColumns
        page.canConfirm && page.counts.new == 0 -> PreviewStep.Done
        page.canConfirm -> PreviewStep.Import(page.counts.new)
        isTabular(page.format) && page.counts.total == 0 && page.errors.none { UNREADABLE.containsMatchIn(it) } ->
            PreviewStep.CheckColumns
        else -> PreviewStep.AnotherFile
    }

private const val SAMPLE_SIZE = 5

/** The rows the preview shows before "show all": the first few that the import adds or replaces. */
fun sampleRows(rows: List<ImportPendingRow>): List<ImportPendingRow> =
    rows
        .filter {
            val status = ImportRowStatus.fromApi(it.status)
            status == ImportRowStatus.NEW || status == ImportRowStatus.REPLACES_MIRROR || status == ImportRowStatus.REPLACES_MANUAL
        }.take(SAMPLE_SIZE)

/** The `separate` values of `confirm`: the hand-added payments the user says are not the same one. */
fun separateIds(
    matches: List<ImportManualMatch>,
    separated: Set<String>,
): List<String> = matches.map { it.manual.id }.filter { it in separated }

/** The account to send with a file: the user's choice, else the page's preselection or the only one. "" lets the server find it. */
fun uploadAccountId(
    page: ImportPage,
    chosen: String,
): String = chosen.ifEmpty { initialAccountId(page.accounts, page.selectedAccountId) }

/** The status of a file of the watch folder. */
enum class InboxStatus {
    IMPORTED,
    REVIEW,
    FAILED,
    DUPLICATE,
    ;

    companion object {
        fun fromApi(value: String): InboxStatus =
            when (value) {
                "imported" -> IMPORTED
                "review" -> REVIEW
                "failed" -> FAILED
                else -> DUPLICATE
            }
    }
}
