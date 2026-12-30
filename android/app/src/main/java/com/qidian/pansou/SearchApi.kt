package com.qidian.pansou

import java.io.IOException
import java.net.HttpURLConnection
import java.net.Proxy
import java.net.ProxySelector
import java.net.URL
import java.net.URLEncoder
import java.util.Locale
import java.util.concurrent.Callable
import java.util.concurrent.ExecutorCompletionService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import org.json.JSONObject

data class SearchOutcome(
    val items: List<UnifiedResource>,
    val tookMs: Long
)

object SearchApi {
    private const val BASE_URL = "https://api.99pan.cn"
    private const val USER_AGENT = "Mozilla/5.0 (Linux; Android 10)"

    private val reQuark = Regex("""https?://pan\.quark\.cn/s/([a-zA-Z0-9]+)""")
    private val reUC = Regex("""https?://drive\.uc\.cn/s/([a-zA-Z0-9]+)""")
    private val reBaidu = Regex("""https?://pan\.baidu\.com/(?:s/1?([a-zA-Z0-9_-]+)|share/init\?surl=([a-zA-Z0-9_-]+))""")
    private val re139 = Regex("""https?://(?:yun\.139\.com|caiyun\.139\.com)/(?:shareweb/#/w/i/|m/i\?|link/w/i/)([a-zA-Z0-9]+)""")
    private val reAliyun = Regex("""https?://(?:www\.)?(?:aliyundrive\.com|alipan\.com)/s/([a-zA-Z0-9]+)""")
    private val re115 = Regex("""https?://(?:115\.com|115cdn\.com|anxia\.com)/s/([a-zA-Z0-9]+)""")
    private val re123 = Regex("""https?://(?:www\.)?(?:123pan\.com|123pan\.cn|123684\.com|123865\.com|123912\.com|123592\.com)/s/([a-zA-Z0-9-]+)""")
    private val reTianyi = Regex("""https?://cloud\.189\.cn/(?:t/|web/share\?code=)([a-zA-Z0-9]+)""")
    private val reXunlei = Regex("""https?://pan\.xunlei\.com/s/([a-zA-Z0-9_-]+)""")
    private val rePikPak = Regex("""https?://mypikpak\.com/s/([a-zA-Z0-9_-]+)""")
    private val rePwdParam = Regex("""(?:[?&](?:pwd|password|code)=)([a-zA-Z0-9]{3,8})""")

    fun search(query: String): SearchOutcome {
        val start = System.currentTimeMillis()
        val pool = Executors.newFixedThreadPool(2)
        val future1 = pool.submit(Callable { fetchPage(query, 1) })
        val future2 = pool.submit(Callable { fetchPage(query, 2) })
        val firstResult = runCatching { future1.get() }
        val secondResult = runCatching { future2.get(5, TimeUnit.SECONDS) }
        pool.shutdownNow()

        val first = firstResult.getOrNull()
        val second = secondResult.getOrNull()
        if (first == null && second == null) {
            val cause = firstResult.exceptionOrNull()?.cause
                ?: secondResult.exceptionOrNull()?.cause
                ?: firstResult.exceptionOrNull()
            throw mapError(cause)
        }
        if (first?.popular == true) {
            return SearchOutcome(emptyList(), System.currentTimeMillis() - start)
        }
        val merged = LinkedHashMap<String, UnifiedResource>()
        first?.items?.forEach { merged[it.id] = it }
        if (second != null && !second.popular) {
            second.items.forEach { item ->
                if (!merged.containsKey(item.id)) merged[item.id] = item
            }
        }
        val items = merged.values.take(30).toList()
        return SearchOutcome(items, System.currentTimeMillis() - start)
    }

    private fun mapError(cause: Throwable?): IOException {
        val raw = cause?.message.orEmpty()
        val friendly = when {
            cause is java.net.SocketTimeoutException || raw.contains("timeout", true) || raw.contains("timed out", true) ->
                "搜索超时，请重试"
            raw.contains("无法连接") || raw.contains("网络") || cause is java.net.ConnectException || cause is java.net.UnknownHostException ->
                "网络连接失败，请检查网络后重试"
            raw.isNotBlank() && raw.none { it.code < 128 && !it.isLetterOrDigit() && it != ' ' && it != '，' && it != '。' } &&
                raw.none { it in "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ" } -> raw
            else -> "搜索失败，请检查网络后重试"
        }
        return IOException(friendly)
    }

    private data class PageResult(
        val items: List<UnifiedResource>,
        val popular: Boolean
    )

