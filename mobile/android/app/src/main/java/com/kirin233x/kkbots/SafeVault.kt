package com.kirin233x.kkbots

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import androidx.core.content.edit
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** 绑定信息用系统 Keystore 里的钥匙加密后再存，钥匙导不出来。 */
class SafeVault(context: Context) : com.kirin233x.kkbots.link.Vault {
    private val prefs = context.getSharedPreferences("bond", Context.MODE_PRIVATE)

    private fun key(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (store.getKey(NAME, null) as? SecretKey)?.let { return it }
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(
                KeyGenParameterSpec.Builder(NAME, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build(),
            )
            generateKey()
        }
    }

    @Synchronized override fun load(): String = try {
        val all = Base64.decode(prefs.getString("v", "") ?: "", Base64.NO_WRAP)
        if (all.size < 13) "" else Cipher.getInstance(MODE).run {
            init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, all, 0, 12))
            String(doFinal(all, 12, all.size - 12), Charsets.UTF_8)
        }
    } catch (_: Exception) { // 钥匙没了（比如恢复了备份），当没绑定过
        ""
    }

    @Synchronized override fun save(text: String) {
        if (text.isEmpty()) return prefs.edit(commit = true) { clear() }
        val c = Cipher.getInstance(MODE).apply { init(Cipher.ENCRYPT_MODE, key()) }
        val out = c.iv + c.doFinal(text.toByteArray(Charsets.UTF_8))
        prefs.edit(commit = true) { putString("v", Base64.encodeToString(out, Base64.NO_WRAP)) }
    }

    private companion object {
        const val NAME = "kkbots-bond"
        const val MODE = "AES/GCM/NoPadding"
    }
}
