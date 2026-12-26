package ch.orellbuehler.kept.ui.accounts

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import ch.orellbuehler.kept.R

/** The category line of a payment in a list; a split one says how many further categories it has. */
@Composable
internal fun CategoryLine(
    text: String,
    more: Int,
) {
    val spoken = stringResource(R.string.split_and_more, text, more)
    Text(
        if (more > 0) "$text +$more" else text,
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = if (more > 0) Modifier.semantics { contentDescription = spoken } else Modifier,
    )
}
