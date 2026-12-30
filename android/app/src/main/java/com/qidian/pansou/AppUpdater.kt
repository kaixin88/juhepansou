package com.qidian.pansou

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import android.util.Log
import androidx.core.content.FileProvider
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.net.HttpURLConnection
import java.net.Proxy
import java.net.ProxySelector
import java.net.URL
import java.security.MessageDigest
import java.util.concurrent.Callable
import java.util.concurrent.ExecutorCompletionService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

data class UpdateInfo(
    val versionLabel: String,
    val assetName: String,
    val downloadUrl: String,
    val digest: String?,
    val size: Long
)

data class DownloadedUpdate(
    val file: File,
    val node: String
)

/**
 * 检查 GitHub Releases 中的 qidianpansou-android.apk，并对直连 GitHub 与三个加速镜像测速，
 * 选择最快的可用节点下载，按 Release 资产的大小和 SHA256 校验后交给系统安装器。
 */
object AppUpdater {
    private const val TAG = "QidianUpdater"
    const val ASSET_NAME = "qidianpansou-android.apk"
    private const val API_URL = "https://api.github.com/repos/kaixin88/qidianpansou/releases/latest"
    private val MIRRORS = listOf(
        "https://gh-proxy.com/",
        "https://gh-proxy.org/",
        "https://hk.gh-proxy.com/"
    )
    private const val USER_AGENT = "QidianPanSearch-Android"
    private const val RELEASE_TIMEOUT_MS = 8000L
    private const val PROBE_TIMEOUT_MS = 6000L
    private const val PROBE_BYTES = 128 * 1024

    private fun candidates(target: String): List<String> =
        (listOf(target) + MIRRORS.map { it + target }).distinct()

    fun nodeName(url: String): String = when {
        url.startsWith("https://gh-proxy.com/") -> "gh-proxy.com"
        url.startsWith("https://gh-proxy.org/") -> "gh-proxy.org"
        url.startsWith("https://hk.gh-proxy.com/") -> "hk.gh-proxy.com"
        url.startsWith("https://api.github.com/") || url.startsWith("https://github.com/") -> "github"
        else -> "mirror"
    }

    fun checkForUpdate(context: Context): UpdateInfo? {
        val release = fetchLatestRelease()
        val asset = findAndroidAsset(release) ?: return null

        val localFile = File(context.applicationInfo.sourceDir)
        val localHash = sha256(localFile)
        val digest = normalizeDigest(if (asset.isNull("digest")) "" else asset.optString("digest"))
        val size = asset.optLong("size", 0L)

        val differs = when {
            !digest.isNullOrBlank() -> !digest.equals(localHash, ignoreCase = true)
            size > 0 && size != localFile.length() -> true
            else -> isAssetNewerThanInstall(context, asset.optString("updated_at"))
        }
        if (!differs) return null

        val label = (if (asset.isNull("label")) "" else asset.optString("label")).trim()
            .ifBlank { release.optString("tag_name").trim() }
        return UpdateInfo(
            versionLabel = label,
            assetName = asset.optString("name"),
            downloadUrl = asset.optString("browser_download_url"),
            digest = digest,
            size = size
        )
    }

    private fun isAssetNewerThanInstall(context: Context, updatedAt: String): Boolean {
        if (updatedAt.isBlank()) return false
        return try {
            val pkg = context.packageManager.getPackageInfo(context.packageName, 0)
            val assetMs = java.time.Instant.parse(updatedAt).toEpochMilli()
            assetMs > pkg.lastUpdateTime + 60_000L
        } catch (_: Exception) {
            false
        }
    }

    private fun findAndroidAsset(release: JSONObject): JSONObject? {
        val assets = release.optJSONArray("assets") ?: return null
        for (i in 0 until assets.length()) {
            val asset = assets.optJSONObject(i) ?: continue
            if (asset.optString("name") == ASSET_NAME) return asset
        }
        return null
    }

