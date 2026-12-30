package com.qidian.pansou

import android.app.Application
import android.content.Context
import android.os.Handler
import android.os.Looper
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

data class UpdateUiState(
    val visible: Boolean = false,
    val checking: Boolean = false,
    val versionLabel: String = "",
    val sizeBytes: Long = 0L,
    val downloading: Boolean = false,
    val progress: Int = 0,
    val ready: Boolean = false,
    val awaitingPermission: Boolean = false,
    val node: String = "",
    val error: String? = null
)

data class SearchUiState(
    val query: String = "",
    val backendReady: Boolean = true,
    val backendLoading: Boolean = false,
    val backendError: String? = null,
    val loading: Boolean = false,
    val status: String = "",
    val error: String? = null,
    val items: List<UnifiedResource> = emptyList(),
    val tookMs: Long = 0,
    val hasSearched: Boolean = false,
    val update: UpdateUiState = UpdateUiState(),
    val notice: String? = null
)

class SearchViewModel(application: Application) : AndroidViewModel(application) {
    private companion object {
        const val TAG = "QidianViewModel"
        const val PREFS = "qidian_updater"
        const val KEY_IGNORED = "ignored_update"
    }

    var uiState by mutableStateOf(SearchUiState())
        private set

    private var searchJob: Job? = null
    private var searchId = 0

    private var updateJob: Job? = null
    private var pendingUpdate: UpdateInfo? = null
    private var pendingFile: java.io.File? = null
    private val mainHandler = Handler(Looper.getMainLooper())

    @Volatile
    private var updateToken = 0

    init {
        checkUpdate(manual = false)
    }

    fun startBackend() {
        uiState = uiState.copy(backendReady = true, backendLoading = false, backendError = null)
    }

    fun onQueryChange(value: String) {
        uiState = uiState.copy(query = value)
    }

    fun clearQuery() {
        uiState = uiState.copy(query = "")
    }

    fun onNoticeShown() {
        if (uiState.notice != null) uiState = uiState.copy(notice = null)
    }

    // ---------- 自动更新 ----------

