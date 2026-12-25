package ch.orellbuehler.kept.store

import ch.orellbuehler.kept.MapStore
import java.io.File
import java.nio.file.Files
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class EncryptedFilesTest {
    private val directory: File = Files.createTempDirectory("copies").toFile()
    private val secure = MapStore()
    private val files = EncryptedFiles(directory, secure)

    @AfterTest
    fun cleanUp() {
        directory.deleteRecursively()
    }

    @Test
    fun `gives back what was written, and only the newest`() {
        assertTrue(files.write("1", "first"))
        assertTrue(files.write("1", "Zürich 🏦"))

        assertEquals("Zürich 🏦", files.read("1"))
        assertEquals(listOf("1"), directory.list()?.toList())
    }

    @Test
    fun `does not leave the text readable`() {
        files.write("1", "a very secret page")

        assertFalse(File(directory, "1").readBytes().toString(Charsets.ISO_8859_1).contains("secret"))
    }

    @Test
    fun `a file under another name reads as missing and is deleted`() {
        files.write("1", "page")
        File(directory, "1").copyTo(File(directory, "2"))

        assertNull(files.read("2"))
        assertFalse(File(directory, "2").exists())
        assertEquals("page", files.read("1"))
    }

    @Test
    fun `a changed byte reads as missing`() {
        files.write("1", "page")
        val file = File(directory, "1")
        val bytes = file.readBytes()
        bytes[bytes.lastIndex] = (bytes.last().toInt() xor 1).toByte()
        file.writeBytes(bytes)

        assertNull(files.read("1"))
        assertFalse(file.exists())
    }

    @Test
    fun `a lost key makes old files unreadable, and new ones work`() {
        files.write("1", "page")
        secure.values.clear()
        val later = EncryptedFiles(directory, secure)

        assertNull(later.read("1"))
        assertTrue(later.write("2", "new"))
        assertEquals("new", later.read("2"))
    }

    @Test
    fun `the key survives a new instance`() {
        files.write("1", "page")

        assertEquals("page", EncryptedFiles(directory, secure).read("1"))
    }

    @Test
    fun `remove and clear delete the files, clear the key too`() {
        files.write("1", "one")
        files.write("2", "two")
        files.remove("1")
        assertNull(files.read("1"))

        files.clear()

        assertNull(files.read("2"))
        assertEquals(emptyList(), directory.list()?.toList())
        assertTrue(secure.values.isEmpty())
    }
}
