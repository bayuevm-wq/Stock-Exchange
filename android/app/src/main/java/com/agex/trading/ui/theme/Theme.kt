package com.agex.trading.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

// Institutional Trading Palette
val DarkBg = Color(0xFF0B0E11)
val PanelBg = Color(0xFF1E222D)
val BorderColor = Color(0xFF2A2E39)
val TradingGreen = Color(0xFF00C076)
val TradingRed = Color(0xFFFF3B30)

private val DarkColorScheme = darkColorScheme(
    primary = TradingGreen,
    secondary = TradingRed,
    background = DarkBg,
    surface = PanelBg,
    onPrimary = Color.White,
    onSecondary = Color.White,
    onBackground = Color.White,
    onSurface = Color.White
)

private val LightColorScheme = lightColorScheme(
    primary = TradingGreen,
    secondary = TradingRed,
    background = Color(0xFFF3F4F6),
    surface = Color.White,
    onPrimary = Color.White,
    onSecondary = Color.White,
    onBackground = Color.Black,
    onSurface = Color.Black
)

@Composable
fun AGEXTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    content: @Composable () -> Unit
) {
    val colorScheme = if (darkTheme) DarkColorScheme else LightColorScheme

    MaterialTheme(
        colorScheme = colorScheme,
        content = content
    )
}
