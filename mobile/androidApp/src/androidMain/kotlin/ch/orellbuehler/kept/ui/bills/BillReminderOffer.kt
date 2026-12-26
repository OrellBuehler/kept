package ch.orellbuehler.kept.ui.bills

import android.Manifest
import android.content.Context
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.reminders.ReminderScheduler
import ch.orellbuehler.kept.ui.common.LocalSdk
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.theme.kept

private enum class OfferStep { HIDDEN, OFFERED, ON, DENIED }

/** Offers reminders with an open bill, until they are switched on or turned down. */
@Composable
fun BillReminderOffer() {
    val sdk = LocalSdk.current
    val context = LocalContext.current
    var step by rememberSaveable { mutableStateOf(if (sdk.reminders.offerDue) OfferStep.OFFERED else OfferStep.HIDDEN) }

    fun accept(allowed: Boolean) {
        switchRemindersOn(sdk, context)
        step = if (allowed) OfferStep.ON else OfferStep.DENIED
    }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission(), ::accept)

    when (step) {
        OfferStep.HIDDEN -> Unit
        OfferStep.OFFERED ->
            SectionCard(title = stringResource(R.string.bills_reminders_title)) {
                HintText(stringResource(R.string.bills_reminders_text))
                Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(
                        onClick = {
                            val allowed = ReminderScheduler.canNotify(context)
                            if (!allowed && Build.VERSION.SDK_INT >= 33) {
                                permission.launch(Manifest.permission.POST_NOTIFICATIONS)
                            } else {
                                accept(allowed)
                            }
                        },
                    ) { Text(stringResource(R.string.bills_reminders_accept)) }
                    TextButton(
                        onClick = {
                            sdk.reminders.answerOffer()
                            step = OfferStep.HIDDEN
                        },
                    ) { Text(stringResource(R.string.bills_reminders_decline)) }
                }
            }
        OfferStep.ON -> SectionCard { HintText(stringResource(R.string.bills_reminders_on)) }
        OfferStep.DENIED ->
            SectionCard {
                Text(
                    stringResource(R.string.reminders_denied),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.kept.warning,
                )
                TextButton(
                    onClick = {
                        context.startActivity(
                            Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                                .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
                                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                        )
                    },
                ) { Text(stringResource(R.string.reminders_open_settings)) }
            }
    }
}

private fun switchRemindersOn(
    sdk: KeptSdk,
    context: Context,
) {
    sdk.reminders.settings = sdk.reminders.settings.copy(enabled = true)
    ReminderScheduler.apply(context, true)
    ReminderScheduler.syncNow(context)
}
