package ch.orellbuehler.kept

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.IO
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString
import kotlin.time.Clock

/**
 * Texts the platform keeps encrypted on this device and out of its backups. Nothing here throws: what cannot be read
 * counts as missing, and [write] says whether the text was kept.
 */
interface SecretFiles {
    fun read(name: String): String?

    /** Replaces the text of [name] as a whole or not at all. */
    fun write(
        name: String,
        text: String,
    ): Boolean

    fun remove(name: String)

    /** Removes every text and the key they were encrypted with. */
    fun clear()
}

internal object KeepsNothing : SecretFiles {
    override fun read(name: String): String? = null

    override fun write(
        name: String,
        text: String,
    ): Boolean = false

    override fun remove(name: String) = Unit

    override fun clear() = Unit
}

/** What the server last answered for a page. */
data class PageCopy(
    /** The `data` object as JSON text, as in [PageResponse.json]. */
    val json: String,
    val loadedAtEpochMillis: Long,
)

/**
 * The last answer of every page the user opened, for when the server is out of reach. It goes with the session:
 * signing out, another server and a session the server ended all remove it.
 */
class PageCopies internal constructor(
    private val files: SecretFiles,
    private val now: () -> Long = { Clock.System.now().toEpochMilliseconds() },
) {
    private val lock = Mutex()

    /** Which file holds which page, the one kept longest ago first. Read once, then kept in step with the file. */
    private var index: LinkedHashMap<String, String>? = null

    suspend fun page(
        path: String,
        query: Map<String, String> = emptyMap(),
    ): PageCopy? = read(key(path, query))

    internal suspend fun keepPage(
        path: String,
        query: Map<String, String>,
        json: String,
        stillWanted: () -> Boolean,
    ) {
        if (worthKeeping(path)) keep(key(path, query), json, stillWanted)
    }

    internal suspend fun dropPage(
        path: String,
        query: Map<String, String>,
    ) = locked {
        val index = index()
        val name = index.remove(key(path, query)) ?: return@locked
        files.remove(name)
        save(index)
    }

    internal suspend fun read(key: String): PageCopy? =
        locked {
            val text = index()[key]?.let(files::read) ?: return@locked null
            val loadedAt = text.substringBefore('\n').toLongOrNull() ?: return@locked null
            PageCopy(text.substringAfter('\n'), loadedAt)
        }

    /** [stillWanted] is asked when no other call can come in between: the user may have signed out meanwhile. */
    internal suspend fun keep(
        key: String,
        json: String,
        stillWanted: () -> Boolean,
    ) = locked {
        if (json.length > MAX_LENGTH || !stillWanted()) return@locked
        val index = index()
        val name = index.remove(key) ?: freeName(index.values)
        if (files.write(name, "${now()}\n$json")) index[key] = name else files.remove(name)
        while (index.size > MAX_COPIES) {
            val oldest = index.keys.first()
            index.remove(oldest)?.let(files::remove)
        }
        save(index)
    }

    internal fun clear() =
        runBlocking {
            locked {
                index = LinkedHashMap()
                files.clear()
            }
        }

    private suspend fun <T> locked(block: () -> T): T = withContext(Dispatchers.IO) { lock.withLock { block() } }

    private fun index(): LinkedHashMap<String, String> =
        index ?: LinkedHashMap(
            files.read(INDEX)?.let { runCatching { KeptJson.decodeFromString<Map<String, String>>(it) }.getOrNull() }.orEmpty(),
        ).also { index = it }

    private fun save(index: Map<String, String>) {
        files.write(INDEX, KeptJson.encodeToString(index))
    }

    internal companion object {
        const val MAX_COPIES = 80
        const val MAX_LENGTH = 1_000_000
        private const val INDEX = "index"

        /** Unambiguous whatever a search text contains. */
        fun key(
            path: String,
            query: Map<String, String>,
        ): String =
            KeptJson.encodeToString(
                listOf(path.trim('/')) + query.entries.sortedBy { it.key }.flatMap { listOf(it.key, it.value) },
            )

        /**
         * Settings, imports and new entries are forms: they are of no use without the server, and what is typed into
         * one must not start from old values.
         */
        fun worthKeeping(path: String): Boolean {
            val parts = path.trim('/').split('/')
            return parts.first() !in setOf("settings", "import") && parts.last() != "new"
        }

        private fun freeName(taken: Collection<String>): String =
            generateSequence(1) { it + 1 }.map { it.toString() }.first { it !in taken }
    }
}
