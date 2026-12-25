package ch.orellbuehler.kept.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CloudOff
import androidx.compose.material.icons.outlined.Sync
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.ui.common.LocalFormats
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

/** Says that what is shown is a copy kept on this device, and how old it is. */
@Composable
fun AsOfBanner(
    asOf: Long,
    refreshing: Boolean,
    modifier: Modifier = Modifier,
) {
    val time = asOf(asOf, System.currentTimeMillis(), ZoneId.systemDefault(), LocalFormats.current.locale)
    Surface(
        color = MaterialTheme.colorScheme.surfaceVariant,
        modifier = modifier.fillMaxWidth().semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
    ) {
        Row(
            Modifier.padding(horizontal = 16.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(
                if (refreshing) Icons.Outlined.Sync else Icons.Outlined.CloudOff,
                contentDescription = null,
                modifier = Modifier.size(16.dp),
            )
            Text(
                stringResource(if (refreshing) R.string.offline_as_of_updating else R.string.offline_as_of, time),
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}

/** The time of day for a moment of today, otherwise date and time. */
internal fun asOf(
    epochMillis: Long,
    now: Long,
    zone: ZoneId,
    locale: Locale,
): String {
    val then = Instant.ofEpochMilli(epochMillis).atZone(zone)
    val today = then.toLocalDate() == Instant.ofEpochMilli(now).atZone(zone).toLocalDate()
    val format =
        if (today) {
            DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT)
        } else {
            DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)
        }
    return then.format(format.withLocale(locale))
}
