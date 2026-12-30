package com.qidian.pansou

import android.app.Application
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
    val hasSearched: Boolean = false
)

class SearchViewModel(application: Application) : AndroidViewModel(application) {
    private companion object {
        const val TAG = "QidianViewModel"
    }

    var uiState by mutableStateOf(SearchUiState())
        private set

    private var searchJob: Job? = null
    private var searchId = 0

    fun startBackend() {
        uiState = uiState.copy(backendReady = true, backendLoading = false, backendError = null)
    }

    fun onQueryChange(value: String) {
        uiState = uiState.copy(query = value)
    }

    fun clearQuery() {
        uiState = uiState.copy(query = "")
    }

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
        super.onCleared()
    }
}
