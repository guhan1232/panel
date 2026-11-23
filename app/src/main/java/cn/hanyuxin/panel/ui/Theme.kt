// Theme.kt —— 华夏银行鎏金设计体系：白卡 + 金色主色 + 克制语义色；深色跟随系统。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp

private val LightScheme = lightColorScheme(
    primary = Color(0xFFB8863B),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFF7EBD3),
    onPrimaryContainer = Color(0xFF5A4418),
    secondary = Color(0xFF8A7A5C),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFF0EEE8),
    onSecondaryContainer = Color(0xFF4E4638),
    tertiary = Color(0xFF2A4A66),
    tertiaryContainer = Color(0xFFE4F0F8),
    background = Color(0xFFF7F6F2),
    onBackground = Color(0xFF20211F),
    surface = Color(0xFFFFFFFF),
    onSurface = Color(0xFF20211F),
    surfaceVariant = Color(0xFFF0EEE8),
    onSurfaceVariant = Color(0xFF7B7568),
    error = Color(0xFFC63B42),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFFBE9E7),
    onErrorContainer = Color(0xFF7F1D1D),
    outline = Color(0xFFE6E1D5),
)

private val DarkScheme = darkColorScheme(
    primary = Color(0xFFD9BC6E),
    onPrimary = Color(0xFF2A2005),
    primaryContainer = Color(0xFF3E3116),
    onPrimaryContainer = Color(0xFFF7EBD3),
    secondary = Color(0xFFFF8A4C),
    onSecondary = Color(0xFF2A1205),
    tertiary = Color(0xFFB4CFE3),
    tertiaryContainer = Color(0xFF243845),
    background = Color(0xFF171410),
    onBackground = Color(0xFFE8E4DC),
    surface = Color(0xFF201C15),
    onSurface = Color(0xFFE8E4DC),
    surfaceVariant = Color(0xFF2B261D),
    onSurfaceVariant = Color(0xFFA89F8D),
    error = Color(0xFFF87171),
    onError = Color(0xFF2B0B0B),
    errorContainer = Color(0xFF441414),
    onErrorContainer = Color(0xFFFBE9E7),
    outline = Color(0xFF3E3729),
)

// 银行 APP 字阶：更克制的层级（标题 20 / 行标题 16 / 正文 13 / 标签 11）。
private val BankTypography = Typography(
    titleLarge = TextStyle(fontSize = 20.sp, lineHeight = 26.sp, fontWeight = FontWeight.Bold, fontFamily = FontFamily.Default),
    titleMedium = TextStyle(fontSize = 16.sp, lineHeight = 22.sp, fontWeight = FontWeight.SemiBold, fontFamily = FontFamily.Default),
    bodyLarge = TextStyle(fontSize = 16.sp, lineHeight = 24.sp, fontFamily = FontFamily.Default),
    bodyMedium = TextStyle(fontSize = 13.sp, lineHeight = 19.sp, fontFamily = FontFamily.Default),
    bodySmall = TextStyle(fontSize = 12.sp, lineHeight = 17.sp, fontFamily = FontFamily.Default),
    labelLarge = TextStyle(fontSize = 12.sp, lineHeight = 16.sp, fontWeight = FontWeight.SemiBold, fontFamily = FontFamily.Default),
    labelMedium = TextStyle(fontSize = 11.sp, lineHeight = 15.sp, fontWeight = FontWeight.Medium, fontFamily = FontFamily.Default),
    labelSmall = TextStyle(fontSize = 10.sp, lineHeight = 13.sp, fontWeight = FontWeight.Medium, fontFamily = FontFamily.Default),
)

/** 语义色（命名保留，便于旧引用复用）。 */
object AppColors {
    val Teal = Color(0xFFB8863B)
    val Blue = Color(0xFF2A4A66)
    val Sky = Color(0xFF2A4A66)
    val Violet = Color(0xFFB8863B)
    val Amber = Color(0xFFB45309)
    val Emerald = Color(0xFF2E7D32)
    val Rose = Color(0xFFC63B42)
    val Indigo = Color(0xFF2A4A66)
    val Slate = Color(0xFF7B7568)
    val Green = Color(0xFF2E7D32)
    val Gold = Color(0xFFB8863B)
    val AccentOrange = Color(0xFFB8863B)
}

val BrandBlue = Color(0xFFB8863B)
val BrandBlueDeep = Color(0xFF96742F)
val BrandGold = Color(0xFFB8863B)
val OkGreen = Color(0xFF2E7D32)
val WarnAmber = Color(0xFFB45309)
val InfoSky = Color(0xFF2A4A66)
val DangerRed = Color(0xFFC63B42)
val IdleGray = Color(0xFF7B7568)
val ChartBlue = Color(0xFF2A4A66)
val ChartOrange = Color(0xFFB45309)
val AccentOrange = Color(0xFFB8863B)

@Composable
fun AppTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = if (isSystemInDarkTheme()) DarkScheme else LightScheme,
        typography = BankTypography,
        content = content,
    )
}
