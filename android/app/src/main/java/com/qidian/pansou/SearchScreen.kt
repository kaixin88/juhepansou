package com.qidian.pansou

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.annotation.DrawableRes
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner

private val BrandIndigo = Color(0xFF4F46E5)
private val BrandIndigoDark = Color(0xFF4338CA)
private val BrandCyan = Color(0xFF0EA5E9)

@Composable
fun SearchScreen(
    state: SearchUiState,
    onQueryChange: (String) -> Unit,
    onSearch: () -> Unit,
    onClear: () -> Unit,
    onCancel: () -> Unit,
    onRetryBackend: () -> Unit,
    onCheckUpdate: () -> Unit,
    onInstallUpdate: () -> Unit,
    onRetryUpdate: () -> Unit,
    onDismissUpdate: () -> Unit,
    onNoticeShown: () -> Unit,
    onHostResume: () -> Unit
) {
    val context = LocalContext.current
    val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    val lifecycleOwner = LocalLifecycleOwner.current

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) onHostResume()
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    LaunchedEffect(state.notice) {
        val notice = state.notice
        if (notice != null) {
            Toast.makeText(context, notice, Toast.LENGTH_SHORT).show()
            onNoticeShown()
        }
    }

    fun openUrl(url: String) {
        runCatching {
            context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)))
        }.onFailure {
            Toast.makeText(context, "无法打开链接", Toast.LENGTH_SHORT).show()
        }
    }

    fun copyLink(link: ResourceLink) {
        val target = withPasscode(link)
        val text = if (target == link.url && link.pwd.isNotBlank()) {
            "${link.url}\n提取码：${link.pwd}"
        } else {
            target
        }
        clipboard.setPrimaryClip(ClipData.newPlainText("qidian-link", text))
        Toast.makeText(context, "链接已复制", Toast.LENGTH_SHORT).show()
    }

    fun openLink(link: ResourceLink) {
        openUrl(withPasscode(link))
    }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
        contentPadding = PaddingValues(bottom = 20.dp)
    ) {
        item("header") {
            SearchHeader(
                state = state,
                onQueryChange = onQueryChange,
                onSearch = onSearch,
                onClear = onClear,
                onCancel = onCancel,
                onCheckUpdate = onCheckUpdate
            )
        }

        if (state.update.visible) {
            item("update") {
                UpdateCard(
                    update = state.update,
                    onInstall = onInstallUpdate,
                    onRetry = onRetryUpdate,
                    onDismiss = onDismissUpdate
                )
            }
        }

        if (state.backendError != null) {
            item("backend-error") {
                NoticeCard(
                    title = "搜索服务启动失败",
                    message = state.backendError,
                    actionText = "重试",
                    onAction = onRetryBackend
                )
            }
        } else if (!state.backendReady) {
            item("backend-loading") {
                LoadingCard("正在启动搜索服务…")
            }
        } else {
            if (!state.hasSearched && state.query.isBlank()) {
                item("hero") {
                    HeroEmptyState(onPick = { word ->
                        onQueryChange(word)
                        onSearch()
                    })
                }
            }

            if (state.loading) {
                item("status") {
                    LoadingCard(state.status.ifBlank { "正在搜索…" })
                }
            }

            if (state.error != null) {
                item("error") {
                    NoticeCard(
                        title = "搜索失败",
                        message = state.error,
                        actionText = "重新搜索",
                        onAction = onSearch
                    )
                }
            }

            if (state.items.isNotEmpty()) {
                item("summary") {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 20.dp, end = 20.dp, top = 16.dp, bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text(
                            text = "共 ${state.items.size} 条结果",
                            color = MaterialTheme.colorScheme.onBackground,
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold
                        )
                        if (state.tookMs > 0) {
                            Spacer(Modifier.width(8.dp))
                            Surface(
                                shape = RoundedCornerShape(50),
                                color = MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.65f)
                            ) {
                                Text(
                                    text = "${String.format("%.1f", state.tookMs / 1000.0)}s",
                                    color = BrandIndigo,
                                    fontSize = 10.sp,
                                    fontWeight = FontWeight.Medium,
                                    modifier = Modifier.padding(horizontal = 7.dp, vertical = 2.dp)
                                )
                            }
                        }
                    }
                }
                itemsIndexed(
                    items = state.items,
                    key = { index, item -> "${item.id.ifEmpty { item.title }}_$index" }
                ) { _, item ->
                    ResultCard(item = item, onOpen = ::openLink, onCopy = ::copyLink)
                }
            } else if (state.hasSearched && !state.loading && state.error == null) {
                item("empty-result") {
                    EmptyResultState()
                }
            }
        }

        item("footer-space") {
            Spacer(Modifier.height(10.dp).navigationBarsPadding())
        }
    }
}

