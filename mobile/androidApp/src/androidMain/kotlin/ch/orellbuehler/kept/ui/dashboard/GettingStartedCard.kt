package ch.orellbuehler.kept.ui.dashboard

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.RadioButtonUnchecked
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.model.Dashboard
import ch.orellbuehler.kept.ui.components.RowDivider
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.nav.Navigator
import ch.orellbuehler.kept.ui.nav.Routes

/** The first steps of an empty account, as on the web. */
@Composable
internal fun GettingStartedCard(
    dashboard: Dashboard,
    nav: Navigator,
) {
    val steps = startSteps(dashboard)
    val next = steps.firstOrNull { !it.done }?.step
    val single = dashboard.accounts.singleOrNull()
    SectionCard(
        title = stringResource(R.string.dashboard_start_title),
        subtitle = stringResource(R.string.dashboard_start_text),
        contentPadding = false,
    ) {
        steps.forEachIndexed { index, start ->
            if (index > 0) RowDivider()
            when (start.step) {
                Step.ACCOUNT ->
                    StepRow(
                        R.string.dashboard_start_account,
                        R.string.dashboard_start_account_text,
                        R.string.dashboard_start_account_action,
                        start.done,
                        start.step == next,
                        onAction = { nav.open(Routes.ACCOUNTS) },
                    )
                Step.DATA ->
                    StepRow(
                        R.string.dashboard_start_data,
                        R.string.dashboard_start_data_text,
                        R.string.dashboard_action_import,
                        start.done,
                        start.step == next,
                        onAction = { nav.open(Routes.IMPORT) },
                        onExtra =
                            if (dashboard.accounts.isEmpty()) {
                                null
                            } else {
                                { nav.open(single?.let { Routes.account(it.id) } ?: Routes.ACCOUNTS) }
                            },
                    )
                Step.BILL ->
                    StepRow(
                        R.string.dashboard_start_bill,
                        R.string.dashboard_start_bill_text,
                        R.string.dashboard_start_bill_action,
                        start.done,
                        start.step == next,
                        onAction = { nav.open(Routes.BILL_NEW) },
                    )
            }
        }
    }
}

@Composable
private fun StepRow(
    title: Int,
    text: Int,
    action: Int,
    done: Boolean,
    next: Boolean,
    onAction: () -> Unit,
    onExtra: (() -> Unit)? = null,
) {
    Row(Modifier.fillMaxWidth().padding(16.dp)) {
        Icon(
            if (done) Icons.Outlined.CheckCircle else Icons.Outlined.RadioButtonUnchecked,
            contentDescription = if (done) stringResource(R.string.dashboard_start_done) else null,
            tint = if (done || next) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Column(Modifier.weight(1f).padding(start = 12.dp)) {
            Text(
                stringResource(title),
                style = MaterialTheme.typography.titleSmall,
                textDecoration = if (done) TextDecoration.LineThrough else null,
            )
            if (!done) {
                Text(
                    stringResource(text),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Row(Modifier.padding(top = 8.dp)) {
                    if (next) {
                        Button(onClick = onAction) { Text(stringResource(action)) }
                    } else {
                        OutlinedButton(onClick = onAction) { Text(stringResource(action)) }
                    }
                    if (onExtra != null) {
                        TextButton(onClick = onExtra) { Text(stringResource(R.string.dashboard_start_data_extra)) }
                    }
                }
            }
        }
    }
}
