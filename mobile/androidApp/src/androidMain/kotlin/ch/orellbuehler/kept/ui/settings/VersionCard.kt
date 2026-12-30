package ch.orellbuehler.kept.ui.settings

import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ch.orellbuehler.kept.BuildConfig
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.KeptSdk
import ch.orellbuehler.kept.Outdated
import ch.orellbuehler.kept.R
import ch.orellbuehler.kept.ServerInfo
import ch.orellbuehler.kept.ui.components.KeyValueRow
import ch.orellbuehler.kept.ui.components.SectionCard
import ch.orellbuehler.kept.ui.theme.kept

/** What the connected server said about its version when it was last asked. */
class ServerVersion(
    private val sdk: KeptSdk,
) {
    var info by mutableStateOf<ServerInfo?>(null)
        private set
    var error by mutableStateOf<String?>(null)
        private set
    var refreshing by mutableStateOf(false)
        private set

    suspend fun load() {
        try {
            info = sdk.serverInfo()
            error = null
        } catch (e: KeptException) {
            info = null
            error = e.message
        }
    }

    suspend fun refresh() {
        refreshing = true
        try {
            load()
        } finally {
            refreshing = false
        }
    }
}

/** The versions of the app and of the server, and which of the two to update. */
@Composable
fun VersionCard(server: ServerVersion) {
    val info = server.info
    val error = server.error
    SectionCard(title = stringResource(R.string.settings_versions)) {
        KeyValueRow(stringResource(R.string.settings_app), BuildConfig.VERSION_NAME)
        KeyValueRow(
            stringResource(R.string.settings_server),
            when {
                info == null && error == null -> stringResource(R.string.settings_version_loading)
                else -> info?.version?.ifEmpty { null } ?: stringResource(R.string.settings_version_unknown)
            },
        )
        if (error != null) Note(error)
        when (info?.outdated(BuildConfig.VERSION_NAME)) {
            Outdated.APP -> Note(stringResource(R.string.settings_app_outdated, info.version))
            Outdated.SERVER -> Note(stringResource(R.string.settings_server_outdated, BuildConfig.VERSION_NAME))
            null -> Unit
        }
    }
}

@Composable
private fun Note(text: String) {
    Text(
        text,
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.kept.warning,
        modifier = Modifier.padding(top = 8.dp),
    )
}
