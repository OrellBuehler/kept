package ch.orellbuehler.kept.ui.pension

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.PensionCertificate
import ch.orellbuehler.kept.model.PensionPage
import ch.orellbuehler.kept.ui.accounts.formatShare
import ch.orellbuehler.kept.ui.common.LocalFormats
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard

/** The newest certificate of each account in full, the older ones as a list behind a button. */
@Composable
internal fun CertificatesCard(
    page: PensionPage,
    onAdd: () -> Unit,
    onEdit: (PensionCertificate) -> Unit,
    onDelete: (PensionCertificate) -> Unit,
    onAccount: (String) -> Unit,
) {
    val current = currentCertificates(page)
    val earlier = earlierCertificates(page)
    SectionCard(
        title = stringResource(if (current.size > 1) R.string.pension_certificate_several else R.string.pension_certificate_one),
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            current.forEach { certificate ->
                CurrentCertificate(certificate, onEdit, onDelete, onAccount)
                RowDivider()
            }
            if (current.size > 1) PensionHint(stringResource(R.string.pension_all_count))
            OutlinedButton(onClick = onAdd) {
                Icon(Icons.Outlined.Add, contentDescription = null, modifier = Modifier.padding(end = 8.dp))
                Text(stringResource(R.string.pension_certificate_new))
            }
            if (earlier.isNotEmpty()) {
                var opened by rememberSaveable { mutableStateOf<Boolean?>(null) }
                // Open by itself when there is nothing else to see, or something to correct.
                val open = opened ?: (current.isEmpty() || earlier.any { it.problem != null })
                val count = if (current.isEmpty()) R.plurals.pension_certificates else R.plurals.pension_earlier_certificates
                ExpandButton(pluralStringResource(count, earlier.size, earlier.size), open) { opened = !open }
                if (open) {
                    earlier.forEach { certificate ->
                        RowDivider()
                        EarlierCertificate(certificate, onEdit, onDelete)
                    }
                }
            }
        }
    }
}

@Composable
internal fun ExpandButton(
    text: String,
    open: Boolean,
    onClick: () -> Unit,
) {
    TextButton(onClick = onClick, contentPadding = PaddingValues(0.dp)) {
        Text(text, Modifier.padding(end = 4.dp))
        Icon(
            if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
            contentDescription = stringResource(if (open) R.string.pension_hide else R.string.pension_show),
        )
    }
}

@Composable
private fun CurrentCertificate(
    certificate: PensionCertificate,
    onEdit: (PensionCertificate) -> Unit,
    onDelete: (PensionCertificate) -> Unit,
    onAccount: (String) -> Unit,
) {
    val formats = LocalFormats.current

    fun francs(value: Long) = formats.money(value, PENSION_CURRENCY)

    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        TextButton(onClick = { onAccount(certificate.accountId) }, contentPadding = PaddingValues(0.dp)) {
            Text(certificate.accountName, style = MaterialTheme.typography.titleSmall)
        }
        PensionHint(stringResource(R.string.pension_as_of, formats.date(certificate.asOf)))
        Problem(certificate)
        Detail(stringResource(R.string.pension_savings_today), francs(certificate.savings))
        Detail(stringResource(R.string.pension_projected), francs(certificate.projected))
        Detail(stringResource(R.string.pension_interest), formatShare(certificate.interestBps))
        Detail(
            stringResource(R.string.pension_yearly_pension),
            certificate.yearlyPension?.let(::francs) ?: stringResource(R.string.pension_capital_only),
        )
        certificate.maxBuyIn?.let { Detail(stringResource(R.string.pension_max_buy_in), francs(it)) }
        certificate.homeWithdrawal?.let { Detail(stringResource(R.string.pension_home_withdrawal), francs(it)) }
        certificate.early.forEach { early ->
            Detail(
                stringResource(R.string.pension_retiring_at, early.age),
                francs(early.capital),
                second = early.yearlyPension?.let { stringResource(R.string.pension_a_year, francs(it)) },
            )
        }
        Actions(certificate, onEdit, onDelete)
    }
}