@Composable
private fun SearchHeader(
    state: SearchUiState,
    onQueryChange: (String) -> Unit,
    onSearch: () -> Unit,
    onClear: () -> Unit,
    onCancel: () -> Unit,
    onCheckUpdate: () -> Unit
) {
    val focusManager = LocalFocusManager.current
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(bottomStart = 28.dp, bottomEnd = 28.dp))
            .background(
                Brush.linearGradient(
                    colors = listOf(BrandIndigoDark, BrandIndigo, BrandCyan)
                )
            )
            .statusBarsPadding()
            .padding(start = 18.dp, end = 18.dp, top = 12.dp, bottom = 18.dp)
    ) {
        Column {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Image(
                    painter = painterResource(R.mipmap.ic_launcher),
                    contentDescription = null,
                    modifier = Modifier
                        .size(42.dp)
                        .clip(CircleShape)
                )
                Spacer(Modifier.width(10.dp))
                Column(Modifier.weight(1f)) {
                    Text(
                        text = "起点聚合网盘搜索",
                        color = Color.White,
                        fontSize = 20.sp,
                        fontWeight = FontWeight.Bold,
                        letterSpacing = 0.2.sp
                    )
                    Text(
                        text = "简单搜索，快速找到想要的资源",
                        color = Color.White.copy(alpha = 0.80f),
                        fontSize = 11.sp
                    )
                }
                Spacer(Modifier.width(6.dp))
                val updateBusy = state.update.checking || state.update.downloading || state.update.ready
                Surface(
                    onClick = onCheckUpdate,
                    enabled = !updateBusy,
                    shape = RoundedCornerShape(50),
                    color = Color.White.copy(alpha = if (updateBusy) 0.10f else 0.20f)
                ) {
                    Text(
                        text = if (state.update.checking) "检查中" else "检查更新",
                        color = Color.White.copy(alpha = if (updateBusy) 0.65f else 1f),
                        fontSize = 10.5.sp,
                        fontWeight = FontWeight.Medium,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp)
                    )
                }
            }

            Spacer(Modifier.height(14.dp))

            Surface(
                shape = RoundedCornerShape(20.dp),
                color = Color.White,
                shadowElevation = 8.dp,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(54.dp)
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(start = 15.dp, end = 6.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Icon(
                        painter = painterResource(R.drawable.ic_search),
                        contentDescription = null,
                        tint = BrandIndigo,
                        modifier = Modifier.size(20.dp)
                    )
                    BasicTextField(
                        value = state.query,
                        onValueChange = onQueryChange,
                        singleLine = true,
                        textStyle = TextStyle(
                            color = Color(0xFF111827),
                            fontSize = 15.sp,
                            fontWeight = FontWeight.Medium
                        ),
                        cursorBrush = SolidColor(BrandIndigo),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                        keyboardActions = KeyboardActions(onSearch = {
                            focusManager.clearFocus()
                            onSearch()
                        }),
                        modifier = Modifier
                            .weight(1f)
                            .padding(horizontal = 10.dp, vertical = 10.dp),
                        decorationBox = { inner ->
                            Box(contentAlignment = Alignment.CenterStart) {
                                if (state.query.isEmpty()) {
                                    Text(
                                        text = "搜索电影、剧集、学习资料、软件…",
                                        color = Color(0xFFA0A7B5),
                                        fontSize = 14.sp,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis
                                    )
                                }
                                inner()
                            }
                        }
                    )
                    if (state.query.isNotEmpty()) {
                        IconButton(
                            onClick = onClear,
                            modifier = Modifier.size(34.dp)
                        ) {
                            Icon(
                                painter = painterResource(R.drawable.ic_close),
                                contentDescription = "清空",
                                tint = Color(0xFFA0A7B5),
                                modifier = Modifier.size(17.dp)
                            )
                        }
                    }
                    if (state.loading) {
                        IconButton(
                            onClick = onCancel,
                            modifier = Modifier
                                .size(42.dp)
                                .clip(CircleShape)
                                .background(Color(0xFFEEF2FF))
                        ) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(17.dp),
                                strokeWidth = 2.dp,
                                color = BrandIndigo
                            )
                        }
                    } else {
                        val enabled = state.query.isNotBlank() && state.backendReady
                        Box(
                            modifier = Modifier
                                .size(42.dp)
                                .clip(CircleShape)
                                .background(
                                    if (enabled) {
                                        Brush.linearGradient(listOf(BrandIndigo, Color(0xFF6366F1)))
                                    } else {
                                        SolidColor(Color(0xFFE8EAF1))
                                    }
                                )
                                .clickable(enabled = enabled) {
                                    focusManager.clearFocus()
                                    onSearch()
                                },
                            contentAlignment = Alignment.Center
                        ) {
                            Icon(
                                painter = painterResource(R.drawable.ic_search),
                                contentDescription = "搜索",
                                tint = if (enabled) Color.White else Color(0xFFB6BDCB),
                                modifier = Modifier.size(19.dp)
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun HeroEmptyState(onPick: (String) -> Unit) {
    val rows = listOf(
        listOf("流浪地球", "三体", "Python教程"),
        listOf("考研英语", "PS教程", "老友记")
    )
    Box(
        modifier = Modifier
            .padding(horizontal = 16.dp, vertical = 18.dp)
            .fillMaxWidth()
            .clip(RoundedCornerShape(24.dp))
            .background(
                Brush.verticalGradient(
                    colors = listOf(Color(0xFFEEF2FF), Color(0xFFF1F9FF))
                )
            )
            .border(1.dp, Color(0xFFE3E9FF), RoundedCornerShape(24.dp))
            .padding(start = 20.dp, end = 20.dp, top = 22.dp, bottom = 20.dp)
    ) {
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            Box(
                modifier = Modifier
                    .size(60.dp)
                    .clip(CircleShape)
                    .background(Brush.linearGradient(listOf(BrandIndigo, BrandCyan))),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    painter = painterResource(R.drawable.ic_cloud),
                    contentDescription = null,
                    tint = Color.White,
                    modifier = Modifier.size(30.dp)
                )
            }
            Spacer(Modifier.height(12.dp))
            Text(
                text = "想找点什么？",
                color = Color(0xFF111827),
                fontSize = 18.sp,
                fontWeight = FontWeight.Bold
            )
            Spacer(Modifier.height(4.dp))
            Text(
                text = "输入关键词，快速找到你想要的资源",
                color = Color(0xFF6B7280),
                fontSize = 12.sp,
                textAlign = TextAlign.Center
            )
            Spacer(Modifier.height(18.dp))
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = "大家都在搜",
                    color = Color(0xFF4B5563),
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold
                )
                Spacer(Modifier.width(8.dp))
                Box(
                    modifier = Modifier
                        .height(1.dp)
                        .weight(1f)
                        .background(Color(0xFFDDE4F5))
                )
            }
            Spacer(Modifier.height(10.dp))
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                rows.forEach { row ->
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp)
                    ) {
                        row.forEach { word ->
                            Surface(
                                onClick = { onPick(word) },
                                shape = RoundedCornerShape(12.dp),
                                color = Color.White,
                                shadowElevation = 1.dp,
                                modifier = Modifier
                                    .weight(1f)
                                    .height(40.dp)
                            ) {
                                Box(contentAlignment = Alignment.Center) {
                                    Text(
                                        text = word,
                                        color = Color(0xFF1F2937),
                                        fontSize = 12.sp,
                                        fontWeight = FontWeight.Medium,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.padding(horizontal = 6.dp)
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun LoadingCard(text: String) {
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 10.dp)
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 11.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            CircularProgressIndicator(
                modifier = Modifier.size(16.dp),
                strokeWidth = 2.dp,
                color = BrandIndigo
            )
            Spacer(Modifier.width(10.dp))
            Text(
                text = text,
                color = MaterialTheme.colorScheme.onSurface,
                fontSize = 12.5.sp,
                fontWeight = FontWeight.Medium
            )
        }
    }
}

@Composable
private fun UpdateCard(
    update: UpdateUiState,
    onInstall: () -> Unit,
    onRetry: () -> Unit,
    onDismiss: () -> Unit
) {
    val hasError = update.error != null
    val title = when {
        hasError -> "更新下载失败"
        update.ready -> "新版本 ${update.versionLabel} 已就绪".trim()
        update.versionLabel.isNotBlank() -> "发现新版本 ${update.versionLabel}"
        else -> "发现新版本"
    }
    val subtitle = when {
        hasError -> update.error.orEmpty()
        update.ready -> "安装包已下载完成，点击安装即可升级"
        update.awaitingPermission -> "请在系统设置中允许安装未知应用，返回后继续"
        update.progress <= 0 -> "正在测速并选择最快下载节点…"
        else -> "正在下载更新 ${update.progress}%"
    }
    Surface(
        shape = RoundedCornerShape(18.dp),
        color = Color(0xFFF0F7FF),
        border = BorderStroke(1.dp, Color(0xFFBFDBFE)),
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 10.dp)
    ) {
        Column(modifier = Modifier.padding(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(
                    modifier = Modifier
                        .size(36.dp)
                        .clip(CircleShape)
                        .background(Brush.linearGradient(listOf(BrandIndigo, BrandCyan))),
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        painter = painterResource(R.drawable.ic_update),
                        contentDescription = null,
                        tint = Color.White,
                        modifier = Modifier.size(19.dp)
                    )
                }
                Spacer(Modifier.width(10.dp))
                Column(Modifier.weight(1f)) {
                    Text(
                        text = title,
                        color = Color(0xFF111827),
                        fontSize = 13.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = subtitle,
                        color = if (hasError) Color(0xFFB91C1C) else Color(0xFF64748B),
                        fontSize = 11.sp,
                        lineHeight = 15.sp,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis
                    )
                }
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(30.dp)
                ) {
                    Icon(
                        painter = painterResource(R.drawable.ic_close),
                        contentDescription = "忽略此版本",
                        tint = Color(0xFF94A3B8),
                        modifier = Modifier.size(15.dp)
                    )
                }
            }

            if (update.downloading) {
                Spacer(Modifier.height(10.dp))
                val fraction = (update.progress.coerceIn(0, 100)) / 100f
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(5.dp)
                        .clip(RoundedCornerShape(50))
                        .background(Color(0xFFDBEAFE))
                ) {
                    if (fraction > 0f) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth(fraction)
                                .fillMaxHeight()
                                .clip(RoundedCornerShape(50))
                                .background(Brush.horizontalGradient(listOf(BrandIndigo, BrandCyan)))
                        )
                    }
                }
            }

            if (hasError) {
                Spacer(Modifier.height(10.dp))
                Surface(
                    onClick = onRetry,
                    shape = RoundedCornerShape(10.dp),
                    color = BrandIndigo
                ) {
                    Text(
                        text = "重试",
                        color = Color.White,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 7.dp)
                    )
                }
            } else if (update.ready) {
                Spacer(Modifier.height(10.dp))
                Surface(
                    onClick = onInstall,
                    enabled = !update.awaitingPermission,
                    shape = RoundedCornerShape(11.dp),
                    color = BrandIndigo,
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(38.dp)
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        Text(
                            text = if (update.awaitingPermission) "等待授权…" else "立即安装",
                            color = Color.White,
                            fontSize = 12.5.sp,
                            fontWeight = FontWeight.SemiBold
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun NoticeCard(title: String, message: String, actionText: String, onAction: () -> Unit) {
    Surface(
        shape = RoundedCornerShape(16.dp),
        color = MaterialTheme.colorScheme.errorContainer,
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 10.dp)
    ) {
        Row(
            modifier = Modifier.padding(14.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Icon(
                painter = painterResource(R.drawable.ic_warning),
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onErrorContainer,
                modifier = Modifier.size(21.dp)
            )
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    text = title,
                    color = MaterialTheme.colorScheme.onErrorContainer,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.SemiBold
                )
                Text(
                    text = message,
                    color = MaterialTheme.colorScheme.onErrorContainer.copy(alpha = 0.85f),
                    fontSize = 11.sp,
                    maxLines = 4,
                    overflow = TextOverflow.Ellipsis
                )
            }
            Surface(
                onClick = onAction,
                shape = RoundedCornerShape(10.dp),
                color = MaterialTheme.colorScheme.onErrorContainer.copy(alpha = 0.10f)
            ) {
                Text(
                    text = actionText,
                    color = MaterialTheme.colorScheme.onErrorContainer,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp)
                )
            }
        }
    }
}

