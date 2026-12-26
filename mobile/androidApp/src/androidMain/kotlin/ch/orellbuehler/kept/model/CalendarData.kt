package ch.orellbuehler.kept.model

import kotlinx.serialization.Serializable

/** `GET pages/settings/calendar`. */
@Serializable
data class CalendarPage(
    val links: List<CalendarLink> = emptyList(),
    val max: Int = Int.MAX_VALUE,
)

@Serializable
data class CalendarLink(
    val id: String,
    val name: String = "",
    val showAmounts: Boolean = false,
    val lastUsedAt: Long? = null,
)

/** What `create` answers with. [url] is a secret the server shows once. */
@Serializable
class CreatedCalendarLink(
    val url: String,
    val localOnly: Boolean = false,
)