    fun checkUpdate(manual: Boolean = false) {
        if (uiState.update.checking || uiState.update.downloading) return
        if (uiState.update.ready && !manual) return
        val token = ++updateToken
        updateJob?.cancel()
        pendingUpdate = null
        pendingFile = null
        if (manual) {
            prefs().edit().remove(KEY_IGNORED).apply()
        }
        uiState = uiState.copy(
            update = UpdateUiState(visible = manual, checking = true),
            notice = null
        )

        updateJob = viewModelScope.launch {
            try {
                val info = withContext(Dispatchers.IO) {
                    AppUpdater.checkForUpdate(getApplication())
                }
                if (token != updateToken) return@launch
                if (info == null) {
                    uiState = uiState.copy(
                        update = UpdateUiState(),
                        notice = if (manual) "已是最新版本" else uiState.notice
                    )
                    return@launch
                }

                val ignoreKey = updateIgnoreKey(info)
                if (!manual && prefs().getString(KEY_IGNORED, null) == ignoreKey) {
                    uiState = uiState.copy(update = UpdateUiState())
                    return@launch
                }

                pendingUpdate = info
                val cached = withContext(Dispatchers.IO) {
                    AppUpdater.cachedUpdate(getApplication(), info)
                }
                if (token != updateToken) return@launch
                if (cached != null) {
                    pendingFile = cached
                    uiState = uiState.copy(
                        update = UpdateUiState(
                            visible = true,
                            versionLabel = info.versionLabel,
                            sizeBytes = info.size,
                            downloading = false,
                            progress = 100,
                            ready = true
                        )
                    )
                } else {
                    uiState = uiState.copy(
                        update = UpdateUiState(
                            visible = true,
                            versionLabel = info.versionLabel,
                            sizeBytes = info.size,
                            downloading = true,
                            progress = 0
                        )
                    )
                    startDownload(info, token)
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (token != updateToken) return@launch
                Log.e(TAG, "check update failed", e)
                uiState = uiState.copy(
                    update = UpdateUiState(),
                    notice = if (manual) "检查更新失败，请检查网络后重试" else uiState.notice
                )
            }
        }
    }

    private fun startDownload(info: UpdateInfo, token: Int) {
        uiState = uiState.copy(
            update = uiState.update.copy(
                visible = true,
                versionLabel = info.versionLabel,
                sizeBytes = info.size,
                downloading = true,
                progress = 0,
                ready = false,
                awaitingPermission = false,
                node = "",
                error = null
            )
        )
        updateJob = viewModelScope.launch {
            try {
                val result = withContext(Dispatchers.IO) {
                    AppUpdater.download(
                        context = getApplication(),
                        info = info,
                        isCancelled = { token != updateToken },
                        onNode = { node ->
                            mainHandler.post {
                                if (token == updateToken) {
                                    uiState = uiState.copy(
                                        update = uiState.update.copy(node = node)
                                    )
                                }
                            }
                        },
                        onProgress = { percent ->
                            mainHandler.post {
                                if (token == updateToken) {
                                    uiState = uiState.copy(
                                        update = uiState.update.copy(progress = percent)
                                    )
                                }
                            }
                        }
                    )
                }
                if (token != updateToken) return@launch
                pendingFile = result.file
                uiState = uiState.copy(
                    update = uiState.update.copy(
                        downloading = false,
                        progress = 100,
                        ready = true,
                        node = result.node,
                        error = null
                    )
                )
                Log.i(TAG, "update downloaded via ${result.node}")
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (token != updateToken) return@launch
                Log.e(TAG, "download update failed", e)
                uiState = uiState.copy(
                    update = uiState.update.copy(
                        downloading = false,
                        ready = false,
                        error = e.message ?: "更新下载失败，请检查网络后重试"
                    )
                )
            }
        }
    }

    fun retryUpdate() {
        val info = pendingUpdate ?: return
        if (uiState.update.downloading) return
        val token = ++updateToken
        startDownload(info, token)
    }

    fun dismissUpdate() {
        val info = pendingUpdate
        if (info != null) {
            prefs().edit().putString(KEY_IGNORED, updateIgnoreKey(info)).apply()
        }
        updateToken++
        updateJob?.cancel()
        pendingUpdate = null
        pendingFile = null
        uiState = uiState.copy(update = UpdateUiState())
    }

    fun installUpdate() {
        val file = pendingFile ?: return
        val app = getApplication<Application>()
        if (!AppUpdater.canInstall(app)) {
            uiState = uiState.copy(update = uiState.update.copy(awaitingPermission = true))
            runCatching { AppUpdater.openInstallPermission(app) }.onFailure {
                uiState = uiState.copy(
                    update = uiState.update.copy(
                        awaitingPermission = false,
                        error = "无法打开安装权限设置，请手动允许安装未知应用"
                    )
                )
            }
            return
        }
        runCatching { AppUpdater.installApk(app, file) }.onFailure { e ->
            Log.e(TAG, "launch installer failed", e)
            uiState = uiState.copy(
                update = uiState.update.copy(error = "无法启动安装程序，请重试")
            )
        }
    }

    fun onHostResume() {
        if (!uiState.update.awaitingPermission) return
        uiState = uiState.copy(update = uiState.update.copy(awaitingPermission = false))
        if (AppUpdater.canInstall(getApplication())) {
            installUpdate()
        }
    }

    private fun updateIgnoreKey(info: UpdateInfo): String =
        info.digest ?: "${info.size}:${info.assetName}"

    private fun prefs() = getApplication<Application>()
        .getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    // ---------- 搜索 ----------

    fun search() {
        val q = uiState.query.trim()
        if (q.isEmpty() || uiState.loading) return

        searchJob?.cancel()
        val id = ++searchId
        uiState = uiState.copy(
            loading = true,
            error = null,
            items = emptyList(),
            status = "正在搜索…",
            tookMs = 0,
            hasSearched = true
        )

        searchJob = viewModelScope.launch {
            try {
                val outcome = withContext(Dispatchers.IO) { SearchApi.search(q) }
                if (id != searchId) return@launch
                uiState = uiState.copy(
                    items = outcome.items,
                    loading = false,
                    status = "",
                    error = null,
                    tookMs = outcome.tookMs,
                    hasSearched = true
                )
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (id != searchId) return@launch
                Log.e(TAG, "search failed", e)
                val raw = e.message.orEmpty()
                val friendly = when {
                    raw.contains("超时") || raw.contains("太频繁") ||
                        raw.contains("搜索词") || raw.contains("网络") ||
                        raw.contains("搜索服务") || raw.contains("搜索失败") -> raw
                    else -> "搜索失败，请检查网络后重试"
                }
                uiState = uiState.copy(
                    loading = false,
                    status = "",
                    error = friendly
                )
            }
        }
    }

    fun cancelSearch() {
        searchId++
        searchJob?.cancel()
        searchJob = null
        uiState = uiState.copy(loading = false, status = "")
    }

    override fun onCleared() {
        searchJob?.cancel()
        updateToken++
        updateJob?.cancel()
        super.onCleared()
    }
}