    private fun fetchLatestRelease(): JSONObject {
        val urls = candidates(API_URL)
        raceJson(urls, useProxy = false)?.let { return it }
        if (hasSystemHttpProxy()) {
            raceJson(urls, useProxy = true)?.let { return it }
        }
        throw IOException("检查更新失败，请检查网络后重试")
    }

    private fun raceJson(urls: List<String>, useProxy: Boolean): JSONObject? {
        if (urls.isEmpty()) return null
        val pool = Executors.newFixedThreadPool(urls.size)
        try {
            val completion = ExecutorCompletionService<Pair<String, JSONObject>>(pool)
            urls.forEach { url ->
                completion.submit(Callable { url to fetchJsonOnce(url, useProxy) })
            }
            val deadline = System.currentTimeMillis() + RELEASE_TIMEOUT_MS
            repeat(urls.size) {
                val remain = deadline - System.currentTimeMillis()
                if (remain <= 0) return null
                val future = completion.poll(remain, TimeUnit.MILLISECONDS) ?: return null
                try {
                    val (url, obj) = future.get()
                    Log.i(TAG, "release fetched via ${nodeName(url)} proxy=$useProxy")
                    return obj
                } catch (e: Exception) {
                    Log.w(TAG, "release candidate failed: ${e.cause?.message ?: e.message}")
                }
            }
            return null
        } catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
            return null
        } finally {
            pool.shutdownNow()
        }
    }

    private fun fetchJsonOnce(url: String, useProxy: Boolean): JSONObject {
        val conn = openFollowingRedirects(url, useProxy = useProxy, range = null, timeoutMs = 7000) { c ->
            c.setRequestProperty("Accept", "application/vnd.github+json")
        }
        try {
            val status = conn.responseCode
            if (status != HttpURLConnection.HTTP_OK) throw IOException("HTTP $status")
            val body = conn.inputStream.bufferedReader(Charsets.UTF_8).use { it.readText() }
            val obj = JSONObject(body)
            if (obj.optString("tag_name").isBlank()) throw IOException("无效的 Release 响应")
            if (findAndroidAsset(obj) == null) throw IOException("该版本未包含 Android 安装包")
            return obj
        } finally {
            conn.disconnect()
        }
    }

    fun cachedUpdate(context: Context, info: UpdateInfo): File? {
        val file = updateFile(context)
        if (!file.isFile) return null
        if (info.size > 0 && file.length() != info.size) return null
        if (!info.digest.isNullOrBlank() && !info.digest.equals(sha256(file), ignoreCase = true)) return null
        return file
    }

    private fun updateFile(context: Context): File =
        File(File(context.filesDir, "updates").apply { mkdirs() }, ASSET_NAME)

    fun download(
        context: Context,
        info: UpdateInfo,
        isCancelled: () -> Boolean,
        onNode: (String) -> Unit,
        onProgress: (Int) -> Unit
    ): DownloadedUpdate {
        if (info.downloadUrl.isBlank()) throw IOException("缺少更新下载地址")
        val dest = updateFile(context)
        val part = File(dest.parentFile, "$ASSET_NAME.part")
        val urls = candidates(info.downloadUrl)
        val ordered = orderBySpeed(urls, isCancelled)
        val proxyModes = if (hasSystemHttpProxy()) listOf(false, true) else listOf(false)
        var lastError: Exception? = null

        for (useProxy in proxyModes) {
            for (url in ordered) {
                if (isCancelled()) {
                    part.delete()
                    throw IOException("已取消")
                }
                val node = nodeName(url)
                onNode(if (useProxy) "$node（系统代理）" else node)
                try {
                    downloadOne(url, useProxy, part, dest, info, isCancelled, onProgress)
                    Log.i(TAG, "download ok via $node proxy=$useProxy bytes=${dest.length()}")
                    return DownloadedUpdate(dest, node)
                } catch (e: Exception) {
                    lastError = e
                    part.delete()
                    Log.w(TAG, "download failed via $node proxy=$useProxy: ${e.message}")
                    if (isCancelled()) throw IOException("已取消")
                }
            }
        }
        throw IOException("更新下载失败，请检查网络后重试", lastError)
    }

    /**
     * 并发对每个节点请求前 128 KiB，按实际吞吐（字节/毫秒）从快到慢排序。
     * 不可用节点排在最后，仍作为兜底候选。
     */
    private fun orderBySpeed(urls: List<String>, isCancelled: () -> Boolean): List<String> {
        if (urls.size <= 1) return urls
        val scores = LinkedHashMap<String, Double>()
        probeAll(urls, useProxy = false, isCancelled, scores)
        if (scores.isEmpty() && hasSystemHttpProxy()) {
            probeAll(urls, useProxy = true, isCancelled, scores)
        }
        val ordered = urls.sortedWith(
            compareByDescending<String> { scores[it] ?: -1.0 }
        )
        Log.i(TAG, "speed order: " + ordered.joinToString(" > ") { url ->
            val score = scores[url]
            if (score == null) "${nodeName(url)}(fail)" else "${nodeName(url)}(${String.format("%.1f", score)}KB/s)"
        })
        return ordered
    }

    private fun probeAll(
        urls: List<String>,
        useProxy: Boolean,
        isCancelled: () -> Boolean,
        scores: MutableMap<String, Double>
    ) {
        val pool = Executors.newFixedThreadPool(urls.size)
        try {
            val completion = ExecutorCompletionService<Pair<String, Double>>(pool)
            urls.forEach { url ->
                completion.submit(Callable {
                    url to probe(url, useProxy, isCancelled)
                })
            }
            val deadline = System.currentTimeMillis() + PROBE_TIMEOUT_MS
            repeat(urls.size) {
                val remain = deadline - System.currentTimeMillis()
                if (remain <= 0) return
                val future = completion.poll(remain, TimeUnit.MILLISECONDS) ?: return
                val result = runCatching { future.get() }.getOrNull() ?: return@repeat
                if (result.second > 0) scores[result.first] = result.second
            }
        } catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
        } finally {
            pool.shutdownNow()
        }
    }

    private fun probe(url: String, useProxy: Boolean, isCancelled: () -> Boolean): Double {
        val startNanos = System.nanoTime()
        val conn = openFollowingRedirects(
            url,
            useProxy = useProxy,
            range = "bytes=0-${PROBE_BYTES - 1}",
            timeoutMs = 4000
        )
        var total = 0
        try {
            val status = conn.responseCode
            if (status != HttpURLConnection.HTTP_OK && status != 206) {
                throw IOException("HTTP $status")
            }
            val buf = ByteArray(16 * 1024)
            conn.inputStream.use { input ->
                while (total < PROBE_BYTES) {
                    if (isCancelled()) throw IOException("已取消")
                    val n = input.read(buf, 0, minOf(buf.size, PROBE_BYTES - total))
                    if (n <= 0) break
                    if (total == 0 && (n < 2 || buf[0] != 0x50.toByte() || buf[1] != 0x4B.toByte())) {
                        throw IOException("返回内容不是 APK")
                    }
                    total += n
                }
            }
        } finally {
            conn.disconnect()
        }
        if (total <= 0) throw IOException("空响应")
        val elapsedMs = maxOf(1.0, (System.nanoTime() - startNanos) / 1_000_000.0)
        return total / elapsedMs
    }

    private fun downloadOne(
        url: String,
        useProxy: Boolean,
        part: File,
        dest: File,
        info: UpdateInfo,
        isCancelled: () -> Boolean,
        onProgress: (Int) -> Unit
    ) {
        val conn = openFollowingRedirects(url, useProxy = useProxy, range = null, timeoutMs = 15_000)
        var total = 0L
        val digest = MessageDigest.getInstance("SHA-256")
        try {
            val status = conn.responseCode
            if (status != HttpURLConnection.HTTP_OK) throw IOException("HTTP $status")
            if (conn.contentLengthLong > 0 && info.size > 0 && conn.contentLengthLong != info.size) {
                throw IOException("文件大小不一致")
            }
            var lastPercent = -1
            conn.inputStream.use { input ->
                FileOutputStream(part).use { output ->
                    val buf = ByteArray(64 * 1024)
                    while (true) {
                        if (isCancelled()) throw IOException("已取消")
                        val n = input.read(buf)
                        if (n <= 0) break
                        total += n
                        if (info.size > 0 && total > info.size) throw IOException("文件大小超出预期")
                        output.write(buf, 0, n)
                        digest.update(buf, 0, n)
                        if (info.size > 0) {
                            val percent = ((total * 100) / info.size).toInt().coerceIn(0, 100)
                            if (percent >= lastPercent + 2 || percent == 100) {
                                lastPercent = percent
                                onProgress(percent)
                            }
                        }
                    }
                }
            }
        } finally {
            conn.disconnect()
        }

        if (total <= 0) throw IOException("下载内容为空")
        if (info.size > 0 && total != info.size) {
            throw IOException("文件大小不匹配（期望 ${info.size}，实际 $total）")
        }
        if (!info.digest.isNullOrBlank()) {
            val got = digest.digest().toHex()
            if (!got.equals(info.digest, ignoreCase = true)) {
                throw IOException("SHA256 校验失败")
            }
        }
        if (dest.exists()) dest.delete()
        if (!part.renameTo(dest)) {
            throw IOException("保存更新包失败")
        }
    }

    private fun openFollowingRedirects(
        target: String,
        useProxy: Boolean,
        range: String?,
        timeoutMs: Int,
        configure: (HttpURLConnection) -> Unit = {}
    ): HttpURLConnection {
        var current = target
        repeat(6) { hop ->
            val url = URL(current)
            val raw = if (useProxy) url.openConnection() else url.openConnection(Proxy.NO_PROXY)
            val conn = raw as HttpURLConnection
            conn.connectTimeout = minOf(timeoutMs, 6000)
            conn.readTimeout = timeoutMs
            conn.instanceFollowRedirects = false
            conn.requestMethod = "GET"
            conn.setRequestProperty("User-Agent", USER_AGENT)
            if (!range.isNullOrBlank()) conn.setRequestProperty("Range", range)
            configure(conn)
            val status = conn.responseCode
            if (status in 300..399) {
                val location = conn.getHeaderField("Location")
                conn.disconnect()
                if (location.isNullOrBlank()) throw IOException("重定向缺少地址")
                current = URL(url, location).toString()
                if (hop == 5) throw IOException("重定向次数过多")
            } else {
                return conn
            }
        }
        throw IOException("重定向次数过多")
    }

    private fun hasSystemHttpProxy(): Boolean {
        return try {
            ProxySelector.getDefault()?.select(java.net.URI(API_URL))?.any { it.type() == Proxy.Type.HTTP } == true
        } catch (_: Exception) {
            false
        }
    }

    private fun normalizeDigest(raw: String): String? {
        var value = raw.trim().lowercase()
        if (value.startsWith("sha256:")) value = value.removePrefix("sha256:").trim()
        if (value.length != 64 || value.any { it !in "0123456789abcdef" }) return null
        return value
    }

    private fun sha256(file: File): String {
        val md = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { input ->
            val buf = ByteArray(64 * 1024)
            while (true) {
                val n = input.read(buf)
                if (n <= 0) break
                md.update(buf, 0, n)
            }
        }
        return md.digest().toHex()
    }

    private fun ByteArray.toHex(): String {
        val out = StringBuilder(size * 2)
        for (b in this) {
            val v = b.toInt() and 0xFF
            out.append("0123456789abcdef"[v ushr 4])
            out.append("0123456789abcdef"[v and 0x0F])
        }
        return out.toString()
    }

    fun canInstall(context: Context): Boolean =
        context.packageManager.canRequestPackageInstalls()

    fun openInstallPermission(context: Context) {
        val intent = Intent(
            Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
            Uri.parse("package:${context.packageName}")
        ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        context.startActivity(intent)
    }

    fun installApk(context: Context, file: File) {
        val uri = FileProvider.getUriForFile(
            context,
            "${context.packageName}.fileprovider",
            file
        )
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
    }
}