    private fun fetchPage(query: String, page: Int): PageResult {
        val url = URL("$BASE_URL/v1/search?q=${URLEncoder.encode(query, "UTF-8")}&kind=all&limit=20&page=$page")
        if (!hasSystemHttpProxy(url)) {
            return fetchPageOnce(url, useProxy = false)
        }
        val pool = Executors.newFixedThreadPool(2)
        val completion = ExecutorCompletionService<PageResult>(pool)
        var lastError: Exception? = null
        completion.submit(Callable { fetchPageOnce(url, useProxy = false) })
        val directDeadline = System.currentTimeMillis() + 1200
        while (true) {
            val remain = directDeadline - System.currentTimeMillis()
            if (remain <= 0) break
            val done = completion.poll(remain, TimeUnit.MILLISECONDS) ?: break
            try {
                pool.shutdownNow()
                return done.get()
            } catch (e: Exception) {
                lastError = (e.cause as? Exception) ?: e
                break
            }
        }
        completion.submit(Callable { fetchPageOnce(url, useProxy = true) })
        val deadline = System.currentTimeMillis() + 12000
        while (true) {
            val remain = deadline - System.currentTimeMillis()
            if (remain <= 0) break
            val done = completion.poll(remain, TimeUnit.MILLISECONDS) ?: break
            try {
                pool.shutdownNow()
                return done.get()
            } catch (e: Exception) {
                lastError = (e.cause as? Exception) ?: e
            }
        }
        pool.shutdownNow()
        throw lastError ?: IOException("搜索超时，请重试")
    }

    private fun hasSystemHttpProxy(url: URL): Boolean {
        return try {
            ProxySelector.getDefault()?.select(url.toURI())?.any { it.type() == Proxy.Type.HTTP } == true
        } catch (_: Exception) {
            false
        }
    }

    private fun fetchPageOnce(url: URL, useProxy: Boolean): PageResult {
        val conn = (if (useProxy) url.openConnection() else url.openConnection(Proxy.NO_PROXY)) as HttpURLConnection
        conn.connectTimeout = 5000
        conn.readTimeout = 8000
        conn.requestMethod = "GET"
        conn.setRequestProperty("User-Agent", USER_AGENT)
        conn.setRequestProperty("Accept", "application/json")
        try {
            val status = conn.responseCode
            val stream = if (status in 200..299) conn.inputStream else conn.errorStream
            val body = stream?.bufferedReader(Charsets.UTF_8)?.use { it.readText() }.orEmpty()
            if (status !in 200..299) {
                val message = when (status) {
                    429 -> "搜索太频繁，请稍后再试"
                    400 -> "搜索词不符合要求，请换个关键词"
                    else -> "搜索服务暂时不可用，请稍后重试"
                }
                throw IOException(message)
            }
            return parseResponse(body)
        } finally {
            conn.disconnect()
        }
    }

    private fun parseResponse(body: String): PageResult {
        val root = JSONObject(body)
        if (root.optInt("code", 0) != 200) {
            val msg = root.optString("msg").trim()
            throw IOException(msg.ifBlank { "搜索服务返回异常" })
        }
        val data = root.optJSONObject("data") ?: return PageResult(emptyList(), false)
        if (data.optString("match").equals("popular", true)) {
            return PageResult(emptyList(), true)
        }
        val results = data.optJSONArray("results") ?: return PageResult(emptyList(), false)
        val items = ArrayList<UnifiedResource>(results.length())
        for (i in 0 until results.length()) {
            val r = results.optJSONObject(i) ?: continue
            val title = r.optString("title").trim()
            if (title.isEmpty()) continue
            val linkArr = r.optJSONArray("links") ?: continue
            val links = ArrayList<ResourceLink>()
            val platforms = ArrayList<String>()
            val seen = HashSet<String>()
            for (j in 0 until linkArr.length()) {
                val l = linkArr.optJSONObject(j) ?: continue
                val rawUrl = l.optString("url").trim().ifEmpty { l.optString("jump_url").trim() }
                if (rawUrl.isEmpty() || isMagnetUrl(rawUrl)) continue
                val provider = l.optString("provider").trim()
                val providerName = l.optString("provider_name").trim()
                if (isMagnetLabel(provider) || isMagnetLabel(providerName)) continue
                val parsed = parseShareUrl(rawUrl)
                var platform = parsed.platform
                if (platform == "other" || platform == "direct") {
                    val normalized = normalizePlatform(provider)
                    if (normalized != "other") platform = normalized
                }
                val shareId = parsed.shareId.ifEmpty { parsed.url.ifEmpty { rawUrl } }
                val dedupKey = "$platform:$shareId"
                if (!seen.add(dedupKey)) continue
                val pwd = l.optString("code").trim().ifEmpty { parsed.pwd }
                val url = parsed.url.ifEmpty { rawUrl }
                links.add(
                    ResourceLink(
                        id = dedupKey,
                        platform = platform,
                        url = url,
                        shareId = shareId,
                        pwd = pwd,
                        status = "valid",
                        sources = listOf("99pan")
                    )
                )
                if (!platforms.contains(platform)) platforms.add(platform)
            }
            if (links.isEmpty()) continue
            val rawId = r.optString("id").trim().ifEmpty { title + links[0].url }
            val own = r.optBoolean("own", false)
            items.add(
                UnifiedResource(
                    id = "p_$rawId",
                    title = title,
                    category = r.optString("category").trim(),
                    size = r.optString("size").trim(),
                    updatedAt = r.optString("updated").trim(),
                    bestStatus = if (own) "valid" else "",
                    from99Pan = true,
                    platforms = platforms,
                    sources = listOf("99pan"),
                    links = links
                )
            )
        }
        return PageResult(items, false)
    }