@Composable
private fun EmptyResultState() {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 32.dp, vertical = 56.dp),
        horizontalAlignment = Alignment.CenterHorizontally
    ) {
        Box(
            modifier = Modifier
                .size(58.dp)
                .clip(CircleShape)
                .background(MaterialTheme.colorScheme.surfaceVariant),
            contentAlignment = Alignment.Center
        ) {
            Icon(
                painter = painterResource(R.drawable.ic_search),
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.65f),
                modifier = Modifier.size(27.dp)
            )
        }
        Spacer(Modifier.height(14.dp))
        Text(
            text = "没有找到相关资源",
            color = MaterialTheme.colorScheme.onBackground,
            fontSize = 15.sp,
            fontWeight = FontWeight.SemiBold
        )
        Spacer(Modifier.height(4.dp))
        Text(
            text = "换个关键词再试试",
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            fontSize = 12.sp
        )
    }
}

@Composable
private fun ResultCard(
    item: UnifiedResource,
    onOpen: (ResourceLink) -> Unit,
    onCopy: (ResourceLink) -> Unit
) {
    Surface(
        shape = RoundedCornerShape(18.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline.copy(alpha = 0.75f)),
        shadowElevation = 1.dp,
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 5.dp)
    ) {
        Column(modifier = Modifier.padding(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Row(
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.weight(1f)
                ) {
                    if (item.category.isNotBlank()) {
                        TagChip(item.category, Color(0xFF0E7490), Color(0xFFE0F2FE))
                    }
                    if (item.size.isNotBlank()) {
                        TagChip(item.size, Color(0xFF64748B), Color(0xFFF1F5F9))
                    }
                    item.links
                        .map { platformInfo(it.platform) }
                        .distinct()
                        .forEach { (label, color) -> PlatformBadge(label, color) }
                }
                if (item.bestStatus.equals("valid", true) || item.bestStatus.equals("ok", true)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Box(
                            modifier = Modifier
                                .size(5.dp)
                                .clip(CircleShape)
                                .background(Color(0xFF10B981))
                        )
                        Spacer(Modifier.width(4.dp))
                        Text(
                            text = "可用",
                            color = Color(0xFF059669),
                            fontSize = 10.sp,
                            fontWeight = FontWeight.Medium
                        )
                    }
                }
            }

            Spacer(Modifier.height(7.dp))

            Text(
                text = item.title.ifBlank { "未命名资源" },
                color = MaterialTheme.colorScheme.onSurface,
                fontSize = 15.sp,
                fontWeight = FontWeight.SemiBold,
                lineHeight = 21.sp,
                maxLines = 3,
                overflow = TextOverflow.Ellipsis
            )

            if (item.links.isNotEmpty()) {
                Spacer(Modifier.height(10.dp))
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    item.links.forEach { link ->
                        LinkBox(link = link, onOpen = onOpen, onCopy = onCopy)
                    }
                }
            }
        }
    }
}

