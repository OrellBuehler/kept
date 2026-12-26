package ch.orellbuehler.kept.model

import ch.orellbuehler.kept.KeptErrorKind
import ch.orellbuehler.kept.KeptException
import ch.orellbuehler.kept.PageResponse
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json

/** Decoder for page data: fields the app does not know are ignored, so the server may add some. */
val ApiJson =
    Json {
        ignoreUnknownKeys = true
        isLenient = true
        explicitNulls = false
        coerceInputValues = true
    }

/** A page answered with a redirect instead of data; [location] is the web path it points to. */
class PageRedirect(
    val location: String,
) : Exception("The page moved to $location")

/** Where [load] reads a page from: the server, or the copies this device keeps. */
fun interface PageSource {
    suspend fun page(
        path: String,
        query: Map<String, String>,
    ): PageResponse
}

/**
 * Page data with a long list that the server answers in parts (its `page` query). The app shows the
 * parts below each other and fetches the next one while the user scrolls.
 */
interface PagedPage<T> {
    /** The last part in this data, from 1. */
    val part: Int
    val partCount: Int

    /** This data with the rows of [next] below its own. */
    fun append(next: T): T
}

/** Loads a page of `/api/app/v1/pages/` and decodes its data. */
suspend inline fun <reified T> PageSource.load(
    path: String,
    query: Map<String, String> = emptyMap(),
): T {
    val page = page(path, query)
    val json = page.json ?: throw PageRedirect(page.redirect.orEmpty())
    return decodePage(json)
}

inline fun <reified T> decodePage(json: String): T =
    try {
        ApiJson.decodeFromString<T>(json)
    } catch (e: SerializationException) {
        throw KeptException(
            KeptErrorKind.SERVER,
            "The server answered something this app does not understand. Update the app or the server.",
        )
    }
