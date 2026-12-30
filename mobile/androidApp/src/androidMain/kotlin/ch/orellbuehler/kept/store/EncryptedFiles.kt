package ch.orellbuehler.kept.store

import android.util.Log
import ch.orellbuehler.kept.KeyValueStore
import ch.orellbuehler.kept.SecretFiles
import java.io.File
import java.io.FileOutputStream
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.security.GeneralSecurityException
import java.security.SecureRandom
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

private const val TAG = "EncryptedFiles"
private const val TRANSFORMATION = "AES/GCM/NoPadding"
private const val KEY_BYTES = 32
private const val IV_BYTES = 12
private const val TAG_BITS = 128

/**
 * One AES-GCM encrypted file per name. Whole pages are encrypted in software, which the Android Keystore would be slow
 * at; only the random data key is kept there (in [secure], as [keyName]). The name is authenticated, so files cannot be
 * swapped.
 */
class EncryptedFiles(
    private val directory: File,
    private val secure: KeyValueStore,
    /** Each directory has its own: [clear] takes the key away. */
    private val keyName: String,
) : SecretFiles {
    private var cached: SecretKey? = null

    @Synchronized
    override fun read(name: String): String? {
        val file = File(directory, name)
        return try {
            if (!file.isFile) return null
            val bytes = file.readBytes()
            val key = storedKey()
            if (key == null || bytes.size <= IV_BYTES) {
                file.delete()
                return null
            }
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(TAG_BITS, bytes, 0, IV_BYTES))
            cipher.updateAAD(name.toByteArray())
            String(cipher.doFinal(bytes, IV_BYTES, bytes.size - IV_BYTES), Charsets.UTF_8)
        } catch (e: GeneralSecurityException) {
            warn("read", e)
            file.delete()
            null
        } catch (e: Exception) {
            warn("read", e)
            null
        }
    }

    @Synchronized
    override fun write(
        name: String,
        text: String,
    ): Boolean {
        var temporary: File? = null
        return try {
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.ENCRYPT_MODE, storedKey() ?: newKey())
            cipher.updateAAD(name.toByteArray())
            val bytes = cipher.iv + cipher.doFinal(text.toByteArray(Charsets.UTF_8))
            directory.mkdirs()
            val next = File.createTempFile("write", ".tmp", directory)
            temporary = next
            FileOutputStream(next).use {
                it.write(bytes)
                it.fd.sync()
            }
            Files.move(next.toPath(), File(directory, name).toPath(), StandardCopyOption.ATOMIC_MOVE)
            true
        } catch (e: Exception) {
            warn("write", e)
            temporary?.delete()
            false
        }
    }

    @Synchronized
    override fun remove(name: String) {
        try {
            File(directory, name).delete()
        } catch (e: Exception) {
            warn("remove", e)
        }
    }

    @Synchronized
    override fun clear() {
        cached = null
        // The key first: whatever file cannot be deleted is unreadable without it.
        try {
            secure.set(keyName, null)
        } catch (e: Exception) {
            warn("clear key", e)
        }
        try {
            directory.listFiles()?.forEach { it.delete() }
        } catch (e: Exception) {
            warn("clear files", e)
        }
    }

    private fun storedKey(): SecretKey? {
        cached?.let { return it }
        val stored = secure.get(keyName) ?: return null
        val bytes =
            try {
                Base64.getDecoder().decode(stored)
            } catch (e: IllegalArgumentException) {
                warn("key", e)
                return null
            }
        if (bytes.size != KEY_BYTES) return null
        return SecretKeySpec(bytes, "AES").also { cached = it }
    }

    private fun newKey(): SecretKey {
        val bytes = ByteArray(KEY_BYTES).also { SecureRandom().nextBytes(it) }
        secure.set(keyName, Base64.getEncoder().encodeToString(bytes))
        return SecretKeySpec(bytes, "AES").also { cached = it }
    }

    private fun warn(
        step: String,
        e: Exception,
    ) {
        Log.w(TAG, "$step failed: ${e.javaClass.simpleName}")
    }
}