@Composable
private fun EarlierCertificate(
    certificate: PensionCertificate,
    onEdit: (PensionCertificate) -> Unit,
    onDelete: (PensionCertificate) -> Unit,
) {
    val formats = LocalFormats.current
    Column {
        Text(certificate.accountName, style = MaterialTheme.typography.bodyMedium)
        PensionHint(
            stringResource(
                R.string.pension_as_of_savings,
                formats.date(certificate.asOf),
                formats.money(certificate.savings, PENSION_CURRENCY),
            ),
        )
        Problem(certificate)
        Actions(certificate, onEdit, onDelete)
    }
}

@Composable
private fun Problem(certificate: PensionCertificate) {
    problemRes(certificate.problem)?.let {
        Text(stringResource(it), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Actions(
    certificate: PensionCertificate,
    onEdit: (PensionCertificate) -> Unit,
    onDelete: (PensionCertificate) -> Unit,
) {
    val date = LocalFormats.current.date(certificate.asOf)
    val edit = stringResource(R.string.pension_edit_certificate_description, certificate.accountName, date)
    val delete = stringResource(R.string.pension_delete_certificate_description, certificate.accountName, date)
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedButton(onClick = { onEdit(certificate) }, modifier = Modifier.semantics { contentDescription = edit }) {
            Text(stringResource(R.string.edit))
        }
        TextButton(
            onClick = { onDelete(certificate) },
            modifier = Modifier.semantics { contentDescription = delete },
            colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.error),
        ) { Text(stringResource(R.string.delete)) }
    }
}

/** A label and its value; the value goes below the label when both do not fit side by side. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Detail(
    label: String,
    value: String,
    second: String? = null,
) {
    FlowRow(
        Modifier.fillMaxWidth().semantics(mergeDescendants = true) {},
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(
            label,
            Modifier.padding(end = 12.dp),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Column(horizontalAlignment = Alignment.End) {
            Text(value, style = MaterialTheme.typography.bodyMedium)
            if (second != null) PensionHint(second)
        }
    }
}

/** The tax on what is paid out once; without a canton only the way to add it. */
@Composable
internal fun TaxCard(
    page: PensionPage,
    onEditProfile: () -> Unit,
) {
    val formats = LocalFormats.current

    fun francs(value: Long) = formats.money(value, PENSION_CURRENCY, whole = true)

    SectionCard(title = stringResource(R.string.pension_tax)) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            val tax = page.projection?.lumpSumTax
            if (tax == null) {
                Text(stringResource(R.string.pension_tax_canton_missing), style = MaterialTheme.typography.bodyMedium)
                OutlinedButton(onClick = onEditProfile) { Text(stringResource(R.string.pension_add_canton)) }
                return@Column
            }
            val shown = taxOf(tax)
            Text(
                stringResource(R.string.pension_tax_once, francs(shown.tax), francs(shown.left)),
                Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            )
            shown.payouts.forEach { payout ->
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    if (shown.payouts.size > 1) {
                        Text(
                            payout.year.toString(),
                            style = MaterialTheme.typography.titleSmall,
                            modifier = Modifier.semantics { heading() },
                        )
                    }
                    if (payout.pensionFund > 0) Detail(stringResource(R.string.pension_source_pension_fund), francs(payout.pensionFund))
                    if (payout.pillar3a > 0) Detail(stringResource(R.string.pension_source_pillar3a), francs(payout.pillar3a))
                    Detail(stringResource(R.string.pension_tax_federal), francs(payout.federalTax))
                    Detail(stringResource(R.string.pension_tax_cantonal), francs(payout.cantonalTax))
                    RowDivider()
                    Detail(stringResource(R.string.pension_tax_left), francs(payout.left))
                }
            }
            if (shown.savedApart > 0) {
                Text(
                    stringResource(R.string.pension_tax_apart, francs(shown.savedApart)),
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
            PensionHint(
                listOfNotNull(
                    stringResource(
                        if (tax.married) R.string.pension_tax_rates_married else R.string.pension_tax_rates_single,
                        tax.ratesOf,
                        tax.canton.town,
                    ),
                    if (tax.married) stringResource(R.string.pension_tax_partner) else null,
                ).joinToString(" "),
            )
        }
    }
}

