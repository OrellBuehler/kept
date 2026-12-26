package ch.orellbuehler.kept

class MapStore(
    vararg entries: Pair<String, String>,
) : KeyValueStore {
    val values = mutableMapOf(*entries)

    override fun get(key: String): String? = values[key]

    override fun set(
        key: String,
        value: String?,
    ) {
        if (value == null) values.remove(key) else values[key] = value
    }
}
