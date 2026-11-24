// Theme.kt —— 工行轻简风设计体系：红主色 + 青绿辅色 + 暖米白底 + 白卡；
// 践行轻简精柔理念，深色跟随系统。旧语义色名保留作别名，便于存量引用。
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

// ---- 品牌基准色 ----
/** 工行红（主品牌色）。 */
val IcbcRed = Color(0xFFC7000B)
/** 深红（渐变深端 / 按压态）。 */
val IcbcRedDeep = Color(0xFF9E000A)
/** 青绿（头部渐变 / 辅助强调）。 */
val HeroTeal = Color(0xFF0E5A4D)
/** 青绿浅端。 */
val HeroTealLight = Color(0xFF1E7A66)

private val LightScheme = lightColorScheme(
    primary = IcbcRed,
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFFAE3E3),
    onPrimaryContainer = Color(0xFF6E0A0E),
    secondary = HeroTeal,
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFE1F0EC),
    onSecondaryContainer = Color(0xFF0B3B33),
    tertiary = Color(0xFF2A4A66),
    tertiaryContainer = Color(0xFFE4F0F8),
    background = Color(0xFFF6F4F0),
    onBackground = Color(0xFF22211E),
    surface = Color(0xFFFFFFFF),
    onSurface = Color(0xFF22211E),
    surfaceVariant = Color(0xFFF1EEE8),
    onSurfaceVariant = Color(0xFF7C766A),
    error = Color(0xFFC7000B),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFFAE3E3),
    onErrorContainer = Color(0xFF6E0A0E),
    outline = Color(0xFFE9E4DB),
)

private val DarkScheme = darkColorScheme(
    primary = Color(0xFFE8555B),
    onPrimary = Color(0xFF2B0507),
    primaryContainer = Color(0xFF581014),
    onPrimaryContainer = Color(0xFFFBD9D9),
    secondary = Color(0xFF6FBFA9),
    onSecondary = Color(0xFF08251F),
    tertiary = Color(0xFFB4CFE3),
    tertiaryContainer = Color(0xFF243845),
    background = Color(0xFF151412),
    onBackground = Color(0xFFE9E6DF),
    surface = Color(0xFF1F1D19),
    onSurface = Color(0xFFE9E6DF),
    surfaceVariant = Color(0xFF2B2822),
    onSurfaceVariant = Color(0xFFA8A190),
    error = Color(0xFFF27176),
    onError = Color(0xFF2B0507),
    errorContainer = Color(0xFF581014),
    onErrorContainer = Color(0xFFFBD9D9),
    outline = Color(0xFF3D392F),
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

/** 语义色（命名保留，便于旧引用复用；全部映射到工行轻简风新色板）。 */
object AppColors {
    val Teal = IcbcRed
    val Blue = HeroTeal
    val Sky = HeroTeal
    val Violet = IcbcRed
    val Amber = Color(0xFFB45309)
    val Emerald = Color(0xFF2E7D32)
    val Rose = IcbcRed
    val Indigo = HeroTeal
    val Slate = Color(0xFF7C766A)
    val Green = Color(0xFF2E7D32)
    val Gold = IcbcRed
    val AccentOrange = IcbcRed
}

// 旧命名别名 → 新色板
val BrandBlue = IcbcRed
val BrandBlueDeep = IcbcRedDeep
val BrandGold = IcbcRed
val OkGreen = Color(0xFF2E7D32)
val WarnAmber = Color(0xFFB45309)
val InfoSky = HeroTeal
val DangerRed = IcbcRed
val IdleGray = Color(0xFF7C766A)
val ChartBlue = HeroTeal
val ChartOrange = Color(0xFFB45309)
val AccentOrange = IcbcRed

@Composable
fun AppTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = if (isSystemInDarkTheme()) DarkScheme else LightScheme,
        typography = BankTypography,
        content = content,
    )
}
