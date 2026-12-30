package com.qidian.pansou

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

private val LightColors = lightColorScheme(
    primary = Color(0xFF4F46E5),
    onPrimary = Color.White,
    primaryContainer = Color(0xFFE0E7FF),
    onPrimaryContainer = Color(0xFF312E81),
    secondary = Color(0xFF0891B2),
    onSecondary = Color.White,
    secondaryContainer = Color(0xFFCFFAFE),
    onSecondaryContainer = Color(0xFF164E63),
    background = Color(0xFFF5F6FB),
    onBackground = Color(0xFF111827),
    surface = Color.White,
    onSurface = Color(0xFF111827),
    surfaceVariant = Color(0xFFF1F2F8),
    onSurfaceVariant = Color(0xFF6B7280),
    outline = Color(0xFFE2E5EF),
    error = Color(0xFFDC2626),
    errorContainer = Color(0xFFFEE2E2),
    onErrorContainer = Color(0xFF991B1B)
)

private val DarkColors = darkColorScheme(
    primary = Color(0xFF8B8CF8),
    onPrimary = Color(0xFF11113A),
    primaryContainer = Color(0xFF2E2A6B),
    onPrimaryContainer = Color(0xFFE0E7FF),
    secondary = Color(0xFF22D3EE),
    onSecondary = Color(0xFF083344),
    background = Color(0xFF0B1020),
    onBackground = Color(0xFFF1F5F9),
    surface = Color(0xFF141A2E),
    onSurface = Color(0xFFF1F5F9),
    surfaceVariant = Color(0xFF1E2640),
    onSurfaceVariant = Color(0xFFA7B0C4),
    outline = Color(0xFF2A3350),
    error = Color(0xFFF87171),
    errorContainer = Color(0xFF3B1515),
    onErrorContainer = Color(0xFFFECACA)
)

@Composable
fun QidianTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = if (isSystemInDarkTheme()) DarkColors else LightColors,
        content = content
    )
}
