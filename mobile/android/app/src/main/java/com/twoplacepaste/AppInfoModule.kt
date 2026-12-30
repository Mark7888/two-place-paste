package com.twoplacepaste

import android.app.LocaleManager
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.os.Build
import android.os.LocaleList
import androidx.annotation.RequiresApi
import androidx.appcompat.app.AppCompatDelegate
import androidx.core.app.LocaleManagerCompat
import androidx.core.content.pm.PackageInfoCompat
import androidx.core.os.LocaleListCompat
import com.facebook.react.bridge.Arguments
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.ReactContextBaseJavaModule
import com.facebook.react.bridge.ReactMethod
import com.facebook.react.bridge.UiThreadUtil

/**
 * Which build of the app this is, for Settings, and which language it is in.
 *
 * Both build values are what app/build.gradle stamped into the APK: the version name
 * scripts/version.sh computed, and the version code, which is the build's stamp
 * (seconds since 2025-01-01T00:00:00Z) — the same stamp the desktop turns into
 * its "Built" date. They are read from the installed package rather than from a
 * generated BuildConfig, so the build needs no extra configuration for them.
 *
 * The language is Android's own per-app language, so the choice made in the app
 * and the one in the system's settings are the same setting
 * (docs/internal/plans/localization.md, D13a).
 */
class AppInfoModule(reactContext: ReactApplicationContext) :
    ReactContextBaseJavaModule(reactContext) {

    override fun getName(): String = NAME

    /** read resolves with `{ version, stamp }`. */
    @ReactMethod
    fun read(promise: Promise) {
        try {
            val info = packageInfo()
            val result = Arguments.createMap()
            result.putString("version", info.versionName ?: "")
            // The bridge has no long; a stamp is far below 2^53, so a double
            // carries it exactly.
            result.putDouble("stamp", PackageInfoCompat.getLongVersionCode(info).toDouble())
            promise.resolve(result)
        } catch (e: Exception) {
            promise.reject(ERROR_CODE, "the app's version could not be read", e)
        }
    }

    /** preferredLanguages resolves with the system's languages, whatever this app is set to. */
    @ReactMethod
    fun preferredLanguages(promise: Promise) {
        try {
            val locales = LocaleManagerCompat.getSystemLocales(reactApplicationContext)
            val tags = Arguments.createArray()
            for (i in 0 until locales.size()) {
                locales[i]?.let { tags.pushString(it.toLanguageTag()) }
            }
            promise.resolve(tags)
        } catch (e: Exception) {
            promise.reject(ERROR_CODE, "the system's languages could not be read", e)
        }
    }

    /**
     * getAppLanguage resolves with this app's language tag, or "" when none is
     * set.
     *
     * AppCompatDelegate answers "none" while no activity exists, so from
     * Android 13 on the system is asked directly. Before that, AppCompat reads
     * its stored choice when the first activity is created, and JavaScript asks
     * only once a screen is up.
     */
    @ReactMethod
    fun getAppLanguage(promise: Promise) {
        try {
            val tag = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                val locales = localeManager().applicationLocales
                if (locales.isEmpty) "" else locales[0].toLanguageTag()
            } else {
                AppCompatDelegate.getApplicationLocales()[0]?.toLanguageTag() ?: ""
            }
            promise.resolve(tag)
        } catch (e: Exception) {
            promise.reject(ERROR_CODE, "the app's language could not be read", e)
        }
    }

    /** setAppLanguage sets this app's language, which the system then keeps. */
    @ReactMethod
    fun setAppLanguage(tag: String, promise: Promise) {
        UiThreadUtil.runOnUiThread {
            try {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    localeManager().applicationLocales = LocaleList.forLanguageTags(tag)
                } else {
                    AppCompatDelegate.setApplicationLocales(LocaleListCompat.forLanguageTags(tag))
                }
                promise.resolve(null)
            } catch (e: Exception) {
                promise.reject(ERROR_CODE, "the app's language could not be set", e)
            }
        }
    }

    @RequiresApi(Build.VERSION_CODES.TIRAMISU)
    private fun localeManager(): LocaleManager =
        reactApplicationContext.getSystemService(LocaleManager::class.java)

    private fun packageInfo(): PackageInfo {
        val pm = reactApplicationContext.packageManager
        val name = reactApplicationContext.packageName
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            pm.getPackageInfo(name, PackageManager.PackageInfoFlags.of(0))
        } else {
            @Suppress("DEPRECATION")
            pm.getPackageInfo(name, 0)
        }
    }

    companion object {
        const val NAME = "TppAppInfo"
        private const val ERROR_CODE = "tpp_app_info"
    }
}
