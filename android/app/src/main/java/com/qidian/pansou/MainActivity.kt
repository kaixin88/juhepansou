package com.qidian.pansou

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.lifecycle.viewmodel.compose.viewModel

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(android.graphics.Color.TRANSPARENT)
        )
        setContent {
            QidianTheme {
                val vm: SearchViewModel = viewModel()
                SearchScreen(
                    state = vm.uiState,
                    onQueryChange = vm::onQueryChange,
                    onSearch = vm::search,
                    onClear = vm::clearQuery,
                    onCancel = vm::cancelSearch,
                    onRetryBackend = vm::startBackend,
                    onCheckUpdate = { vm.checkUpdate(manual = true) },
                    onInstallUpdate = vm::installUpdate,
                    onRetryUpdate = vm::retryUpdate,
                    onDismissUpdate = vm::dismissUpdate,
                    onNoticeShown = vm::onNoticeShown,
                    onHostResume = vm::onHostResume
                )
            }
        }
    }
}