@Composable
internal fun YouCard(
    page: PensionPage,
    onEdit: () -> Unit,
) {
    val formats = LocalFormats.current
    val profile = page.profile
    val notFilledIn = stringResource(R.string.pension_not_filled_in)
    val editDescription = stringResource(R.string.pension_edit_you_description)
    SectionCard(title = stringResource(R.string.pension_you)) {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Detail(stringResource(R.string.pension_birth_month), profile.birthMonth?.let(formats::month) ?: notFilledIn)
            if (knowsTax(page)) {
                val canton = cantonOf(page)
                Detail(
                    stringResource(R.string.pension_canton),
                    canton?.name ?: notFilledIn,
                    second = if (canton != null && profile.married == true) stringResource(R.string.pension_married) else null,
                )
            }
            val ahv = page.ahv
            val ahvLabel = stringResource(R.string.pension_ahv_at_65)
            when {
                profile.ahvSource == "none" -> Detail(ahvLabel, stringResource(R.string.pension_ahv_source_none))
                ahv != null ->
                    Detail(
                        ahvLabel,
                        stringResource(R.string.pension_a_month, formats.money(ahv.monthly, PENSION_CURRENCY)),
                        second =
                            stringResource(
                                if (profile.ahvSource == "estimate") {
                                    R.string.pension_ahv_estimated
                                } else {
                                    R.string.pension_ahv_official
                                },
                            ),
                    )
                else -> Detail(ahvLabel, notFilledIn)
            }
            val spending = page.spending
            val spendingLabel = stringResource(R.string.pension_monthly_spending)
            if (spending != null) {
                Detail(
                    spendingLabel,
                    if (spending.own) {
                        formats.money(spending.monthly, PENSION_CURRENCY)
                    } else {
                        formats.money(roundToTen(spending.monthly), PENSION_CURRENCY, whole = true)
                    },
                    second = stringResource(if (spending.own) R.string.pension_spending_own else R.string.pension_spending_average),
                )
            } else {
                Detail(spendingLabel, notFilledIn)
            }
            OutlinedButton(onClick = onEdit, modifier = Modifier.semantics { contentDescription = editDescription }) {
                Text(stringResource(R.string.edit))
            }
        }
    }
}

@Composable
internal fun Assumptions(page: PensionPage) {
    val formats = LocalFormats.current
    val dates = currentCertificates(page).map { formats.date(it.asOf) }.distinct()
    val lines =
        buildList {
            if (dates.isNotEmpty()) {
                val joined =
                    if (dates.size == 1) {
                        dates.first()
                    } else {
                        stringResource(R.string.pension_and, dates.dropLast(1).joinToString(", "), dates.last())
                    }
                add(
                    stringResource(
                        if (currentCertificates(page).size == 1) {
                            R.string.pension_assume_certificate
                        } else {
                            R.string.pension_assume_certificates
                        },
                        joined,
                    ),
                )
            }
            notCounted(page).forEach { add(stringResource(it.text, it.names)) }
            page.projection?.conversionBps?.takeIf { it > 0 }?.let {
                add(stringResource(R.string.pension_assume_conversion, formatShare(it), conversionLossPercent(it)))
            }
            pillar3aAssumed(page)?.let {
                add(stringResource(R.string.pension_assume_pillar3a, formats.money(it, PENSION_CURRENCY, whole = true)))
            }
            add(stringResource(R.string.pension_assume_tax))
            add(stringResource(R.string.pension_assume_spread))
            if ((page.ahv?.monthly ?: 0) > 0) add(stringResource(R.string.pension_assume_thirteenth))
        }
    Column(Modifier.padding(horizontal = 4.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(
            stringResource(R.string.pension_assumes),
            style = MaterialTheme.typography.titleSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.semantics { heading() },
        )
        lines.forEach { PensionHint(it) }
    }
}