@Composable
private fun LinkBox(
    link: ResourceLink,
    onOpen: (ResourceLink) -> Unit,
    onCopy: (ResourceLink) -> Unit
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f))
            .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        if (link.pwd.isNotBlank()) {
            Surface(
                shape = RoundedCornerShape(6.dp),
                color = Color(0xFFFFF3E0)
            ) {
                Text(
                    text = "提取码 ${link.pwd}",
                    color = Color(0xFFB45309),
                    fontSize = 10.5.sp,
                    fontWeight = FontWeight.Medium,
                    fontFamily = FontFamily.Monospace,
                    modifier = Modifier.padding(horizontal = 7.dp, vertical = 5.dp)
                )
            }
        }
        Row(
            modifier = Modifier.weight(1f),
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            LinkActionButton(
                text = "复制链接",
                icon = R.drawable.ic_content_copy,
                filled = false,
                onClick = { onCopy(link) },
                modifier = Modifier.weight(1f)
            )
            LinkActionButton(
                text = "打开",
                icon = R.drawable.ic_open_in_new,
                filled = true,
                onClick = { onOpen(link) },
                modifier = Modifier.weight(1f)
            )
        }
    }
}

@Composable
private fun LinkActionButton(
    text: String,
    @DrawableRes icon: Int,
    filled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier
) {
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(11.dp),
        color = if (filled) BrandIndigo else MaterialTheme.colorScheme.surface,
        border = if (filled) null else BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
        modifier = modifier.height(36.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxSize(),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically
        ) {
            Icon(
                painter = painterResource(icon),
                contentDescription = null,
                tint = if (filled) Color.White else Color(0xFF4B5563),
                modifier = Modifier.size(14.dp)
            )
            Spacer(Modifier.width(4.dp))
            Text(
                text = text,
                color = if (filled) Color.White else Color(0xFF374151),
                fontSize = 12.sp,
                fontWeight = FontWeight.Medium
            )
        }
    }
}