    private data class ParsedShare(
        val platform: String = "other",
        val shareId: String = "",
        val url: String = "",
        val pwd: String = ""
    )

    private fun parseShareUrl(rawUrl: String): ParsedShare {
        val u = rawUrl.trim()
        if (u.isEmpty()) return ParsedShare()
        if (isMagnetUrl(u)) return ParsedShare()
        val pwd = rePwdParam.find(u)?.groupValues?.getOrNull(1).orEmpty()

        reQuark.find(u)?.let { m ->
            val id = m.groupValues[1]
            return ParsedShare("quark", id, "https://pan.quark.cn/s/$id", pwd)
        }
        reUC.find(u)?.let { m ->
            val id = m.groupValues[1]
            return ParsedShare("uc", id, "https://drive.uc.cn/s/$id", pwd)
        }
        reBaidu.find(u)?.let { m ->
            val id = m.groupValues[1].ifEmpty { m.groupValues[2] }
            return ParsedShare("baidu", id, "https://pan.baidu.com/s/1$id", pwd)
        }
        re139.find(u)?.let { m ->
            return ParsedShare("139", m.groupValues[1], u, pwd)
        }
        reAliyun.find(u)?.let { m ->
            val id = m.groupValues[1]
            return ParsedShare("aliyun", id, "https://www.alipan.com/s/$id", pwd)
        }
        re115.find(u)?.let { m ->
            val id = m.groupValues[1]
            return ParsedShare("115", id, "https://115.com/s/$id", pwd)
        }
        re123.find(u)?.let { m ->
            val id = m.groupValues[1]
            return ParsedShare("123", id, "https://www.123pan.com/s/$id", pwd)
        }
        reTianyi.find(u)?.let { m ->
            val id = m.groupValues[1]
            val cleanPwd = if (u.contains("/web/share?code=") && pwd == id) "" else pwd
            return ParsedShare("tianyi", id, "https://cloud.189.cn/t/$id", cleanPwd)
        }
        reXunlei.find(u)?.let { m ->
            val id = m.groupValues[1]
            return ParsedShare("xunlei", id, "https://pan.xunlei.com/s/$id", pwd)
        }
        rePikPak.find(u)?.let { m ->
            val id = m.groupValues[1]
            return ParsedShare("pikpak", id, "https://mypikpak.com/s/$id", pwd)
        }
        val lower = u.lowercase(Locale.ROOT)
        if (lower.startsWith("http://") || lower.startsWith("https://")) {
            return ParsedShare("direct", u, u, pwd)
        }
        return ParsedShare("other", u, u, pwd)
    }

    private fun normalizePlatform(value: String): String {
        return when (value.lowercase(Locale.ROOT).trim()) {
            "quark", "夸克", "夸克网盘" -> "quark"
            "baidu", "bd", "百度", "百度网盘" -> "baidu"
            "uc", "uc网盘" -> "uc"
            "139", "mobile", "caiyun", "移动", "移动云盘", "中国移动云盘", "和彩云" -> "139"
            "aliyun", "alipan", "ali", "阿里", "阿里云盘" -> "aliyun"
            "115", "115网盘" -> "115"
            "123", "123pan", "123云盘" -> "123"
            "tianyi", "189", "cloud189", "天翼", "天翼云盘" -> "tianyi"
            "xunlei", "xl", "迅雷", "迅雷云盘" -> "xunlei"
            "pikpak" -> "pikpak"
            "direct", "直链" -> "direct"
            else -> "other"
        }
    }

    private fun isMagnetUrl(raw: String): Boolean {
        return raw.trim().lowercase(Locale.ROOT).startsWith("magnet:")
    }

    private fun isMagnetLabel(label: String): Boolean {
        val s = label.trim().lowercase(Locale.ROOT)
        return s == "magnet" || s == "bt" || s.contains("磁力") || s.contains("btih")
    }
}