@Composable
private fun TagChip(text: String, color: Color, background: Color) {
    Surface(
        shape = RoundedCornerShape(6.dp),
        color = background
    ) {
        Text(
            text = text,
            color = color,
            fontSize = 10.sp,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(horizontal = 7.dp, vertical = 3.dp)
        )
    }
}

@Composable
private fun PlatformBadge(text: String, color: Color) {
    Surface(
        shape = RoundedCornerShape(6.dp),
        color = color.copy(alpha = 0.12f)
    ) {
        Text(
            text = text,
            color = color,
            fontSize = 10.5.sp,
            fontWeight = FontWeight.Bold,
            modifier = Modifier.padding(horizontal = 7.dp, vertical = 3.dp)
        )
    }
}

private fun withPasscode(link: ResourceLink): String {
    val raw = link.url.trim()
    val code = link.pwd.trim()
    if (raw.isEmpty() || code.isEmpty()) return raw
    val platform = link.platform.lowercase()
    val known = setOf("quark", "baidu", "uc", "139", "aliyun", "115", "123", "tianyi", "xunlei", "pikpak")
    if (platform !in known) return raw
    return try {
        val uri = Uri.parse(raw)
        if (uri.getQueryParameter("pwd") != null ||
            uri.getQueryParameter("password") != null ||
            uri.getQueryParameter("code") != null
        ) {
            return raw
        }
        val key = if (platform == "115") "password" else "pwd"
        uri.buildUpon().appendQueryParameter(key, code).build().toString()
    } catch (_: Exception) {
        raw
    }
}

private fun platformInfo(id: String): Pair<String, Color> {
    return when (id.lowercase()) {
        "quark" -> "夸克" to Color(0xFF0284C7)
        "baidu" -> "百度" to Color(0xFF2563EB)
        "uc" -> "UC" to Color(0xFFF97316)
        "139" -> "移动" to Color(0xFF059669)
        "aliyun" -> "阿里" to Color(0xFF7C3AED)
        "115" -> "115" to Color(0xFF0891B2)
        "123" -> "123" to Color(0xFFE11D48)
        "tianyi" -> "天翼" to Color(0xFFDC2626)
        "xunlei" -> "迅雷" to Color(0xFF4F46E5)
        "pikpak" -> "PikPak" to Color(0xFF0D9488)
        "direct" -> "直链" to Color(0xFF475569)
        else -> (if (id.isBlank()) "其他" else id.uppercase()) to Color(0xFF64748B)
    }
}
